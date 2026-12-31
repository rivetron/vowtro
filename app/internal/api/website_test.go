package api

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/rivetron/vowtro/internal/core"
)

const visitor = "3f2b8c1e-0000-4000-8000-000000000001"

func (a *app) from(origin, method, path, body string) (int, string, http.Header) {
	a.t.Helper()
	req, err := http.NewRequest(method, a.url+path, strings.NewReader(body))
	must(a.t, err)
	req.Header.Set("Origin", origin)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := http.DefaultClient.Do(req)
	must(a.t, err)
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	must(a.t, err)
	return res.StatusCode, string(b), res.Header
}

func (a *app) banner() map[string]any {
	b := a.admin.ok("GET", "/banner", nil)["banner"].(map[string]any)
	delete(b, "version")
	return b
}

func TestCookieBanner(t *testing.T) {
	a := start(t, nil)
	const site, get, choose = "https://shop.example", "/api/v1/public/banner", "/api/v1/public/banner/choices"
	choice := func(action, allowed string) string {
		return `{"visitor":"` + visitor + `","action":"` + action + `","allowed":[` + allowed + `],"version":1}`
	}
	if status, _, h := a.from(site, "GET", get, ""); status != 403 || h.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("a site that is not on the list got the banner", status)
	}
	b := a.banner()
	b["sites"] = []string{"https://Shop.example/", "https://shop.example"}
	if saved := a.admin.ok("PUT", "/banner", b); len(saved["sites"].([]any)) != 1 || saved["version"] != 1.0 {
		t.Fatal(saved)
	}
	status, body, h := a.from(site, "GET", get, "")
	if status != 200 || h.Get("Access-Control-Allow-Origin") != site || !strings.Contains(body, `"mark":true`) {
		t.Fatal(status, body, h)
	}
	if status, _, _ := a.from("https://other.example", "POST", choose, choice("accept", `"analytics"`)); status != 403 {
		t.Fatal("another site saved a choice", status)
	}
	for _, bad := range []string{`{}`, choice("sell", ""), strings.Replace(choice("accept", ""), visitor, "asha@example.com", 1),
		strings.Replace(choice("accept", ""), `"version":1`, `"version":7`, 1)} {
		if status, _, _ := a.from(site, "POST", choose, bad); status != 400 {
			t.Fatal(bad, status)
		}
	}
	for _, c := range []string{choice("accept", `"necessary","analytics","marketing","made_up"`), choice("reject", `"necessary"`)} {
		if status, body, _ := a.from(site, "POST", choose, c); status != 200 {
			t.Fatal(status, body)
		}
	}
	saved := a.admin.list("/banner/choices?visitor=" + visitor)
	if len(saved) != 2 || saved[0]["action"] != "reject" || strings.Contains(string(mustJSON(t, saved)), "made_up") {
		t.Fatal(saved)
	}
	// Only the visitor's latest choice counts.
	counts := a.admin.ok("GET", "/banner", nil)["counts"].(map[string]any)
	if counts["visitors"] != 1.0 || counts["rejected"] != 1.0 || counts["allowed"].(map[string]any)["analytics"] != nil {
		t.Fatal(counts)
	}
	// A browser can take marketing back by itself, and the proof says that it was the browser.
	signal := strings.Replace(choice("signal", `"necessary","analytics"`), `"version":1`, `"version":1,"signal":true`, 1)
	if status, body, _ := a.from(site, "POST", choose, signal); status != 200 {
		t.Fatal(status, body)
	}
	if last := a.admin.list("/banner/choices?visitor=" + visitor)[0]; last["action"] != "signal" || last["signal"] != true {
		t.Fatal(last)
	}
	// Other cross-site calls are still refused.
	if status, _, _ := a.from(site, "POST", "/api/v1/public/requests", `{}`); status != 403 {
		t.Fatal(status)
	}

	b["categories"] = append(b["categories"].([]any), map[string]any{"key": "preferences", "name": "Preferences", "description": "Remember your language."})
	if s := a.admin.ok("PUT", "/banner", b); s["version"] != 2.0 {
		t.Fatal("a new category must be asked about", s["version"])
	}
	b["ask_again"] = true
	if s := a.admin.ok("PUT", "/banner", b); s["version"] != 3.0 {
		t.Fatal(s["version"])
	}
	for field, bad := range map[string]any{"position": "nowhere", "button_side": "middle", "ask_again_days": 0, "title": "", "sites": []string{"shop.example"}, "categories": []any{}} {
		worse := map[string]any{}
		for k, v := range b {
			worse[k] = v
		}
		worse[field] = bad
		a.admin.refused(400, "", "PUT", "/banner", worse)
	}
	a.signedIn("approver").refused(403, "", "PUT", "/banner", b)
	a.admin.ok("PUT", "/modules/cookies", map[string]any{"enabled": false})
	if status, _, _ := a.from(site, "GET", get, ""); status != 404 {
		t.Fatal("the banner is off", status)
	}
}

func TestNoticeFollowsTheMap(t *testing.T) {
	a := start(t, nil).connect()
	a.admin.ok("PUT", "/vendors", map[string]any{"name": "Postbox Mail", "purpose": "newsletters", "data_shared": "email addresses", "contract": "signed"})
	read := func() core.NoticeStatus {
		var n core.NoticeStatus
		_, b := a.admin.raw("GET", "/api/v1/notice", nil)
		must(t, json.Unmarshal(b, &n))
		return n
	}
	n := read()
	all := string(mustJSON(t, n.Drafts["en"]))
	for _, want := range []string{"Orders. We use addresses and locations, email addresses, names", "Postbox Mail, for newsletters", "Until consent is withdrawn", "/request", "Data Protection Board"} {
		if !strings.Contains(all, want) {
			t.Errorf("the draft does not say %q: %s", want, all)
		}
	}
	if strings.Contains(all, "customers.") || strings.Contains(all, "Shop database") || n.Published != nil {
		t.Fatal("the draft shows how the company's systems are built", all)
	}
	a.admin.refused(404, "", "GET", "/public/notice", nil)
	n.Drafts["en"][0].Body = "Shopwell is responsible for your data."
	a.admin.refused(400, "", "POST", "/notice", map[string]any{"sections": []core.Section{{Heading: "Empty"}}})
	a.admin.ok("POST", "/notice", map[string]any{"sections": n.Drafts["en"]})
	if p := a.client().ok("GET", "/public/notice", nil); p["published_by"] != nil || !strings.Contains(string(mustJSON(t, p)), "Shopwell is responsible") {
		t.Fatal(p)
	}
	if url := a.admin.ok("GET", "/session", nil)["notice_url"]; url != "http://vowtro.test/notice" {
		t.Fatal(url)
	}
	// An edited text is not out of date. A changed map makes it so.
	if n = read(); n.Outdated || n.Published.Version != 1 {
		t.Fatalf("%+v", n)
	}
	a.admin.ok("PUT", "/purposes", map[string]any{"key": "fraud", "name": "Fraud checks"})
	if n = read(); !n.Outdated || !slices.ContainsFunc(n.Drafts["en"], func(s core.Section) bool { return strings.Contains(s.Body, "Fraud checks") }) {
		t.Fatalf("%+v", n)
	}
}
