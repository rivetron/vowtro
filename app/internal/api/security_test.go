package api

import (
	"context"
	"encoding/base32"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/store"
)

// Open to anyone on purpose. A new route that is missing here and has no access check fails the test below.
var openRoutes = []string{
	"GET /api/v1/session", "POST /api/v1/setup", "POST /api/v1/login", "GET /api/v1/tea",
	"GET /api/v1/public/form", "POST /api/v1/public/requests", "POST /api/v1/public/requests/open", "POST /api/v1/public/requests/confirm", "POST /api/v1/public/requests/file", "GET /api/v1/openapi.json", "GET /api/v1/public/banner", "GET /api/v1/public/notice",
	"GET /api/v1/public/consent", "GET /api/v1/public/consent/words", "POST /api/v1/public/consent", "POST /api/v1/public/consent/link", "POST /api/v1/public/consent/open",
	"POST /api/v1/public/consent/answer", "GET /api/v1/public/whatsapp", "POST /api/v1/public/whatsapp",
	"GET /api/v1/sso/start", "GET /api/v1/sso/callback", "POST /api/v1/sso/code",
}

// What each role may reach, beyond reading. Everything else that changes something is for admins.
var approverRoutes = []string{
	"POST /api/v1/requests", "POST /api/v1/requests/{id}/verify", "POST /api/v1/requests/{id}/approve", "POST /api/v1/requests/{id}/approve/cancel", "POST /api/v1/requests/{id}/finish",
	"POST /api/v1/requests/{id}/copy", "POST /api/v1/requests/{id}/copy/again", "POST /api/v1/requests/{id}/copy/file", "POST /api/v1/requests/{id}/copy/send",
	"POST /api/v1/requests/{id}/copy/code",
	"POST /api/v1/tasks/{id}/retry", "POST /api/v1/tasks/{id}/approve", "POST /api/v1/tasks/{id}/confirm",
	"PUT /api/v1/deletions/pause", "DELETE /api/v1/deletions/pause", "POST /api/v1/consents", "POST /api/v1/consents/lookup",
	"POST /api/v1/consents/import", "POST /api/v1/asks",
	"POST /api/v1/systems/{id}/restored", "PUT /api/v1/vendors", "DELETE /api/v1/vendors/{id}", "PUT /api/v1/incidents",
	"POST /api/v1/incidents/{id}/{step}", "POST /api/v1/incidents/{id}/risk", "POST /api/v1/requests/{id}/extend",
	"POST /api/v1/controls/check", "POST /api/v1/controls/{key}/review", "PUT /api/v1/flags", "DELETE /api/v1/flags/{id}",
}

var viewerRoutes = []string{
	"POST /api/v1/logout", "POST /api/v1/password", "POST /api/v1/usage/page", "POST /api/v1/flags/evaluate",
	"POST /api/v1/two-step/start", "POST /api/v1/two-step/confirm", "POST /api/v1/two-step/off",
}

var adminReads = []string{
	// Not even for admins: it needs a panel about one person.
	"GET /api/v1/panel/person",
	"GET /api/v1/usage", "GET /api/v1/modules", "GET /api/v1/plan", "GET /api/v1/users", "GET /api/v1/keys", "GET /api/v1/endpoints", "GET /api/v1/whatsapp",
	"GET /api/v1/systems/{id}/config", "GET /api/v1/systems/{id}/match-key", "GET /api/v1/panel", "GET /api/v1/sso", "GET /api/v1/email",
}

// Nobody signed in to Vowtro itself can call these: the customer's server opens a panel, and the panel confirms it.
var platformRoutes = []string{"GET /api/v1/panel/person", "POST /api/v1/panel/sessions", "POST /api/v1/panel/confirm"}

// Someone's own account is out of reach inside another platform.
var accountRoutes = []string{
	"POST /api/v1/logout", "POST /api/v1/password", "POST /api/v1/two-step/start", "POST /api/v1/two-step/confirm", "POST /api/v1/two-step/off",
}

func routes(t *testing.T) []string {
	files, err := filepath.Glob("*.go")
	must(t, err)
	var all []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || strings.HasSuffix(f, ".ee.go") && core.Edition == "community" {
			continue
		}
		b, err := os.ReadFile(f)
		must(t, err)
		for _, m := range regexp.MustCompile(`"((?:GET|POST|PUT|PATCH|DELETE) /api/v1/[^"]*)"`).FindAllStringSubmatch(string(b), -1) {
			all = append(all, m[1])
		}
	}
	if len(all) < 60 {
		t.Fatalf("found only %d routes", len(all))
	}
	return all
}

func TestEveryRouteChecksWhoIsCalling(t *testing.T) {
	a := start(t, nil)
	for _, m := range []string{"flags", "ai", "usage", "gdpr", "soc2"} {
		a.admin.ok("PUT", "/modules/"+m, map[string]any{"enabled": true})
	}
	viewer, approver, stranger := a.signedIn("viewer"), a.signedIn("approver"), a.client()
	// The admin uses the panel, because it has to hold back the most from them.
	looking, confirmed := a.panels()
	key := a.keyed("ai:read")
	fake := strings.NewReplacer("{id}", "00000000-0000-0000-0000-000000000000", "{key}", "none", "{step}", "none")
	for _, route := range routes(t) {
		method, path, _ := strings.Cut(route, " ")
		path = fake.Replace(path)
		status := func(c *client) int { s, _ := c.raw(method, path, nil); return s }
		if slices.Contains(openRoutes, route) {
			continue
		}
		if got := status(stranger); got != 401 {
			t.Errorf("%s answered a stranger with %d", route, got)
		}
		if got := status(key); got != 403 {
			t.Errorf("%s answered an API key without the permission with %d", route, got)
		}
		reads := method == "GET" && !slices.Contains(adminReads, route)
		if route == "POST /api/v1/logout" {
			continue
		}
		mayView := reads || slices.Contains(viewerRoutes, route)
		if got := status(viewer); (got != 403) != mayView {
			t.Errorf("%s answered a viewer with %d", route, got)
		}
		if got := status(approver); (got != 403) != (mayView || slices.Contains(approverRoutes, route)) {
			t.Errorf("%s answered an approver with %d", route, got)
		}
		if looking == nil || route == "POST /api/v1/panel/confirm" {
			continue
		}
		mayView = mayView && !slices.Contains(accountRoutes, route)
		if got := status(looking); (got != 403) != mayView {
			t.Errorf("%s answered a panel with %d", route, got)
		}
		if got := status(confirmed); (got != 403) != (mayView || slices.Contains(approverRoutes, route)) {
			t.Errorf("%s answered a confirmed panel with %d", route, got)
		}
	}
}

func TestOneNetworkCountsAsOneAddress(t *testing.T) {
	a := &api{cfg: config.Config{TrustProxy: true}}
	from := func(address string) string {
		return a.clientIP(&http.Request{Header: http.Header{"X-Forwarded-For": {"6.6.6.6, " + address}}})
	}
	if from("2001:db8:1:2::1") != from("2001:db8:1:2:ffff::9") {
		t.Error("someone with one IPv6 network can try passwords without a limit")
	}
	if from("2001:db8:1:2::1") == from("2001:db8:1:3::1") || from("1.2.3.4") == from("1.2.3.5") {
		t.Error("different visitors share a limit")
	}
	if from("1.2.3.4") != from("::ffff:1.2.3.4") {
		t.Error("the same address counts twice")
	}
}

func TestLinksAndVersionGiveNothingAway(t *testing.T) {
	a := start(t, nil)
	a.admin.refused(400, "full web address", "PUT", "/vendors", map[string]any{"name": "Bad", "contract": "signed", "website": "javascript:alert(1)"})
	if v := a.client().ok("GET", "/session", nil)["version"]; v != "" {
		t.Errorf("a stranger can read the version: %v", v)
	}
	if v := a.admin.ok("GET", "/session", nil)["version"]; v != "test" {
		t.Errorf("an admin cannot read the version: %v", v)
	}
}

func TestPasswordChangeIsInTheEvidence(t *testing.T) {
	a := start(t, nil)
	a.admin.ok("POST", "/password", map[string]any{"current": "a long password", "next": "another long one"})
	if n := a.count(`select count(*) from evidence where type = 'user.changed' and summary like '%password%'`); n != 1 {
		t.Fatalf("%d entries", n)
	}
}

func TestTwoStepSignIn(t *testing.T) {
	a := start(t, nil)
	who := map[string]any{"email": "admin@vowtro.test", "password": "a long password"}
	with := func(code string) map[string]any {
		return map[string]any{"email": who["email"], "password": who["password"], "code": code}
	}
	a.admin.refused(400, "current password", "POST", "/two-step/start", map[string]any{"password": "nope"})
	begun := a.admin.ok("POST", "/two-step/start", map[string]any{"password": "a long password"})
	secret, err := base32.StdEncoding.DecodeString(begun["secret"].(string))
	must(t, err)
	if !strings.HasPrefix(begun["qr"].(string), "data:image/png;base64,") {
		t.Fatal(begun["qr"])
	}
	other := a.client()
	other.ok("POST", "/login", who)

	now := func(steps int64) string { return core.TOTP(secret, time.Now().Unix()/30+steps) }
	a.admin.refused(400, "wrong", "POST", "/two-step/confirm", map[string]any{"code": now(500)})
	first := now(-1)
	codes := a.admin.ok("POST", "/two-step/confirm", map[string]any{"code": first})["recovery_codes"].([]any)
	if len(codes) != 8 {
		t.Fatal(codes)
	}
	other.refused(401, "sign in", "GET", "/overview", nil)
	a.admin.ok("GET", "/overview", nil)

	c := a.client()
	c.refused(401, `"code":"two_step"`, "POST", "/login", who)
	c.refused(401, "sign in", "GET", "/overview", nil)
	c.refused(401, "already used", "POST", "/login", with(first))
	// A wrong password never says whether a code is needed.
	c.refused(401, "email or password", "POST", "/login", map[string]any{"email": who["email"], "password": "guess", "code": now(0)})
	fresh := now(0)
	c.ok("POST", "/login", with(fresh))
	c.refused(401, "already used", "POST", "/login", with(fresh))
	recovery := codes[0].(string)
	c.ok("POST", "/login", with(strings.ToLower(recovery)))
	c.refused(401, "already used", "POST", "/login", with(recovery))

	// Neither the secret nor the recovery codes are readable in the database.
	var stored string
	must(t, a.db.QueryRow(context.Background(), `select u::text || encode(totp_enc, 'escape') from users u`).Scan(&stored))
	if strings.Contains(stored, string(secret)) || strings.Contains(stored, strings.ReplaceAll(recovery, "-", "")) {
		t.Fatal("the second step is stored in the clear")
	}

	a.admin.refused(400, "wrong", "POST", "/two-step/off", map[string]any{"password": "a long password", "code": "000000"})
	a.admin.ok("POST", "/two-step/off", map[string]any{"password": "a long password", "code": codes[1]})
	a.client().ok("POST", "/login", who)
}

func TestWhoeverCanApproveNeedsTwoStep(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.TwoStepOptional = false })
	setUp := func(c *client) {
		t.Helper()
		secret, err := base32.StdEncoding.DecodeString(c.ok("POST", "/two-step/start", map[string]any{"password": "a long password"})["secret"].(string))
		must(t, err)
		c.ok("POST", "/two-step/confirm", map[string]any{"code": core.TOTP(secret, time.Now().Unix()/30)})
	}
	// Until then, only what is needed to set it up or to leave answers.
	early := []string{"POST /api/v1/logout", "POST /api/v1/password", "POST /api/v1/two-step/start", "POST /api/v1/two-step/confirm", "POST /api/v1/two-step/off"}
	fake := strings.NewReplacer("{id}", "00000000-0000-0000-0000-000000000000", "{key}", "none", "{step}", "none")
	for _, route := range routes(t) {
		method, path, _ := strings.Cut(route, " ")
		if slices.Contains(openRoutes, route) || slices.Contains(platformRoutes, route) || route == "POST /api/v1/logout" {
			continue
		}
		status, body := a.admin.raw(method, fake.Replace(path), nil)
		if blocked := status == 403 && strings.Contains(string(body), "two_step_missing"); blocked == slices.Contains(early, route) {
			t.Errorf("%s answered an admin without two-step sign-in with %d %s", route, status, body)
		}
	}
	if s := a.admin.ok("GET", "/session", nil); s["two_step_needed"] != true {
		t.Fatal("the app is not told to ask for it")
	}
	setUp(a.admin)

	approver, viewer := a.signedIn("approver"), a.signedIn("viewer")
	approver.refused(403, "two_step_missing", "GET", "/requests", nil)
	setUp(approver)
	approver.ok("GET", "/overview", nil)

	// A viewer can do without, until their role changes. That counts at once, without a new sign-in.
	viewer.ok("GET", "/overview", nil)
	var id string
	must(t, a.db.QueryRow(t.Context(), `select id::text from users where role = 'viewer'`).Scan(&id))
	a.admin.ok("PUT", "/users/"+id, map[string]any{"role": "approver", "disabled": false})
	viewer.refused(403, "two_step_missing", "GET", "/overview", nil)

	// A reset asks for it again, and does not open a way round it.
	must(t, a.db.QueryRow(t.Context(), `select id::text from users where email = 'approver@vowtro.test'`).Scan(&id))
	a.admin.ok("DELETE", "/users/"+id+"/two-step", nil)
	back := a.client()
	back.ok("POST", "/login", map[string]any{"email": "approver@vowtro.test", "password": "a long password"})
	back.refused(403, "two_step_missing", "GET", "/overview", nil)
}

func TestWrongCodesRunOut(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.TrustProxy = true })
	begun := a.admin.ok("POST", "/two-step/start", map[string]any{"password": "a long password"})
	secret, err := base32.StdEncoding.DecodeString(begun["secret"].(string))
	must(t, err)
	a.admin.ok("POST", "/two-step/confirm", map[string]any{"code": core.TOTP(secret, time.Now().Unix()/30)})
	c := a.client()
	for range 10 {
		c.refused(401, "wrong", "POST", "/login", map[string]any{"email": "admin@vowtro.test", "password": "a long password", "code": "nope"})
	}
	good := map[string]any{"email": "ADMIN@vowtro.test ", "password": "a long password", "code": core.TOTP(secret, time.Now().Unix()/30+1)}
	c.refused(429, "too many", "POST", "/login", good)
	// Whoever runs the server can always let someone back in.
	fresh, err := a.core.ResetPassword(context.Background(), "admin@vowtro.test")
	must(t, err)
	a.client().ok("POST", "/login", map[string]any{"email": "admin@vowtro.test", "password": fresh})
}

func TestAdminCanResetSomeonesTwoStep(t *testing.T) {
	a := start(t, nil)
	approver := a.signedIn("approver")
	begun := approver.ok("POST", "/two-step/start", map[string]any{"password": "a long password"})
	secret, err := base32.StdEncoding.DecodeString(begun["secret"].(string))
	must(t, err)
	approver.ok("POST", "/two-step/confirm", map[string]any{"code": core.TOTP(secret, time.Now().Unix()/30)})
	var id string
	for _, u := range a.admin.list("/users") {
		if u["role"] == "approver" && u["two_step"] == true {
			id = u["id"].(string)
		}
	}
	a.admin.ok("DELETE", "/users/"+id+"/two-step", nil)
	approver.refused(401, "sign in", "GET", "/overview", nil)
	a.client().ok("POST", "/login", map[string]any{"email": "approver@vowtro.test", "password": "a long password"})
	a.admin.refused(404, "", "DELETE", "/users/"+id+"/two-step", nil)
}

// What someone could do to the database after breaking into the app.
func TestTheAppsOwnLoginIsSmall(t *testing.T) {
	a := start(t, nil)
	ctx := t.Context()
	for _, sql := range []string{
		`update evidence set summary = 'x'`, `delete from evidence`, `truncate evidence`, `alter table evidence disable trigger all`,
		`drop table evidence`, `create table mine (id int)`, `delete from schema_migrations`, `create role other`,
		`copy usage_events from program 'id'`, `select pg_read_file('/etc/passwd')`,
	} {
		_, err := a.small.Exec(ctx, sql)
		if pg, ok := errors.AsType[*pgconn.PgError](err); !ok || pg.Code != "42501" {
			t.Errorf("%s: %v", sql, err)
		}
	}
	for db, want := range map[*pgxpool.Pool]bool{a.db: true, a.small: false} {
		if owns, err := store.Owns(ctx, db); err != nil || owns != want {
			t.Error(owns, err)
		}
	}
	// It can start with an up-to-date database, and the owner can set it up again.
	must(t, store.Migrate(ctx, a.small))
	must(t, store.AllowApp(ctx, a.db, a.small.Config().ConnString()))
	if store.AllowApp(ctx, a.db, a.db.Config().ConnString()) == nil {
		t.Error("the owner took away its own rights")
	}
	a.admin.ok("GET", "/overview", nil)
}
