package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
)

func TestWhoMayDoWhat(t *testing.T) {
	a := start(t, nil).connect()
	stranger, viewer, approver := a.client(), a.signedIn("viewer"), a.signedIn("approver")
	id := a.open("erasure", "asha@example.com", nil)
	a.waitStatus(id, "awaiting_approval")
	approve := map[string]any{"round": 1, "choices": []core.Choice{}}

	stranger.refused(401, "sign in", "GET", "/requests", nil)
	stranger.refused(401, "sign in", "GET", "/evidence/export", nil)
	viewer.refused(403, "permission", "POST", "/requests/"+id+"/approve", approve)
	viewer.refused(403, "permission", "GET", "/users", nil)
	approver.refused(403, "permission", "GET", "/systems/"+a.sys["Shop database"]+"/config", nil)
	approver.refused(400, "decide what", "POST", "/requests/"+id+"/approve", approve)

	if s := viewer.ok("GET", "/requests/"+id, nil)["subject"]; s != nil {
		t.Fatal("a viewer can see who the person is")
	}
	if s := approver.ok("GET", "/requests/"+id, nil)["subject"]; s == nil {
		t.Fatal("an approver cannot see who the person is")
	}
	reader := a.keyed("requests:read")
	if s := reader.ok("GET", "/requests/"+id, nil)["subject"]; s != nil {
		t.Fatal("an API key can see who the person is")
	}
	reader.refused(403, "permission", "POST", "/requests", map[string]any{})
	reader.refused(403, "a person has to sign in", "GET", "/evidence", nil)
	wrong := a.client()
	wrong.key = "vto_wrong"
	wrong.refused(401, "API key", "GET", "/requests/"+id, nil)

	keys := a.admin.ok("GET", "/keys", nil)["keys"].([]any)
	a.admin.ok("DELETE", "/keys/"+keys[0].(map[string]any)["id"].(string), nil)
	reader.refused(401, "revoked", "GET", "/requests/"+id, nil)

	users := a.admin.list("/users")
	a.admin.refused(409, "at least one", "PUT", "/users/"+users[0]["id"].(string), map[string]any{"role": "viewer"})
	for _, u := range users {
		if u["role"] == "viewer" {
			a.admin.ok("PUT", "/users/"+u["id"].(string), map[string]any{"role": "viewer", "disabled": true})
		}
	}
	viewer.refused(401, "sign in", "GET", "/requests", nil)
	stranger.refused(409, "already done", "POST", "/setup", map[string]any{"code": a.core.SetupToken(), "company": "X", "email": "x@vowtro.test", "name": "X", "password": "a long password"})
}

func TestSignInLimitsAndPasswords(t *testing.T) {
	a := start(t, nil)
	a.admin.refused(400, "current password", "POST", "/password", map[string]any{"current": "nope", "next": "another long one"})
	a.admin.ok("POST", "/password", map[string]any{"current": "a long password", "next": "another long one"})
	a.admin.ok("GET", "/overview", nil)

	fresh, err := a.core.ResetPassword(context.Background(), "ADMIN@vowtro.test")
	must(t, err)
	a.admin.refused(401, "sign in", "GET", "/overview", nil)
	a.admin.ok("POST", "/login", map[string]any{"email": "admin@vowtro.test", "password": fresh})

	c := a.client()
	for range 18 {
		c.refused(401, "wrong", "POST", "/login", map[string]any{"email": "admin@vowtro.test", "password": "guess"})
	}
	c.refused(429, "too many", "POST", "/login", map[string]any{"email": "admin@vowtro.test", "password": fresh})
}

func TestPublicForm(t *testing.T) {
	a := start(t, nil).connect()
	c := a.client()
	form := map[string]any{"kind": "erasure", "subject": map[string]any{"email": "asha@example.com"}}
	_, first := c.raw("POST", "/api/v1/public/requests", form)
	_, second := c.raw("POST", "/api/v1/public/requests", form)
	if string(first) != `{"mailed":false}` || !bytes.Equal(first, second) {
		t.Fatalf("the form's answer reveals something: %s %s", first, second)
	}
	open := a.admin.list("/requests")
	if len(open) != 1 || open[0]["status"] != "received" {
		t.Fatalf("%v", open)
	}
	id := open[0]["id"].(string)
	if len(a.request(id).Tasks) != 0 {
		t.Fatal("work started before the identity check")
	}
	// A verified request must not merge into the stranger's unverified one.
	if verified := a.open("erasure", "asha@example.com", nil); verified == id {
		t.Fatal("merged with an unverified request")
	}
	a.admin.ok("POST", "/requests/"+id+"/verify", map[string]any{"note": "Called them back"})
	a.waitStatus(id, "awaiting_approval")
	a.admin.refused(409, "already past", "POST", "/requests/"+id+"/verify", map[string]any{"note": "again"})

	c.refused(400, "not valid", "POST", "/public/requests", map[string]any{"kind": "erasure", "subject": map[string]any{"email": "nope"}})
	c.refused(400, "unknown field", "POST", "/public/requests", map[string]any{"kind": "erasure", "verified_note": "trust me"})
	for range 6 {
		c.raw("POST", "/api/v1/public/requests", form)
	}
	c.refused(429, "too many", "POST", "/public/requests", form)
	a.admin.ok("PUT", "/modules/public_form", map[string]any{"enabled": false})
	c.refused(404, "switched off", "GET", "/public/form", nil)
}

func TestStoredSecretsStayHidden(t *testing.T) {
	a := start(t, nil).connect()
	path := "/systems/" + a.sys["Support desk"]
	cfg := a.admin.ok("GET", path+"/config", nil)
	if b, _ := json.Marshal(cfg); strings.Contains(string(b), a.tools.SupportToken) {
		t.Fatal("the token is shown")
	}
	in := a.tools.Systems(a.toolsU, a.shopU)[2]
	in["config"] = cfg
	a.admin.ok("PUT", path, in)
	if s := a.admin.ok("POST", path+"/test", nil); s["health"] != "ok" {
		t.Fatalf("saving with a hidden secret lost it: %v", s)
	}
	cfg["base_url"] = "http://attacker.test"
	a.admin.refused(400, "credentials again", "PUT", path, in)

	in = a.tools.Systems(a.toolsU, a.shopU)[0]
	in["config"].(map[string]any)["table"] = "nothing"
	a.admin.ok("PUT", "/systems/"+a.sys["Shop database"], in)
	if s := a.admin.ok("POST", "/systems/"+a.sys["Shop database"]+"/test", nil); s["health"] != "failing" || !strings.Contains(s["health_error"].(string), "nothing") {
		t.Fatal(s)
	}
}

func TestSuggestionsReadStructureOnly(t *testing.T) {
	a := start(t, nil).connect()
	a.admin.ok("POST", "/suggestions/scan", nil)
	var found []map[string]any
	eventually(t, "suggestions", func() bool { found = a.admin.list("/suggestions"); return len(found) > 0 })
	fields := map[string]string{}
	for _, s := range found {
		fields[s["field"].(string)] = s["id"].(string)
	}
	if fields["customers.phone"] == "" || fields["customers.email"] != "" || fields["orders.total_rupees"] != "" {
		t.Fatal(fields)
	}
	a.admin.ok("POST", "/suggestions/"+fields["customers.phone"]+"/dismiss", nil)
	for _, s := range a.admin.list("/suggestions") {
		if s["field"] == "customers.phone" {
			t.Fatal("a dismissed field is still suggested")
		}
	}
}

func TestEvidenceShowsTampering(t *testing.T) {
	a := start(t, nil).connect()
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `update evidence set summary = 'x' where seq = 2`); err == nil {
		t.Fatal("evidence can be edited")
	}
	if _, err := a.db.Exec(ctx, `truncate evidence cascade`); err == nil {
		t.Fatal("evidence can be emptied")
	}
	if v := a.admin.ok("GET", "/evidence/verify", nil); v["ok"] != true {
		t.Fatal(v)
	}
	_, err := a.db.Exec(ctx, `alter table evidence disable trigger all; update evidence set summary = 'x' where seq = 2`)
	must(t, err)
	if v := a.admin.ok("GET", "/evidence/verify", nil); v["ok"] != false || v["broken_at"] != 2.0 {
		t.Fatal(v)
	}
	status, b := a.admin.raw("GET", "/api/v1/evidence/export", nil)
	if status != 200 || bytes.Count(b, []byte("\n")) != a.count(`select count(*) from evidence`) {
		t.Fatalf("export: %d, %d lines", status, bytes.Count(b, []byte("\n")))
	}
}

func TestModulesFlagsVendorsIncidentsTheme(t *testing.T) {
	a := start(t, nil)
	a.admin.refused(404, "switched off", "GET", "/flags", nil)
	a.admin.ok("PUT", "/modules/flags", map[string]any{"enabled": true})
	a.admin.ok("PUT", "/flags", map[string]any{"key": "new-checkout", "enabled": true, "rollout": 30,
		"rules": []map[string]any{{"attribute": "country", "op": "is", "values": []string{"IN"}}}})
	key := a.keyed("flags:read")
	on := 0
	for i := range 400 {
		body := map[string]any{"user_id": strings.Repeat("u", i%20+1) + string(rune('a'+i/20)), "attributes": map[string]string{"country": "IN"}}
		first := key.ok("POST", "/flags/evaluate", body)["flags"].(map[string]any)["new-checkout"]
		if first == true {
			on++
		}
		if i < 5 && key.ok("POST", "/flags/evaluate", body)["flags"].(map[string]any)["new-checkout"] != first {
			t.Fatal("the answer changed for the same user")
		}
	}
	if on < 80 || on > 160 {
		t.Fatalf("30%% rollout reached %d of 400", on)
	}
	if key.ok("POST", "/flags/evaluate", map[string]any{"user_id": "u", "attributes": map[string]string{"country": "US"}})["flags"].(map[string]any)["new-checkout"] != false {
		t.Fatal("the rule was ignored")
	}

	v := a.admin.ok("PUT", "/vendors", map[string]any{"name": "Mailer Ltd", "contract": "signed", "renews_on": "2027-01-31"})
	if v["renews_on"] != "2027-01-31" {
		t.Fatal(v)
	}
	a.admin.refused(400, "not allowed", "PUT", "/vendors", map[string]any{"name": "Bad", "contract": "maybe"})
	i := a.admin.ok("PUT", "/incidents", map[string]any{"title": "Laptop lost", "discovered_at": "2026-01-02T03:04:05Z"})
	a.admin.ok("POST", "/incidents/"+i["id"].(string)+"/board_informed", map[string]any{})
	a.admin.refused(404, "", "POST", "/incidents/"+i["id"].(string)+"/board_informed", map[string]any{})
	a.admin.refused(400, "unknown step", "POST", "/incidents/"+i["id"].(string)+"/title", map[string]any{})

	theme := core.DefaultTheme
	theme.Accent = "red;}"
	a.admin.refused(400, "colours", "PUT", "/theme", theme)
	theme.Accent, theme.Name = "#0055aa", "Shopwell"
	a.admin.ok("PUT", "/theme", theme)
	if got := a.client().ok("GET", "/session", nil)["theme"].(map[string]any); got["name"] != "Shopwell" {
		t.Fatal(got)
	}
}

func TestAssistantCannotSeePeople(t *testing.T) {
	a := start(t, nil).connect()
	id := a.open("erasure", "asha@example.com", map[string]any{"message": "It is Asha"})
	d := a.waitStatus(id, "awaiting_approval")
	key := a.keyed("ai:read")
	if status, _ := key.raw("POST", "/mcp", map[string]any{}); status != 404 {
		t.Fatalf("the assistant module is off but answered %d", status)
	}
	a.admin.ok("PUT", "/modules/ai", map[string]any{"enabled": true})
	if status, _ := a.admin.raw("POST", "/mcp", map[string]any{}); status != 403 {
		t.Fatalf("a browser session reached the assistant endpoint: %d", status)
	}

	ctx := context.Background()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx,
		&mcp.StreamableClientTransport{Endpoint: a.url + "/mcp", HTTPClient: &http.Client{Transport: bearer(key.key)}, DisableStandaloneSSE: true}, nil)
	must(t, err)
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	must(t, err)
	if len(tools.Tools) != 4 {
		t.Fatalf("%d tools", len(tools.Tools))
	}
	for _, tool := range tools.Tools {
		if !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not read-only", tool.Name)
		}
		args := map[string]any{}
		if tool.Name == "request_steps" {
			args["ref"] = d.Ref
		}
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool.Name, Arguments: args})
		must(t, err)
		b, _ := json.Marshal(res)
		if res.IsError || strings.Contains(strings.ToLower(string(b)), "asha") || strings.Contains(string(b), "***") {
			t.Errorf("%s: %s", tool.Name, b)
		}
	}
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func TestBrowserProtections(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.FrameAncestors = "https://shop.test" })
	get := func(path string) *http.Response {
		res, err := http.Get(a.url + path)
		must(t, err)
		res.Body.Close()
		return res
	}
	if csp := get("/settings").Header.Get("Content-Security-Policy"); !strings.HasSuffix(csp, "frame-ancestors 'none'") {
		t.Error(csp)
	}
	if csp := get("/request").Header.Get("Content-Security-Policy"); !strings.HasSuffix(csp, "frame-ancestors https://shop.test") {
		t.Error(csp)
	}
	if get("/requests/123").StatusCode != 200 || get("/assets/missing.js").StatusCode != 404 || get("/api/v1/missing").StatusCode != 404 {
		t.Error("routing is wrong")
	}
	if get("/api/v1/tea").StatusCode != http.StatusTeapot {
		t.Error("the teapot is missing")
	}
	req, _ := http.NewRequest("POST", a.url+"/api/v1/logout", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := a.admin.http.Do(req)
	must(t, err)
	if res.Body.Close(); res.StatusCode != 403 {
		t.Errorf("a call from another site was accepted: %d", res.StatusCode)
	}
	a.admin.ok("POST", "/logout", nil)
	a.admin.refused(401, "sign in", "GET", "/overview", nil)
}

type flakySink struct {
	mu      sync.Mutex
	fail    bool
	batches map[string][]core.UsageEvent
	tries   int
}

func (s *flakySink) Send(_ context.Context, id string, events []core.UsageEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tries++
	s.batches[id] = events
	if s.fail {
		return errors.New("down")
	}
	return nil
}

func TestUsageIsOptInAndRetriesTheSameBatch(t *testing.T) {
	sink := &flakySink{fail: true, batches: map[string][]core.UsageEvent{}}
	a := start(t, sink).connect()
	if n := a.count(`select count(*) from usage_events`); n != 0 {
		t.Fatalf("%d events counted while the module is off", n)
	}
	a.admin.ok("PUT", "/modules/usage", map[string]any{"enabled": true})
	a.admin.refused(400, "unknown page", "POST", "/usage/page", map[string]any{"page": "asha@example.com"})
	a.admin.ok("POST", "/usage/page", map[string]any{"page": "map"})
	eventually(t, "two tries", func() bool { sink.mu.Lock(); defer sink.mu.Unlock(); return sink.tries >= 2 })
	sink.mu.Lock()
	if len(sink.batches) != 1 {
		t.Errorf("the retry used a new batch: %d", len(sink.batches))
	}
	for _, events := range sink.batches {
		if len(events) != 1 || events[0].Name != "page_viewed" || events[0].Instance == "" {
			t.Errorf("%+v", events)
		}
	}
	sink.fail = false
	sink.mu.Unlock()
	eventually(t, "delivery", func() bool { return a.count(`select count(*) from usage_events where sent_at is null`) == 0 })
}
