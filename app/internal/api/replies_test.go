package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rivetron/vowtro/internal/core"
)

// sent fills in the public form and returns the request it opened.
func (a *app) sent(kind string, more map[string]any) (string, map[string]any) {
	a.t.Helper()
	body := map[string]any{"kind": kind, "subject": map[string]any{"email": "asha@example.com"}}
	for k, v := range more {
		body[k] = v
	}
	out := a.client().ok("POST", "/public/requests", body)
	return a.admin.list("/requests")[0]["id"].(string), out
}

func (a *app) told(id string) []string {
	var out []string
	for _, e := range a.request(id).Evidence {
		if strings.HasPrefix(e.Type, "person.") {
			out = append(out, e.Type+": "+e.Summary)
		}
	}
	return out
}

func TestThePersonConfirmsAndHearsWhenItIsDone(t *testing.T) {
	in, withMail := newInbox(t)
	a := start(t, nil, withMail).connect()
	a.admin.ok("PUT", "/languages", map[string]any{"own": "en", "on": []map[string]any{{"code": "en"}, {"code": "de"}}})
	id, out := a.sent("erasure", map[string]any{"language": "de-AT", "message": "Click http://evil.test now"})
	if out["mailed"] != true {
		t.Fatalf("the form says %v", out)
	}
	link := in.token(t, "asha@example.com", 1)
	first := in.to("asha@example.com")[0]
	d := a.request(id)
	if first.subject != d.Ref+": Wir haben Ihre Anfrage" && !strings.Contains(first.body, "Meine Daten löschen") {
		t.Fatalf("first email %+v", first)
	}
	// Anyone can put anything in the form. It must not reach someone else's inbox in our name.
	if strings.Contains(first.body, "evil") {
		t.Fatal("the message from the form is in the email")
	}
	eventually(t, "evidence that they were told", func() bool { return len(a.told(id)) == 1 })
	eventually(t, "the team's email", func() bool {
		all := in.to("admin@vowtro.test")
		return len(all) == 1 && strings.Contains(all[0].subject, "asked to confirm it")
	})

	// Opening the link changes nothing, because mail scanners open every link.
	c := a.client()
	if s := c.ok("POST", "/public/requests/open", map[string]any{"token": link}); s["state"] != "confirm" || s["language"] != "de" || s["ref"] != d.Ref {
		t.Fatalf("page says %v", s)
	}
	if a.request(id).Status != "received" {
		t.Fatal("opening the link started the request")
	}
	// It opens nothing else.
	c.refused(410, "link_ended", "POST", "/public/consent/open", map[string]any{"token": link})
	c.refused(410, "link_ended", "POST", "/public/consent/answer", map[string]any{"token": link, "yes": []string{"marketing"}, "adult": true})
	c.refused(410, "link_ended", "POST", "/public/requests/confirm", map[string]any{"token": link[:len(link)-4] + "AAAA"})

	c.ok("POST", "/public/requests/confirm", map[string]any{"token": link})
	c.ok("POST", "/public/requests/confirm", map[string]any{"token": link})
	d = a.waitStatus(id, "awaiting_approval")
	if d.VerifiedNote != "Confirmed from the inbox of the address they gave" || d.ConfirmedAt == nil || !d.Tells {
		t.Fatalf("after confirming: %+v", d.Request)
	}

	// Keeping something needs a reason that the person can read.
	keep := func(d core.RequestDetail) []core.Choice {
		var choices []core.Choice
		for i, p := range d.Proposal {
			choices = append(choices, core.Choice{SystemID: p.SystemID, Delete: i > 0, Reason: "Tax law"})
		}
		return choices
	}
	a.admin.refused(400, "tell the person", "POST", "/requests/"+id+"/approve", map[string]any{"round": 1, "choices": keep(d)})
	a.admin.ok("POST", "/requests/"+id+"/approve", map[string]any{"round": 1, "choices": keep(d), "answer": "Your invoices stay for eight years.\nThe law asks for it."})
	a.byHand(id)
	eventually(t, "the second email", func() bool { return len(in.to("asha@example.com")) == 2 })
	last := in.to("asha@example.com")[1]
	if !strings.Contains(last.body, "Ihre Anfrage ist abgeschlossen") || !strings.Contains(last.body, "invoices stay for eight years") {
		t.Fatalf("last email %+v", last)
	}
	if s := c.ok("POST", "/public/requests/open", map[string]any{"token": link, "language": "en"}); s["state"] != "finished" || s["language"] != "en" {
		t.Fatalf("page says %v", s)
	}
	a.waitStatus(id, "completed")
	if n := len(in.to("asha@example.com")); n != 2 {
		t.Fatalf("%d emails", n)
	}
	if a.count(`select count(*) from requests where answer_enc is not null or subject_enc is not null`) != 0 {
		t.Fatal("the answer was not wiped")
	}
	if told := a.told(id); len(told) != 2 {
		t.Fatalf("evidence %v", told)
	}
}

// byHand confirms every step that waits for a person.
func (a *app) byHand(id string) {
	a.t.Helper()
	for _, task := range a.waitStatus(id, "deleting").Tasks {
		if task.Status == "needs_person" {
			a.admin.ok("POST", "/tasks/"+task.ID+"/confirm", map[string]any{"note": "Removed by hand"})
		}
	}
}

func TestAnInboxProvesOnlyTheInbox(t *testing.T) {
	in, withMail := newInbox(t)
	a := start(t, nil, withMail).connect()
	id, _ := a.sent("erasure", map[string]any{"subject": map[string]any{"email": "asha@example.com", "phone": "+91 98765 43210"}})
	token := in.token(t, "asha@example.com", 1)
	c := a.client()
	c.ok("POST", "/public/requests/confirm", map[string]any{"token": token})
	if d := a.request(id); d.Status != "received" || d.ConfirmedAt == nil || d.VerifiedAt != nil {
		t.Fatalf("someone else's phone number went along: %+v", d.Request)
	}
	if s := c.ok("POST", "/public/requests/open", map[string]any{"token": token}); s["state"] != "checking" {
		t.Fatalf("page says %v", s)
	}
	// Closing without a word to them sends nothing.
	a.admin.ok("POST", "/requests/"+id+"/finish", map[string]any{"outcome": "Could not reach them"})
	eventually(t, "it to end", func() bool { return a.request(id).Status == "closed" })
	if n := a.count(`select count(*) from jobs where kind = 'mail'`); n != 1 {
		t.Fatalf("%d emails were queued", n)
	}
}

func TestAskingTwiceLooksTheSame(t *testing.T) {
	in, withMail := newInbox(t)
	a := start(t, nil, withMail).connect()
	// Their own server opened this one, so nobody was written to.
	id := a.open("erasure", "asha@example.com", nil)
	a.waitStatus(id, "awaiting_approval")
	if d := a.request(id); d.Tells {
		t.Fatal("Vowtro would write to someone whom the company answers itself")
	}
	if n := a.count(`select count(*) from jobs where kind = 'mail'`); n != 0 {
		t.Fatalf("%d emails were queued", n)
	}
	a.admin.refused(409, "answer them yourself", "POST", "/requests/"+id+"/finish", map[string]any{"outcome": "No", "answer": "No"})

	// The form must not show a stranger that there is one already.
	_, out := a.sent("erasure", nil)
	if out["mailed"] != true || len(a.admin.list("/requests")) != 1 {
		t.Fatalf("the form gave it away: %v", out)
	}
	token := in.token(t, "asha@example.com", 1)
	if body := in.to("asha@example.com")[0].body; !strings.Contains(body, "We are working on your request") || strings.Contains(body, "confirm") {
		t.Fatalf("email %q", body)
	}
	if s := a.client().ok("POST", "/public/requests/open", map[string]any{"token": token}); s["state"] != "working" {
		t.Fatalf("page says %v", s)
	}
	// Three emails a day to one address is the most a stranger can cause. The requests still count.
	for range 2 {
		_, out = a.sent("access", nil)
	}
	if out["mailed"] != true {
		t.Fatal("the third email was held back")
	}
	if _, out = a.sent("grievance", map[string]any{"message": "Hello"}); out["mailed"] != false || len(a.admin.list("/requests")) != 3 {
		t.Fatalf("a fourth email went out, or the request was lost: %v", out)
	}
}

func TestAnAnswerThatDoesNotArrive(t *testing.T) {
	in, withMail := newInbox(t)
	a := start(t, nil, withMail).connect()
	id, _ := a.sent("grievance", map[string]any{"subject": map[string]any{"email": "bounce@example.com"}, "message": "Too many emails"})
	eventually(t, "the team to hear", func() bool {
		return slices.ContainsFunc(in.to("admin@vowtro.test"), func(l letter) bool { return strings.Contains(l.subject, "could not be sent") })
	})
	told := a.told(id)
	if len(told) != 1 || !strings.HasPrefix(told[0], "person.not_told") {
		t.Fatalf("evidence %v", told)
	}
	// What the mail server said may repeat the address. The evidence must not.
	if a.count(`select count(*) from evidence where data::text like '%bounce@%' or summary like '%bounce@%'`)+
		a.count(`select count(*) from jobs where payload::text like '%bounce%' or last_error like '%bounce@%'`) != 0 {
		t.Fatal("the address was stored")
	}
	status := a.admin.ok("GET", "/email", nil)
	if status["on"] != true || status["failed"].(float64) != 1 || !strings.Contains(status["last_error"].(string), "no mailbox") {
		t.Fatalf("email status %v", status)
	}
	a.admin.ok("POST", "/email/test", nil)
	eventually(t, "the test", func() bool {
		return slices.ContainsFunc(in.to("admin@vowtro.test"), func(l letter) bool { return l.subject == "Vowtro can send emails" })
	})
}

func TestWithoutAMailServer(t *testing.T) {
	a := start(t, nil).connect()
	id, out := a.sent("erasure", nil)
	if out["mailed"] != false || a.request(id).Tells {
		t.Fatalf("the form promises an email: %v", out)
	}
	a.admin.ok("POST", "/requests/"+id+"/verify", map[string]any{"note": "Called them"})
	a.approveAll(id)
	a.admin.refused(400, "not set up", "POST", "/email/test", nil)
	if a.admin.ok("GET", "/overview", nil)["no_email"] != true {
		t.Fatal("the overview does not say that nobody hears anything")
	}
}

func TestTheAPIDescriptionMatchesTheRoutes(t *testing.T) {
	a := start(t, nil)
	var doc struct {
		Paths map[string]map[string]struct {
			Permission string `json:"x-permission"`
		}
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Enum []string
				}
			}
		}
	}
	_, b := a.client().raw("GET", "/api/v1/openapi.json", nil)
	must(t, json.Unmarshal(b, &doc))
	found := map[string]string{}
	for path, methods := range doc.Paths {
		for method, o := range methods {
			found[strings.ToUpper(method)+" /api/v1"+path] = o.Permission
		}
	}
	for route, need := range keyRoutes(t) {
		if found[route] != need {
			t.Errorf("%s needs %q, and the description says %q", route, need, found[route])
		}
		delete(found, route)
	}
	if len(found) > 0 {
		t.Errorf("described, but no key can call them: %v", found)
	}
	if got := doc.Components.Schemas["Event"].Properties["event"].Enum; !slices.Equal(got, append(slices.Clone(core.Events), "test")) {
		t.Errorf("events %v", got)
	}
}

// keyRoutes reads from the source which routes an API key can call, and with which permission.
func keyRoutes(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	must(t, err)
	out := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		must(t, err)
		// The consent routes share one variable.
		text := strings.ReplaceAll(string(b), "\", write, func", "\", access{scope: \"consent:write\"}, func")
		for _, m := range regexp.MustCompile(`"([A-Z]+ /api/v1/[^"]*)", access\{[^}]*scope: "([^"]+)"`).FindAllStringSubmatch(text, -1) {
			out[m[1]] = m[2]
		}
	}
	if len(out) != 10 {
		t.Fatalf("found %d routes for keys: %v", len(out), out)
	}
	return out
}

func TestKeysSayWhatIsWrong(t *testing.T) {
	a := start(t, nil).connect()
	key := a.keyed("requests:read")
	id := a.open("access", "asha@example.com", nil)
	ref := a.request(id).Ref
	if got := key.ok("GET", "/requests/"+strings.ToLower(ref), nil); got["id"] != id || got["subject"] != nil {
		t.Fatalf("by reference: %v", got)
	}
	if rows := key.list("/requests?open=true"); len(rows) != 1 || rows[0]["person"] != "a***@example.com" {
		t.Fatalf("list: %v", rows)
	}
	key.refused(404, "not found", "GET", "/requests/VTO-99999", nil)
	key.refused(403, "requests:write", "POST", "/requests", nil)
	key.refused(403, "a person has to sign in", "GET", "/overview", nil)
}

func TestTryingAWebhook(t *testing.T) {
	a := start(t, nil)
	var got map[string]any
	answer := http.StatusOK
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		w.WriteHeader(answer)
	}))
	defer site.Close()
	id := a.admin.ok("POST", "/endpoints", map[string]any{"url": site.URL, "events": []string{"request.closed"}})["endpoint"].(map[string]any)["id"].(string)
	a.admin.ok("POST", "/endpoints/"+id+"/test", nil)
	if got["event"] != "test" {
		t.Fatalf("got %v", got)
	}
	answer = http.StatusInternalServerError
	a.admin.refused(502, "500", "POST", "/endpoints/"+id+"/test", nil)
	a.admin.refused(404, "not found", "POST", "/endpoints/00000000-0000-0000-0000-000000000000/test", nil)
}
