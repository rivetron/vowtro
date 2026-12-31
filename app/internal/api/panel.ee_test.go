// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
)

// panel is what a customer's server and page do together for someone signed in there.
func (a *app) panel(crm *client, email string) *client {
	a.t.Helper()
	c := a.client()
	c.key = crm.ok("POST", "/panel/sessions", map[string]any{"email": email})["token"].(string)
	return c
}

func (a *app) confirmed(crm *client, email string, code func() string) *client {
	a.t.Helper()
	c := a.panel(crm, email)
	c.key = c.ok("POST", "/panel/confirm", map[string]any{"code": code()})["token"].(string)
	return c
}

func TestPanelInsideAnotherPlatform(t *testing.T) {
	a := start(t, nil).on("growth").connect()
	a.admin.ok("PUT", "/modules/panel", map[string]any{"enabled": true})
	crm, approver := a.keyed("panel:open"), a.signedIn("approver")
	code := a.twoStep(approver)
	id := a.open("erasure", "asha@example.com", nil)
	a.waitStatus(id, "awaiting_approval")
	approve := map[string]any{"round": 1, "choices": []core.Choice{}}

	crm.refused(403, "not on the Vowtro team", "POST", "/panel/sessions", map[string]any{"email": "stranger@vowtro.test"})
	crm.refused(400, "unknown field", "POST", "/panel/sessions", map[string]any{"email": "approver@vowtro.test", "role": "admin"})

	// The customer's platform alone only gets someone in to look, whatever their role is.
	panel := a.panel(crm, " Approver@vowtro.test")
	panel.refused(403, "permission", "POST", "/requests/"+id+"/approve", approve)
	if panel.ok("GET", "/requests/"+id, nil)["subject"] != nil {
		t.Fatal("the person's details show before the approver confirmed")
	}
	session := panel.ok("GET", "/session", nil)
	if session["user"].(map[string]any)["role"] != "viewer" || session["panel"].(map[string]any)["own_role"] != "approver" {
		t.Fatal(session)
	}

	// Their own code lets them act, and the page around the panel does not get the token that can.
	outer := panel.key
	panel.refused(400, "wrong", "POST", "/panel/confirm", map[string]any{"code": "000000"})
	panel.key = panel.ok("POST", "/panel/confirm", map[string]any{"code": code()})["token"].(string)
	if panel.ok("GET", "/requests/"+id, nil)["subject"] == nil {
		t.Fatal("a confirmed approver cannot see who the person is")
	}
	panel.refused(400, "decide what", "POST", "/requests/"+id+"/approve", approve)
	old := a.client()
	old.key = outer
	old.refused(401, "has ended", "GET", "/requests", nil)

	// The evidence says who it was and where.
	panel.ok("POST", "/requests/"+id+"/finish", map[string]any{"outcome": "Asked to keep the account", "new_signup": false, "answered": false})
	here := func(e core.Evidence) bool { return e.Actor == "approver in panel:open" }
	if d := a.request(id); !slices.ContainsFunc(d.Evidence, here) {
		t.Fatalf("%+v", d.Evidence)
	}

	// A panel's token is not a sign-in to Vowtro itself.
	req, err := http.NewRequest("GET", a.url+"/api/v1/requests", nil)
	must(t, err)
	req.AddCookie(&http.Cookie{Name: "vowtro", Value: panel.key})
	res, err := http.DefaultClient.Do(req)
	must(t, err)
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatal("a panel's token works as a sign-in cookie")
	}

	// A lower role, a person switched off, the module and the key all count at once.
	var user string
	must(t, a.db.QueryRow(t.Context(), `select id::text from users where email = 'approver@vowtro.test'`).Scan(&user))
	a.admin.ok("PUT", "/users/"+user, map[string]any{"role": "viewer", "disabled": false})
	panel.refused(403, "permission", "POST", "/requests/"+id+"/approve", approve)
	a.panel(crm, "approver@vowtro.test").refused(403, "only lets you look", "POST", "/panel/confirm", map[string]any{"code": "000000"})
	a.admin.ok("PUT", "/modules/panel", map[string]any{"enabled": false})
	panel.refused(404, "switched off", "GET", "/requests", nil)
	crm.refused(404, "switched off", "POST", "/panel/sessions", map[string]any{"email": "approver@vowtro.test"})
	a.admin.ok("PUT", "/modules/panel", map[string]any{"enabled": true})
	panel.ok("GET", "/overview", nil)
	a.admin.ok("PUT", "/users/"+user, map[string]any{"role": "viewer", "disabled": true})
	panel.refused(401, "has ended", "GET", "/overview", nil)
	crm.refused(403, "not on the Vowtro team", "POST", "/panel/sessions", map[string]any{"email": "approver@vowtro.test"})
	mira := a.panel(crm, "admin@vowtro.test")
	mira.refused(403, "two_step_missing", "POST", "/panel/confirm", map[string]any{"code": "000000"})
	for _, k := range a.admin.ok("GET", "/keys", nil)["keys"].([]any) {
		a.admin.ok("DELETE", "/keys/"+k.(map[string]any)["id"].(string), nil)
	}
	mira.refused(401, "has ended", "GET", "/overview", nil)
}

func TestWhoMayShowThePanel(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.SecureCookies = true }).on("growth")
	// The sign-in cookie needs https, which this test server does not have.
	ctx, mira := t.Context(), core.Actor{Name: "Mira"}
	allowed := func(path string) string {
		res, err := http.Get(a.url + path)
		must(t, err)
		res.Body.Close()
		_, sites, _ := strings.Cut(res.Header.Get("Content-Security-Policy"), "frame-ancestors ")
		return sites
	}
	must(t, a.core.SavePanel(ctx, mira, core.PanelSettings{Sites: []string{"https://CRM.example.com/", "https://desk.example.com:8443"}}))
	if got := allowed("/panel"); got != "'none'" {
		t.Error("shown while the module is off:", got)
	}
	must(t, a.core.SetModule(ctx, mira, "panel", true))
	if got := allowed("/panel"); got != "https://crm.example.com https://desk.example.com:8443" {
		t.Error(got)
	}
	for _, path := range []string{"/", "/settings", "/panel/", "/panel/x"} {
		if got := allowed(path); got != "'none'" {
			t.Errorf("%s may be shown by %s", path, got)
		}
	}
	for _, bad := range []string{"http://crm.example.com", "https://*.example.com", "https://a.example;script-src", "https://a.example *", "javascript:alert(1)", "*"} {
		if a.core.SavePanel(ctx, mira, core.PanelSettings{Sites: []string{bad}}) == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestPlansWithoutThePanel(t *testing.T) {
	a := start(t, nil).on("starter")
	a.admin.refused(403, "Growth and Enterprise", "PUT", "/modules/panel", map[string]any{"enabled": true})
	a.on("growth").admin.ok("PUT", "/modules/panel", map[string]any{"enabled": true})
	crm := a.keyed("panel:open")
	panel := a.panel(crm, "admin@vowtro.test")

	// A panel that is open stops with the plan, and comes back with it. The choice to use it is kept.
	a.on("starter")
	panel.refused(403, "Growth and Enterprise", "GET", "/requests", nil)
	crm.refused(403, "Growth and Enterprise", "POST", "/panel/sessions", map[string]any{"email": "admin@vowtro.test"})
	if sites, err := a.core.PanelSites(t.Context()); err != nil || sites != nil {
		t.Fatal(sites, err)
	}
	a.on("enterprise")
	panel.ok("GET", "/requests", nil)
}

func TestACardAboutOneCustomer(t *testing.T) {
	a := start(t, nil).on("growth").connect()
	a.admin.ok("PUT", "/modules/panel", map[string]any{"enabled": true})
	a.admin.ok("PUT", "/purposes", map[string]any{"key": "orders", "name": "Orders", "legal_basis": "contract"})
	a.signedIn("viewer")
	asha := map[string]any{"email": "asha@example.com"}
	a.admin.ok("POST", "/consents", map[string]any{"subject": asha, "purposes": []string{"marketing", "support"}, "notice_version": "1"})
	other := a.open("erasure", "kabir@example.com", nil)
	id := a.open("withdrawal", "asha@example.com", map[string]any{"purposes": []string{"marketing"}})
	a.waitStatus(id, "awaiting_approval")

	crm := a.keyed("panel:open")
	card := func(person map[string]any) *client {
		c := a.client()
		c.key = crm.ok("POST", "/panel/sessions", map[string]any{"email": "viewer@vowtro.test", "person": person})["token"].(string)
		return c
	}
	c := card(map[string]any{"email": " Asha@Example.com "})
	got := c.ok("GET", "/panel/person", nil)
	states := map[string]any{}
	for _, u := range got["uses"].([]any) {
		states[u.(map[string]any)["name"].(string)] = u.(map[string]any)["state"]
	}
	if states["Marketing"] != "withdrawn" || states["Support"] != "agreed" || states["Orders"] != "other" {
		t.Fatalf("uses %v", states)
	}
	requests := got["requests"].([]any)
	if len(requests) != 1 || requests[0].(map[string]any)["id"] != id || got["person"] != "a***@example.com" {
		t.Fatalf("card %v", got)
	}
	// The browser holds this token, so it must open nothing but the card.
	if c.ok("GET", "/session", nil)["panel"].(map[string]any)["about_person"] != true {
		t.Fatal("the page cannot tell that this is a card")
	}
	for _, path := range []string{"/requests", "/requests/" + id, "/requests/" + other, "/overview", "/evidence"} {
		c.refused(403, "permission", "GET", path, nil)
	}
	c.refused(403, "permission", "POST", "/panel/confirm", map[string]any{"code": "000000"})
	// And a panel about everything has no card.
	a.panel(crm, "viewer@vowtro.test").refused(403, "permission", "GET", "/panel/person", nil)
	crm.refused(400, "at least one", "POST", "/panel/sessions", map[string]any{"email": "viewer@vowtro.test", "person": map[string]any{}})

	// Someone nobody knows looks like exactly that.
	if got := card(map[string]any{"external_id": "77"}).ok("GET", "/panel/person", nil); len(got["requests"].([]any)) != 0 || len(got["uses"].([]any)) != 3 {
		t.Fatalf("stranger %v", got)
	}
	if a.count(`select count(*) from sessions where encode(person_enc, 'escape') like '%example.com%'`) != 0 {
		t.Fatal("the session names the person")
	}

	// An objection counts at once, and until they agree again.
	a.admin.ok("PUT", "/modules/gdpr", map[string]any{"enabled": true})
	a.open("objection", "asha@example.com", map[string]any{"purposes": []string{"support"}})
	state := func() any {
		for _, u := range c.ok("GET", "/panel/person", nil)["uses"].([]any) {
			if u.(map[string]any)["name"] == "Support" {
				return u.(map[string]any)["state"]
			}
		}
		return nil
	}
	if s := state(); s != "stopped" {
		t.Fatalf("after objecting: %v", s)
	}
	a.admin.ok("POST", "/consents", map[string]any{"subject": asha, "purposes": []string{"support"}, "notice_version": "2"})
	if s := state(); s != "agreed" {
		t.Fatalf("after agreeing again: %v", s)
	}
}
