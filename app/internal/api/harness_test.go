package api

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/crypt"
	"github.com/rivetron/vowtro/internal/demo"
	"github.com/rivetron/vowtro/internal/store"
)

var databases atomic.Int64

// newDatabase makes an empty database for one test and drops it afterwards.
func newDatabase(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	admin := os.Getenv("VOWTRO_TEST_DATABASE_URL")
	if admin == "" {
		t.Skip("set VOWTRO_TEST_DATABASE_URL, or run: make test")
	}
	ctx := context.Background()
	root, err := pgxpool.New(ctx, admin)
	must(t, err)
	name := fmt.Sprintf("t%d_%d", time.Now().UnixNano(), databases.Add(1))
	_, err = root.Exec(ctx, "create database "+name)
	must(t, err)
	u, err := url.Parse(admin)
	must(t, err)
	u.Path = "/" + name
	db, err := pgxpool.New(ctx, u.String())
	must(t, err)
	t.Cleanup(func() {
		db.Close()
		root.Exec(ctx, "drop database "+name+" with (force)")
		root.Close()
	})
	return db, u.String()
}

// smallLogin is how the app really signs in, so every test also shows that it needs no more.
func smallLogin(t *testing.T, db *pgxpool.Pool, dbURL string) *pgxpool.Pool {
	t.Helper()
	u, err := url.Parse(dbURL)
	must(t, err)
	name := strings.TrimPrefix(u.Path, "/") + "_app"
	u.User = url.UserPassword(name, "it's a \"test\"")
	ctx := context.Background()
	must(t, store.AllowApp(ctx, db, u.String()))
	set, err := pgxpool.ParseConfig(u.String())
	must(t, err)
	// With one connection, a second one that is asked for inside a transaction never comes, and the test stops.
	set.MaxConns = 1
	small, err := pgxpool.NewWithConfig(ctx, set)
	must(t, err)
	t.Cleanup(func() {
		small.Close()
		db.Exec(ctx, "drop owned by "+name+"; drop role "+name)
	})
	return small
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type app struct {
	t      *testing.T
	core   *core.Core
	db     *pgxpool.Pool
	small  *pgxpool.Pool
	url    string
	tools  *demo.Tools
	toolsU string
	shop   *pgxpool.Pool
	shopU  string
	admin  *client
	sys    map[string]string
	cfg    config.Config
	// stop ends the worker and waits for it.
	stop func()
}

type client struct {
	t    *testing.T
	base string
	http *http.Client
	key  string
}

var webFiles fs.FS = fstest.MapFS{"index.html": {Data: []byte("<title>app</title>")}, "assets/a.js": {Data: []byte("1")}}

// start runs the whole product against a pretend company, with an admin signed in.
func start(t *testing.T, sink core.Sink, change ...func(*config.Config)) *app {
	t.Helper()
	t.Parallel()
	db, dbURL := newDatabase(t)
	shop, shopURL := newDatabase(t)
	ctx := context.Background()
	must(t, store.Migrate(ctx, db))
	small := smallLogin(t, db, dbURL)
	must(t, demo.ResetShop(ctx, shop))

	cfg := config.Config{BaseURL: "http://vowtro.test", SessionLength: time.Hour, AllowPrivateNetworks: true, FrameAncestors: "'self'", Workers: 4,
		PollInterval: 15 * time.Millisecond, RetryBase: 15 * time.Millisecond, MaxAttempts: 3,
		RecheckDelays: []time.Duration{time.Second, 2 * time.Second}, AskReminderAfter: 200 * time.Millisecond, DueDays: 30, AnalyticsSink: "local", AnalyticsInterval: 50 * time.Millisecond, TwoStepOptional: true}
	trustDemo(&cfg)
	tools := demo.NewTools(shop, "webhook-secret-for-tests", "support-token")
	toolServer := httptest.NewServer(tools.Handler())
	cfg.WhatsAppURL, cfg.WhatsAppChatURL = toolServer.URL+"/graph", "https://wa.me"
	cfg.TeamToolsURL = toolServer.URL + "/tools"
	for _, f := range change {
		f(&cfg)
	}
	keys, err := crypt.New(bytes.Repeat([]byte("k"), 32))
	must(t, err)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	c := core.New(small, cfg, keys, sink, log)

	server := httptest.NewServer(New(c, cfg, webFiles, "test", log))
	tools.VowtroAPI, tools.VowtroURL = server.URL, cfg.BaseURL
	tools.IDP.Issuer, tools.IDP.Public = toolServer.URL+"/idp", toolServer.URL+"/idp"
	workCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); c.Work(workCtx) }()
	end := func() { stop(); <-done }
	t.Cleanup(func() { end(); server.Close(); toolServer.Close() })

	a := &app{t: t, core: c, db: db, small: small, url: server.URL, tools: tools, toolsU: toolServer.URL, shop: shop, shopU: shopURL, sys: map[string]string{}, cfg: cfg, stop: end}
	a.admin = a.client()
	a.admin.ok("POST", "/setup", map[string]any{"code": c.SetupToken(), "company": "Harbour Tea", "email": "admin@vowtro.test", "name": "Mira Admin", "password": "a long password"})
	return a
}

// restart runs the web app again on the same database, with other keys.
func (a *app) restart(keys *crypt.Keys) *app {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	b := *a
	b.core = core.New(a.small, a.cfg, keys, nil, log)
	server := httptest.NewServer(New(b.core, a.cfg, webFiles, "test", log))
	a.t.Cleanup(server.Close)
	b.url = server.URL
	b.admin = b.client()
	return &b
}

func (a *app) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: a.t, base: a.url, http: &http.Client{Jar: jar, Timeout: 20 * time.Second}}
}

func (a *app) keyed(scopes ...string) *client {
	c := a.client()
	c.key = a.admin.ok("POST", "/keys", map[string]any{"name": strings.Join(scopes, " "), "scopes": scopes})["secret"].(string)
	return c
}

func (a *app) signedIn(role string) *client {
	a.admin.ok("POST", "/users", map[string]any{"email": role + "@vowtro.test", "name": role, "role": role, "password": "a long password"})
	c := a.client()
	c.ok("POST", "/login", map[string]any{"email": role + "@vowtro.test", "password": "a long password"})
	return c
}

// connect adds the pretend company's systems.
func (a *app) connect() *app {
	a.t.Helper()
	for _, key := range []string{"orders", "marketing", "support"} {
		a.admin.ok("PUT", "/purposes", map[string]any{"key": key, "name": strings.ToUpper(key[:1]) + key[1:]})
	}
	for _, s := range a.tools.Systems(a.toolsU, a.shopU) {
		id := a.admin.ok("POST", "/systems", s)["id"].(string)
		a.sys[s["name"].(string)] = id
	}
	a.tools.SetMatchKey(a.admin.ok("GET", "/systems/"+a.sys["Email tool"]+"/match-key", nil)["match_key"].(string))
	return a
}

func (c *client) raw(method, path string, body any) (int, []byte) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		must(c.t, err)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, r)
	must(c.t, err)
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	res, err := c.http.Do(req)
	must(c.t, err)
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	must(c.t, err)
	return res.StatusCode, b
}

func (c *client) ok(method, path string, body any) map[string]any {
	c.t.Helper()
	status, b := c.raw(method, "/api/v1"+path, body)
	if status/100 != 2 {
		c.t.Fatalf("%s %s: %d %s", method, path, status, b)
	}
	var out map[string]any
	if len(b) > 0 && b[0] == '{' {
		must(c.t, json.Unmarshal(b, &out))
	}
	return out
}

func (c *client) list(path string) []map[string]any {
	c.t.Helper()
	status, b := c.raw("GET", "/api/v1"+path, nil)
	if status != 200 {
		c.t.Fatalf("GET %s: %d %s", path, status, b)
	}
	var out []map[string]any
	must(c.t, json.Unmarshal(b, &out))
	return out
}

// refused checks the status and that the message says why.
func (c *client) refused(status int, contains, method, path string, body any) {
	c.t.Helper()
	got, b := c.raw(method, "/api/v1"+path, body)
	if got != status || !strings.Contains(string(b), contains) {
		c.t.Fatalf("%s %s: got %d %s, want %d with %q", method, path, got, b, status, contains)
	}
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if check() {
			return
		}
	}
	t.Fatalf("still waiting for: %s", what)
}

func (a *app) request(id string) core.RequestDetail {
	a.t.Helper()
	status, b := a.admin.raw("GET", "/api/v1/requests/"+id, nil)
	if status != 200 {
		a.t.Fatalf("request: %d %s", status, b)
	}
	var d core.RequestDetail
	must(a.t, json.Unmarshal(b, &d))
	return d
}

func (a *app) waitStatus(id, status string) core.RequestDetail {
	a.t.Helper()
	var d core.RequestDetail
	defer func() {
		if a.t.Failed() {
			a.t.Logf("request is %s, round %d, tasks %+v", d.Status, d.Round, d.Tasks)
		}
	}()
	eventually(a.t, "request to be "+status, func() bool { d = a.request(id); return d.Status == status })
	return d
}

func (a *app) open(kind, email string, more map[string]any) string {
	a.t.Helper()
	body := map[string]any{"kind": kind, "subject": map[string]any{"email": email}, "verified_note": "Signed in to their account"}
	for k, v := range more {
		body[k] = v
	}
	return a.admin.ok("POST", "/requests", body)["id"].(string)
}

// approveAll deletes everywhere, giving a reason in case of a hold.
func (a *app) approveAll(id string) {
	a.t.Helper()
	a.approve(id, func(d core.RequestDetail) []core.Choice {
		var choices []core.Choice
		for _, p := range d.Proposal {
			choices = append(choices, core.Choice{SystemID: p.SystemID, Delete: true, Reason: "Agreed with finance"})
		}
		return choices
	})
}

func (a *app) approve(id string, choose func(core.RequestDetail) []core.Choice) {
	a.t.Helper()
	d := a.waitStatus(id, "awaiting_approval")
	a.admin.ok("POST", "/requests/"+id+"/approve", map[string]any{"round": d.Round, "choices": choose(d)})
}

func find(d core.RequestDetail, system, action string, round int) core.Task {
	for _, t := range d.Tasks {
		if t.System == system && t.Action == action && t.Round == round {
			return t
		}
	}
	return core.Task{}
}

func (a *app) count(sql string, args ...any) int {
	a.t.Helper()
	var n int
	must(a.t, a.db.QueryRow(context.Background(), sql, args...).Scan(&n))
	return n
}

// twoStep switches two-step sign-in on and returns the codes to use later. Each works once.
func (a *app) twoStep(c *client) func() string {
	a.t.Helper()
	secret, err := base32.StdEncoding.DecodeString(c.ok("POST", "/two-step/start", map[string]any{"password": "a long password"})["secret"].(string))
	must(a.t, err)
	codes := c.ok("POST", "/two-step/confirm", map[string]any{"code": core.TOTP(secret, time.Now().Unix()/30)})["recovery_codes"].([]any)
	return func() string {
		code := codes[0].(string)
		codes = codes[1:]
		return code
	}
}
