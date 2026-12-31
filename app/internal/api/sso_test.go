package api

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/demo"
)

func (a *app) ssoInput(change ...map[string]any) map[string]any {
	in := map[string]any{"name": demo.IDPName, "issuer": a.toolsU + "/idp", "client_id": demo.IDPClient, "secret": demo.IDPSecret}
	for _, c := range change {
		for k, v := range c {
			in[k] = v
		}
	}
	return in
}

// open1 opens one address as a browser would, and returns where it is sent next.
func (c *client) open1(method, address string, form url.Values) string {
	c.t.Helper()
	browser := *c.http
	browser.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequest(method, address, strings.NewReader(form.Encode()))
	must(c.t, err)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := browser.Do(req)
	must(c.t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusSeeOther {
		c.t.Fatalf("%s %s: %d %s", method, address, res.StatusCode, b)
	}
	return res.Header.Get("Location")
}

// atProvider picks an account and returns the address that leads back to Vowtro.
func (a *app) atProvider(c *client, account, to string) string {
	a.t.Helper()
	there := c.open1("GET", a.url+"/api/v1/sso/start?to="+url.QueryEscape(to), nil)
	return strings.Replace(c.open1("POST", there, url.Values{"as": {account}}), "http://vowtro.test", a.url, 1)
}

// sso signs someone in through the pretend provider. It returns them and the page they land on.
func (a *app) sso(account string) (*client, string) {
	a.t.Helper()
	c := a.client()
	return c, c.open1("GET", a.atProvider(c, account, "/"), nil)
}

func (a *app) lands(account, want string) *client {
	a.t.Helper()
	c, got := a.sso(account)
	if got != want {
		a.t.Fatalf("%s landed on %s, want %s", account, got, want)
	}
	return c
}

// staff puts the pretend provider's people on the team. The admin from the setup has another address.
func (a *app) staff() {
	a.t.Helper()
	for _, u := range [][2]string{{"admin", "admin"}, {"meera", "approver"}, {"viewer", "viewer"}} {
		a.admin.ok("POST", "/users", map[string]any{"email": u[0] + "@demo.example", "name": u[0], "role": u[1], "password": "a long password"})
	}
}

func TestSignInWithTheCompanysAccount(t *testing.T) {
	a := start(t, nil)
	stranger := a.client()
	if stranger.ok("GET", "/session", nil)["sso"] != nil {
		t.Fatal("the button is there before it is set up")
	}
	if got := stranger.open1("GET", a.url+"/api/v1/sso/start", nil); got != "/?sso=failed" {
		t.Fatal(got)
	}
	a.admin.refused(400, "at least 12", "POST", "/users", map[string]any{"email": "x@demo.example", "name": "x", "role": "viewer", "password": ""})
	saved := a.admin.ok("PUT", "/sso", a.ssoInput())
	if saved["redirect_url"] != "http://vowtro.test/api/v1/sso/callback" || saved["on"] != true {
		t.Fatal(saved)
	}
	if _, b := a.admin.raw("GET", "/api/v1/sso", nil); strings.Contains(string(b), "secret") {
		t.Fatalf("the client secret is shown: %s", b)
	}
	if door := stranger.ok("GET", "/session", nil)["sso"].(map[string]any); door["name"] != demo.IDPName || len(door) != 2 {
		t.Fatal("strangers see more than the button needs", door)
	}

	// Nobody gets in who is not on the team, and joining needs no password now.
	a.lands("vani", "/?sso=team").refused(401, "sign in", "GET", "/overview", nil)
	a.admin.ok("POST", "/users", map[string]any{"email": "viewer@demo.example", "name": "Vani", "role": "viewer", "password": ""})
	vani := a.lands("vani", "/")
	if u := vani.ok("GET", "/session", nil)["user"].(map[string]any); u["role"] != "viewer" || u["by_sso"] != true || u["has_password"] != false {
		t.Fatal(u)
	}
	vani.refused(403, "permission", "GET", "/users", nil)
	stranger.refused(401, "wrong", "POST", "/login", map[string]any{"email": "viewer@demo.example", "password": ""})

	// They land on the page they asked for, but only on this site.
	c := a.client()
	if got := c.open1("GET", a.atProvider(c, "vani", "/requests?open=true"), nil); got != "/requests?open=true" {
		t.Fatal(got)
	}
	if got := c.open1("GET", a.atProvider(c, "vani", "//evil.example/x"), nil); got != "/" {
		t.Fatal(got)
	}

	// The way back works once, in the browser that began, with the state it was given.
	back := a.atProvider(c, "vani", "/")
	if got := a.client().open1("GET", back, nil); got != "/?sso=expired" {
		t.Fatal("another browser finished the sign-in", got)
	}
	if got := c.open1("GET", back, nil); got != "/" {
		t.Fatal(got)
	}
	if got := c.open1("GET", back, nil); got != "/?sso=expired" {
		t.Fatal("used twice", got)
	}
	c = a.client()
	if got := c.open1("GET", a.atProvider(c, "vani", "/")+"x", nil); got != "/?sso=expired" {
		t.Fatal("a wrong state was accepted", got)
	}

	// Without a password they can still choose one, right after they came from the provider.
	vani.ok("POST", "/password", map[string]any{"current": "", "next": "a long password"})
	_, err := a.db.Exec(t.Context(), `update sessions set created_at = now() - interval '16 minutes'`)
	must(t, err)
	vani.refused(403, "in again first", "POST", "/password", map[string]any{"current": "", "next": "another password"})
	a.client().ok("POST", "/login", map[string]any{"email": "viewer@demo.example", "password": "a long password"})

	// A disabled person is out at once, whatever the provider says.
	for _, u := range a.admin.list("/users") {
		if u["email"] == "viewer@demo.example" {
			a.admin.ok("PUT", "/users/"+u["id"].(string), map[string]any{"role": "viewer", "disabled": true})
		}
	}
	vani.refused(401, "sign in", "GET", "/overview", nil)
	a.lands("vani", "/?sso=team")
}

func TestWhatTheProviderSaysIsChecked(t *testing.T) {
	a := start(t, nil)
	a.staff()
	a.admin.ok("PUT", "/sso", a.ssoInput())
	set := func(k string, v any) func(map[string]any) { return func(c map[string]any) { c[k] = v } }
	try := func(name, want string, change func(map[string]any)) {
		t.Helper()
		a.tools.IDP.Change = change
		if _, got := a.sso("vani"); got != want {
			t.Errorf("%s: landed on %s, want %s", name, got, want)
		}
	}
	try("not verified", "/?sso=email", set("email_verified", false))
	try("says nothing about it", "/?sso=email", func(c map[string]any) { delete(c, "email_verified") })
	try("made for another app", "/?sso=failed", set("aud", "someone-else"))
	try("made by another provider", "/?sso=failed", set("iss", "https://evil.example"))
	try("made for another sign-in", "/?sso=failed", set("nonce", "old"))
	try("ended", "/?sso=failed", set("exp", 1))
	try("nobody", "/?sso=failed", set("sub", ""))
	if n := a.count(`select count(*) from sessions where sso`); n != 0 {
		t.Fatal(n, "sessions from refused sign-ins")
	}

	// After the first time it goes by the account. A new address is the same person, and the old address in new
	// hands is not.
	try("first time", "/", nil)
	try("got a new address", "/", set("email", "vani.new@demo.example"))
	try("someone else has the address now", "/?sso=changed", set("sub", "new-hire"))
	var vani string
	must(t, a.db.QueryRow(t.Context(), `select id::text from users where email = 'viewer@demo.example'`).Scan(&vani))
	a.admin.ok("DELETE", "/users/"+vani+"/sso", nil)
	a.admin.refused(404, "", "DELETE", "/users/"+vani+"/sso", nil)
	try("an admin allowed the new account", "/", set("sub", "new-hire"))
}

func TestAProviderIsReplacedDuringASignIn(t *testing.T) {
	a := start(t, nil)
	a.staff()
	a.admin.ok("PUT", "/sso", a.ssoInput())
	a.tools.IDP.Change = func(map[string]any) {
		a.tools.IDP.Change = nil
		a.admin.ok("PUT", "/sso", a.ssoInput(map[string]any{"client_id": "another"}))
	}
	c := a.lands("vani", "/?sso=expired")
	if c.ok("GET", "/session", nil)["user"] != nil {
		t.Fatal("the old provider still let someone in")
	}
}

func TestTheSecondStepAfterTheProvider(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.TwoStepOptional = false })
	a.twoStep(a.admin)
	a.staff()
	a.admin.ok("PUT", "/sso", a.ssoInput())
	password := map[string]any{"email": "meera@demo.example", "password": "a long password"}

	// An approver without a second step can do nothing but set it up. Their password is not needed for that.
	meera := a.lands("meera", "/")
	meera.refused(403, "two_step_missing", "GET", "/overview", nil)
	a.client().refused(403, "a password alone is not enough", "POST", "/login", password)
	if a.client().ok("GET", "/session", nil)["user"] != nil {
		t.Fatal("signed in")
	}
	code := a.twoStep(meera)
	meera.ok("GET", "/overview", nil)

	// From then on, the provider alone opens nothing.
	again := a.lands("meera", "/?sso=code")
	again.refused(401, "sign in", "GET", "/overview", nil)
	if again.ok("GET", "/session", nil)["user"] != nil {
		t.Fatal("signed in without the code")
	}
	again.refused(401, "wrong", "POST", "/sso/code", map[string]any{"code": "000000"})
	again.ok("POST", "/sso/code", map[string]any{"code": code()})
	again.ok("GET", "/overview", nil)
	again.refused(400, "too long", "POST", "/sso/code", map[string]any{"code": code()})
	guess := a.lands("meera", "/?sso=code")
	for range 9 {
		guess.refused(401, "wrong", "POST", "/sso/code", map[string]any{"code": "000000"})
	}
	guess.refused(429, "too many", "POST", "/sso/code", map[string]any{"code": code()})

	// A company whose provider asks for it can leave that to the provider, and take it back.
	a.admin.ok("PUT", "/sso", a.ssoInput(map[string]any{"second_step": true}))
	mira := a.lands("mira", "/")
	mira.ok("GET", "/overview", nil)
	a.lands("meera", "/").ok("GET", "/overview", nil)
	a.admin.ok("PUT", "/sso", a.ssoInput(map[string]any{"second_step": false, "secret": ""}))
	mira.refused(403, "two_step_missing", "GET", "/overview", nil)
}

// Guesses sent at the same moment, each from another address, must not all be checked before the first one counts.
func TestManyGuessesAtOnceAfterTheProvider(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.TwoStepOptional, c.TrustProxy = false, true })
	a.twoStep(a.admin)
	a.staff()
	a.admin.ok("PUT", "/sso", a.ssoInput())
	a.twoStep(a.lands("meera", "/"))
	guess := a.lands("meera", "/?sso=code")

	var checked atomic.Int32
	var all sync.WaitGroup
	for i := range 200 {
		all.Go(func() {
			req, err := http.NewRequest("POST", a.url+"/api/v1/sso/code", strings.NewReader(`{"code":"000000"}`))
			if err != nil {
				t.Error(err)
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i))
			res, err := guess.http.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			res.Body.Close()
			if res.StatusCode == http.StatusUnauthorized {
				checked.Add(1)
			}
		})
	}
	all.Wait()
	if n := checked.Load(); n > 50 {
		t.Fatalf("%d guesses were checked", n)
	}
}

func TestPasswordsCanBeSwitchedOff(t *testing.T) {
	a := start(t, nil)
	a.staff()
	only := map[string]any{"only": true, "secret": ""}
	a.admin.ok("PUT", "/sso", a.ssoInput())
	a.admin.refused(400, "sign in with "+demo.IDPName+" yourself", "PUT", "/sso", a.ssoInput(only))
	mira := a.lands("mira", "/")
	mira.ok("PUT", "/sso", a.ssoInput(only))
	a.admin.refused(401, "sign in", "GET", "/overview", nil)
	a.client().refused(403, "passwords are switched off", "POST", "/login", map[string]any{"email": "admin@demo.example", "password": "a long password"})
	a.client().refused(401, "wrong", "POST", "/login", map[string]any{"email": "admin@demo.example", "password": "a wrong password"})

	// Whoever runs the server can always get back in.
	fresh, err := a.core.ResetPassword(t.Context(), "admin@vowtro.test")
	must(t, err)
	a.admin.ok("POST", "/login", map[string]any{"email": "admin@vowtro.test", "password": fresh})

	// Switching it off ends those sessions, and never locks every admin out.
	_, err = a.db.Exec(t.Context(), `update users set password_hash = null where role = 'admin'`)
	must(t, err)
	a.admin.refused(409, "a password first", "DELETE", "/sso", nil)
	a.lands("mira", "/").ok("POST", "/password", map[string]any{"current": "", "next": "another password"})
	a.admin.ok("DELETE", "/sso", nil)
	mira.refused(401, "sign in", "GET", "/overview", nil)
}

func TestSettingUpSingleSignOn(t *testing.T) {
	a := start(t, nil)
	for _, c := range []struct {
		want   string
		change map[string]any
	}{
		{"client secret is needed", map[string]any{"secret": ""}},
		{"cannot be used", map[string]any{"issuer": a.toolsU + "/nothing"}},
		{"cannot be used", map[string]any{"issuer": strings.Replace(a.toolsU, "127.0.0.1", "localhost", 1) + "/idp"}},
		{"private Microsoft account", map[string]any{"issuer": "https://login.microsoftonline.com/9188040d-6c67-4c5b-b112-36a304b66dad/v2.0"}},
		{"full http or https address", map[string]any{"issuer": "file:///etc/passwd"}},
		{"name is required", map[string]any{"name": " "}},
	} {
		a.admin.refused(400, c.want, "PUT", "/sso", a.ssoInput(c.change))
	}
	a.admin.ok("PUT", "/sso", a.ssoInput(map[string]any{"issuer": a.toolsU + "/idp/.well-known/openid-configuration"}))
	a.admin.ok("PUT", "/sso", a.ssoInput(map[string]any{"name": "Work", "secret": ""}))
	a.admin.refused(400, "secret again", "PUT", "/sso", a.ssoInput(map[string]any{"client_id": "other", "secret": ""}))
}

func TestSingleSignOnOnAServerWeRun(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.AllowPrivateNetworks = false })
	a.admin.refused(400, "must start with https", "PUT", "/sso", a.ssoInput())
	a.admin.refused(400, "private address", "PUT", "/sso", a.ssoInput(map[string]any{"issuer": "https://127.0.0.1/idp"}))
}
