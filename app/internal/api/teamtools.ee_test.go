// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package api

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/demo"
	"github.com/rivetron/vowtro/internal/licence"
)

type fields = map[string]string

var teamToolFields = map[string]fields{
	"slack":       {"url": demo.SlackAddress},
	"teams":       {"url": "https://prod-01.westeurope.logic.azure.example/workflows/abc/triggers/manual?sig=s3cret"},
	"google_chat": {"url": "https://chat.googleapis.com/v1/spaces/AAA/messages?key=k&token=s3cret"},
	"mattermost":  {"url": "https://chat.company.example/hooks/s3cret"},
	"discord":     {"url": "https://discord.com/api/webhooks/1/s3cret"},
	"zoho_cliq":   {"url": "https://cliq.zoho.in/api/v2/channelsbyname/privacy/message?zapikey=s3cret"},
	"pagerduty":   {"key": "0123456789abcdef0123456789abcdef", "region": "EU"},
	"jira":        {"site": demo.JiraSite, "email": demo.JiraEmail, "token": demo.JiraToken, "project": "PRIV", "type": "Task"},
	"linear":      {"key": "lin_api_s3cret", "team": "9cfb482a-81e3-4154-b5b9-2c805e70a02d"},
	"asana":       {"token": "asana-s3cret", "project": "1204000000000000"},
}

func (a *app) addTool(kind string, events ...string) string {
	a.t.Helper()
	return a.admin.ok("POST", "/endpoints", map[string]any{"kind": kind, "name": "#privacy", "fields": teamToolFields[kind], "events": events})["endpoint"].(map[string]any)["id"].(string)
}

// posts are the ones for one tool, by the name the pretend company gives it.
func (a *app) posts(tool string) (out []demo.Post) {
	for _, p := range a.tools.Posts() {
		if p.Tool == tool {
			out = append(out, p)
		}
	}
	return out
}

func TestEveryTeamToolGetsAMessage(t *testing.T) {
	a := start(t, nil).on("growth").connect()
	list := a.admin.ok("GET", "/endpoints", nil)
	offered := list["tools"].([]any)
	if len(offered) != len(teamToolFields) || list["tools_in_plan"] != true {
		t.Fatalf("%d tools, in plan %v", len(offered), list["tools_in_plan"])
	}
	for _, o := range offered {
		id := a.addTool(o.(map[string]any)["key"].(string), "request.completed", "request.needs_approval")
		a.admin.ok("POST", "/endpoints/"+id+"/test", nil)
	}
	id := a.open("erasure", "asha@example.com", map[string]any{"message": "Please delete me. Asha, 9800000001"})
	ref := a.waitStatus(id, "awaiting_approval").Ref
	for _, o := range offered {
		name := o.(map[string]any)["name"].(string)
		eventually(t, name+" to hear about it", func() bool { return len(a.posts(name)) == 2 })
		test, real := a.posts(name)[0], a.posts(name)[1]
		if test.Title != "This is a test from Vowtro" || test.Link != "http://vowtro.test/" {
			t.Errorf("%s test: %+v", name, test)
		}
		if real.Title != "Request "+ref+" is ready for your approval" || real.Link != "http://vowtro.test/requests/"+id {
			t.Errorf("%s: %+v", name, real)
		}
		if name != "PagerDuty" && real.Detail != "Deletion request" {
			t.Errorf("%s says %q", name, real.Detail)
		}
		for _, personal := range []string{"asha", "9800000001", "delete me"} {
			if strings.Contains(strings.ToLower(real.Raw), personal) {
				t.Errorf("%s was told %q", name, personal)
			}
		}
	}
	if p := a.posts("PagerDuty")[1]; p.Host != "events.eu.pagerduty.com" || !strings.Contains(p.Raw, `"dedup_key":"vowtro-`) {
		t.Errorf("%+v", p)
	}
	if p := a.posts("Jira")[1]; p.Key != "Basic "+base64.StdEncoding.EncodeToString([]byte(demo.JiraEmail+":"+demo.JiraToken)) || p.Path != "rest/api/3/issue" {
		t.Errorf("%+v", p)
	}
	if p := a.posts("Linear")[1]; p.Key != "lin_api_s3cret" {
		t.Errorf("Linear takes the key as it is, not %q", p.Key)
	}

	// The addresses open the tools, so they are nowhere in the clear.
	b, _ := json.Marshal(a.admin.ok("GET", "/endpoints", nil))
	if strings.Contains(string(b), "s3cret") || strings.Contains(string(b), "demoonly") || !strings.Contains(string(b), "hooks.slack.com") {
		t.Errorf("the list shows %s", b)
	}
	if n := a.count(`select count(*) from event_endpoints e where e::text like '%s3cret%' or encode(secret_enc, 'escape') like '%s3cret%'`); n != 0 {
		t.Error("an address is stored in the clear")
	}
	if n := a.count(`select count(*) from evidence where summary = 'Slack connected'`); n != 1 {
		t.Errorf("%d entries say Slack was connected", n)
	}
}

func TestATeamToolSaysWhatIsWrong(t *testing.T) {
	a := start(t, nil).on("growth")
	a.admin.refused(400, "too much for a chat", "POST", "/endpoints", map[string]any{"kind": "slack", "name": "#x", "fields": teamToolFields["slack"], "events": []string{"evidence.added"}})
	for _, bad := range []struct{ kind, field, value, says string }{
		{"slack", "url", "https://evil.example/hooks.slack.com/services/T/B/x", "starts with https://hooks.slack.com"},
		{"slack", "url", "https://hooks.slack.com@evil.example/services/x", "starts with https://hooks.slack.com"},
		{"teams", "url", "https://company.webhook.office.com/webhookb2/x", "switched off"},
		{"teams", "url", "http://teams.example/x", "https"},
		{"zoho_cliq", "url", "https://cliq.zoho.com/api/v2/channelsbyname/x/message", "zapikey"},
		{"pagerduty", "region", "Mars", "service region"},
		{"pagerduty", "key", "short", "32"},
		{"jira", "site", "https://jira.evil.example", "atlassian.net"},
		{"jira", "token", "line\r\nX-Other: 1", "API token"},
		{"linear", "team", "", "team id is required"},
	} {
		in := fields{}
		for k, v := range teamToolFields[bad.kind] {
			in[k] = v
		}
		in[bad.field] = bad.value
		a.admin.refused(400, bad.says, "POST", "/endpoints", map[string]any{"kind": bad.kind, "name": "x", "fields": in, "events": []string{"request.closed"}})
	}
	a.admin.refused(400, "unknown tool", "POST", "/endpoints", map[string]any{"kind": "fax", "name": "x", "events": []string{"request.closed"}})
	a.admin.refused(400, "at least one event", "POST", "/endpoints", map[string]any{"kind": "slack", "name": "x", "fields": teamToolFields["slack"]})

	// Linear answers 200 to a call it refused.
	refused := fields{"key": "refused-key", "team": teamToolFields["linear"]["team"]}
	id := a.admin.ok("POST", "/endpoints", map[string]any{"kind": "linear", "name": "x", "fields": refused, "events": []string{"request.closed"}})["endpoint"].(map[string]any)["id"].(string)
	a.admin.refused(502, "check the key", "POST", "/endpoints/"+id+"/test", nil)
	a.admin.ok("DELETE", "/endpoints/"+id, nil)
}

// Starter can buy the tools and more websites. When the licence is over both stop, and nothing else does.
func TestAddOns(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	must(t, err)
	a := start(t, nil, func(c *config.Config) { c.LicenceKey = base64.StdEncoding.EncodeToString(public) }).connect()
	install := a.admin.ok("GET", "/plan", nil)["install"].(string)
	key := func(l licence.Licence) string {
		l.Company, l.Install, l.Plan = "Shopwell", install, "starter"
		k, err := licence.Sign(private, l)
		must(t, err)
		return k
	}
	soon := time.Now().Add(time.Hour)
	slack := map[string]any{"kind": "slack", "name": "#privacy", "fields": teamToolFields["slack"], "events": []string{"request.received"}}
	a.admin.refused(403, "add-on to Starter", "POST", "/endpoints", slack)
	a.admin.ok("PUT", "/plan", map[string]any{"licence": key(licence.Licence{Expires: soon})})
	a.admin.refused(403, "add-on to Starter", "POST", "/endpoints", slack)

	p := a.admin.ok("PUT", "/plan", map[string]any{"licence": key(licence.Licence{TeamTools: true, ExtraSites: 2, Expires: soon})})
	plan, extra := p["plan"].(map[string]any), p["add_ons"].(map[string]any)
	if plan["sites"] != 5.0 || plan["tools"] != true || plan["panel"] != false || extra["sites"] != 2.0 || extra["tools"] != true {
		t.Fatal(p)
	}
	id := a.addTool("slack", "request.needs_approval")
	a.admin.ok("POST", "/endpoints/"+id+"/test", nil)

	_, err = a.db.Exec(t.Context(), `update settings set value = to_jsonb($1::text) where key = 'licence'`,
		key(licence.Licence{TeamTools: true, ExtraSites: 2, Expires: time.Now().Add(-20 * 24 * time.Hour)}))
	must(t, err)
	p = a.admin.ok("GET", "/plan", nil)
	if p["plan"].(map[string]any)["tools"] != false || p["add_ons"].(map[string]any)["sites"] != 0.0 {
		t.Fatal("the add-ons outlive the licence", p)
	}
	a.admin.refused(403, "add-on to Starter", "POST", "/endpoints/"+id+"/test", nil)
	a.open("erasure", "asha@example.com", nil)
	eventually(t, "Slack to pause", func() bool {
		return a.count(`select count(*) from event_endpoints where last_status = 'Paused: not in your plan'`) == 1
	})
	if n := len(a.posts("Slack")); n != 1 {
		t.Fatalf("%d messages went out without a plan", n)
	}
	// The key alone switches it back on.
	a.admin.ok("PUT", "/plan", map[string]any{"licence": key(licence.Licence{TeamTools: true, Expires: soon})})
	a.admin.ok("POST", "/endpoints/"+id+"/test", nil)
}
