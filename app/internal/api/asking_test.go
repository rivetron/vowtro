package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/demo"
)

// inbox is a mail server that keeps what it gets.
type inbox struct {
	mu   sync.Mutex
	mail []letter
}

type letter struct{ to, from, subject, body, unsubscribe string }

func newInbox(t *testing.T) (*inbox, func(*config.Config)) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { l.Close() })
	in := &inbox{}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go in.talk(conn)
		}
	}()
	return in, func(c *config.Config) { c.SMTPAddr, c.SMTPFrom = l.Addr().String(), "privacy@shop.test" }
}

func (in *inbox) talk(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	say := func(s string) { fmt.Fprint(conn, s+"\r\n") }
	say("220 test")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		switch word := strings.ToUpper(strings.TrimSpace(line)); {
		case word == "DATA":
			say("354 go")
			var b strings.Builder
			for {
				line, err := r.ReadString('\n')
				if err != nil || line == ".\r\n" {
					break
				}
				b.WriteString(strings.TrimPrefix(line, "."))
			}
			m, err := mail.ReadMessage(strings.NewReader(b.String()))
			if err != nil {
				say("550 bad message")
				continue
			}
			body, _ := io.ReadAll(quotedprintable.NewReader(m.Body))
			in.mu.Lock()
			in.mail = append(in.mail, letter{m.Header.Get("To"), m.Header.Get("From"), m.Header.Get("Subject"), string(body), m.Header.Get("List-Unsubscribe")})
			in.mu.Unlock()
			say("250 ok")
		case strings.HasPrefix(word, "RCPT TO:<BOUNCE"):
			say("550 no mailbox for " + line[8:len(line)-2])
		case word == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (in *inbox) to(address string) []letter {
	in.mu.Lock()
	defer in.mu.Unlock()
	var out []letter
	for _, l := range in.mail {
		if l.to == address {
			out = append(out, l)
		}
	}
	return out
}

var linkIn = regexp.MustCompile(`http://vowtro\.test/(?:choices|request)#(\S+)`)

// token waits for the nth email to someone and returns the private link in it.
func (in *inbox) token(t *testing.T, address string, nth int) string {
	t.Helper()
	eventually(t, fmt.Sprintf("email %d to %s", nth, address), func() bool { return len(in.to(address)) >= nth })
	m := linkIn.FindStringSubmatch(in.to(address)[nth-1].body)
	if m == nil {
		t.Fatalf("no link in %q", in.to(address)[nth-1].body)
	}
	return m[1]
}

// asking is a company with an open consent page.
func asking(t *testing.T, change ...func(*config.Config)) (*app, *inbox) {
	t.Helper()
	in, withMail := newInbox(t)
	a := start(t, nil, append([]func(*config.Config){withMail}, change...)...).connect()
	for _, p := range [][2]string{{"marketing", "Offers by email"}, {"support", "Answering your questions"}} {
		a.admin.ok("PUT", "/purposes", map[string]any{"key": p[0], "name": strings.ToUpper(p[0][:1]) + p[0][1:], "description": p[1]})
	}
	a.admin.refused(400, "privacy notice first", "PUT", "/consent-page", page(true))
	a.publish()
	a.admin.ok("PUT", "/languages", languages())
	a.admin.ok("PUT", "/consent-page", page(true))
	return a, in
}

func page(open bool) map[string]any {
	return map[string]any{"open": open, "purposes": []string{"marketing", "support"}}
}

// languages are English and Hindi, with the uses of page in both, and any others.
func languages(more ...map[string]any) map[string]any {
	on := []any{map[string]any{"code": "en"},
		map[string]any{"code": "hi", "uses": map[string]any{"marketing": map[string]any{"name": "ऑफ़र", "description": "ईमेल से ऑफ़र"},
			"support": map[string]any{"name": "सहायता", "description": "आपके सवालों के जवाब"}}}}
	for _, l := range more {
		on = append(on, l)
	}
	return map[string]any{"own": "en", "on": on}
}

func (a *app) publish() {
	a.t.Helper()
	a.admin.ok("POST", "/notice", map[string]any{"sections": []any{map[string]any{"heading": "Who we are", "body": "A shop."}}})
}

func texts(v any) []string {
	out := []string{}
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func (a *app) active(email, purpose string) int {
	a.t.Helper()
	n := 0
	status, b := a.admin.raw("POST", "/api/v1/consents/lookup", map[string]any{"email": email})
	if status != 200 {
		a.t.Fatal(string(b))
	}
	var all []map[string]any
	must(a.t, json.Unmarshal(b, &all))
	for _, c := range all {
		if c["purpose"] == purpose && c["withdrawn_at"] == nil {
			n++
		}
	}
	return n
}

func (a *app) subscribed(email string) bool {
	return slices.ContainsFunc(a.tools.Mail(), func(c demo.Contact) bool { return c.Email == email && c.Subscribed })
}

func TestOpenPageCountsOnlyAfterTheInboxConfirms(t *testing.T) {
	a, in := asking(t)
	visitor := a.client()
	q := visitor.ok("GET", "/public/consent", nil)
	if q["language"] != "en" || !slices.Equal(texts(q["languages"]), []string{"en", "hi"}) || q["mark"] != true || q["by_email"] != true {
		t.Fatalf("questions: %v", q)
	}
	if hi := visitor.ok("GET", "/public/consent?lang=hi", nil); hi["language"] != "hi" || hi["wording"] == q["wording"] {
		t.Fatalf("Hindi: %v", hi)
	}
	yes := map[string]any{"email": "Nadia@example.com", "wording": q["wording"], "yes": []string{"marketing"}, "adult": true}
	with := func(key string, value any) map[string]any {
		out := map[string]any{}
		for k, v := range yes {
			out[k] = v
		}
		out[key] = value
		return out
	}
	visitor.refused(400, "18", "POST", "/public/consent", with("adult", false))
	visitor.refused(400, "at least one", "POST", "/public/consent", with("yes", []string{}))
	visitor.refused(400, "which words", "POST", "/public/consent", with("wording", "00"))
	visitor.refused(429, "too many", "POST", "/public/consent", yes)
	yes["email"] = "nadia.k@example.com"
	visitor.ok("POST", "/public/consent", yes)
	if a.count(`select count(*) from consents`) != 0 {
		t.Fatal("an answer counted before it was confirmed")
	}
	if a.count(`select count(*) from jobs where payload::text ilike '%nadia%'`) != 0 {
		t.Fatal("the job holds the address in the clear")
	}
	token := in.token(t, "nadia.k@example.com", 1)
	eventually(t, "the job to be wiped", func() bool { return a.count(`select count(*) from jobs where kind = 'mail' and payload = '{}'`) == 1 })
	if m := in.to("nadia.k@example.com")[0]; !strings.Contains(m.from, "Harbour Tea") || !strings.Contains(m.body, "Marketing") {
		t.Errorf("email: %+v", m)
	}

	// Opening is what a mail scanner does. It must not count.
	p := visitor.ok("POST", "/public/consent/open", map[string]any{"token": token})
	if p["kind"] != "confirm" || p["person"] != "n***@example.com" || a.count(`select count(*) from consents`) != 0 {
		t.Fatalf("private page: %v", p)
	}
	for range 2 {
		visitor.ok("POST", "/public/consent/answer", map[string]any{"token": token})
	}
	if a.active("nadia.k@example.com", "marketing") != 1 || a.count(`select count(*) from refusals`) != 1 {
		t.Fatal("confirming did not save one yes and one no")
	}
	// The yes reaches the systems, and a person who was unknown is added.
	eventually(t, "the email tool to know", func() bool { return a.subscribed("nadia.k@example.com") })

	id := a.admin.list("/consents")[0]["id"].(string)
	proof := a.admin.ok("GET", "/consents/"+id+"/proof", nil)
	shown := proof["shown"].(map[string]any)
	if proof["hash"] != q["wording"] || proof["channel"] != "page" || proof["proven"] != true || shown["notice"] != 1.0 || shown["title"] != "Your choice" {
		t.Fatalf("proof: %v", proof)
	}

	// Taking it back makes an old confirmation worthless.
	a.open("withdrawal", "nadia.k@example.com", nil)
	visitor.refused(410, "link_ended", "POST", "/public/consent/answer", map[string]any{"token": token})
	visitor.refused(410, "link_ended", "POST", "/public/consent/open", map[string]any{"token": token[:len(token)-4] + "AAAA"})

	a.admin.ok("PUT", "/consent-page", page(false))
	visitor.refused(404, "closed", "GET", "/public/consent", nil)
}

// A stranger can post anything to the open page, and what goes out lands in someone else's inbox.
func TestOpenPageTakesOnlyWhatItAsks(t *testing.T) {
	a, in := asking(t)
	visitor := a.client()
	wording := visitor.ok("GET", "/public/consent", nil)["wording"]
	post := func(email string, yes ...string) map[string]any {
		return map[string]any{"email": email, "wording": wording, "yes": yes, "adult": true}
	}
	visitor.refused(400, "which words", "POST", "/public/consent", post("one@example.com", "marketing", "marketing"))
	visitor.refused(400, "not valid", "POST", "/public/consent", post("Two <two@example.com>", "marketing"))
	visitor.refused(413, "too long", "POST", "/public/consent", post(strings.Repeat("x", 1<<20), "marketing"))
	less := page(true)
	less["purposes"] = []string{"support"}
	a.admin.ok("PUT", "/consent-page", less)
	visitor.refused(400, "which words", "POST", "/public/consent", post("three@example.com", "marketing"))
	visitor.ok("POST", "/public/consent", post("four@example.com", "support"))
	in.token(t, "four@example.com", 1)
	if n := len(in.to("one@example.com")) + len(in.to("two@example.com")) + len(in.to("three@example.com")); n != 0 {
		t.Fatalf("%d emails for answers that were refused", n)
	}
}

func TestAskingByEmail(t *testing.T) {
	// Asha has to answer before the reminder is due, also on a busy machine.
	a, in := asking(t, func(c *config.Config) { c.AskReminderAfter = 2 * time.Second })
	approver := a.signedIn("approver")
	a.admin.ok("POST", "/consents", map[string]any{"subject": map[string]any{"email": "kabir@example.com"}, "purposes": []string{"marketing", "support"}, "notice_version": "v1"})
	a.admin.ok("POST", "/consents", map[string]any{"subject": map[string]any{"email": "zoya@example.com"}, "purposes": []string{"marketing"}, "notice_version": "v1"})
	a.open("withdrawal", "zoya@example.com", nil)
	ask := map[string]any{"kind": "consent", "emails": []string{"asha@example.com", "ASHA@example.com ", "kabir@example.com", "zoya@example.com", "rohan@example.com", "bounce@example.com"},
		"purposes": []string{"marketing"}, "language": "hi", "reason": "They bought from us this year"}
	bad := map[string]any{"kind": "consent", "emails": []string{"asha@example.com"}, "purposes": []string{"marketing"}}
	approver.refused(400, "why you may write", "POST", "/asks", bad)
	bad["reason"], bad["language"] = "Customers", "ta"
	approver.refused(400, "not finished", "POST", "/asks", bad)
	bad["language"], bad["purposes"] = "en", []string{"orders"}
	approver.refused(400, "what Orders means", "POST", "/asks", bad)
	got := approver.ok("POST", "/asks", ask)
	if got["asked"] != 3.0 || got["agreed"] != 1.0 || got["refused"] != 1.0 {
		t.Fatalf("asked: %v", got)
	}
	if again := approver.ok("POST", "/asks", ask); again["asked"] != 0.0 || again["recent"].(float64) < 2 {
		t.Fatalf("asked twice: %v", again)
	}
	token := in.token(t, "asha@example.com", 1)
	if m := in.to("asha@example.com")[0]; !strings.Contains(m.unsubscribe, token) || !strings.Contains(m.body, "ऑफ़र") || !strings.Contains(m.body, "http://vowtro.test/notice") {
		t.Errorf("email: %+v", m)
	}
	visitor := a.client()
	p := visitor.ok("POST", "/public/consent/open", map[string]any{"token": token})
	if p["kind"] != "ask" || p["language"] != "hi" || len(p["uses"].([]any)) != 1 {
		t.Fatalf("private page: %v", p)
	}
	answer := map[string]any{"token": token, "wording": p["wording"], "yes": []string{"marketing"}}
	visitor.refused(400, "18", "POST", "/public/consent/answer", answer)
	answer["adult"] = true
	visitor.ok("POST", "/public/consent/answer", answer)

	// Asha answered, so no reminder comes. Rohan gets one, and silence is not a yes.
	eventually(t, "Rohan not to have answered", func() bool {
		return a.count(`select count(*) from asks where status = 'no_answer' and subject_enc is null`) == 1
	})
	time.Sleep(400 * time.Millisecond)
	if len(in.to("asha@example.com")) != 1 || len(in.to("rohan@example.com")) != 2 {
		t.Fatalf("%d and %d emails", len(in.to("asha@example.com")), len(in.to("rohan@example.com")))
	}
	if a.active("rohan@example.com", "marketing") != 0 {
		t.Fatal("silence counted as a yes")
	}
	eventually(t, "the address that bounced", func() bool {
		return a.count(`select count(*) from asks where status = 'failed' and subject_enc is null`) == 1
	})
	if n := a.count(`select count(*) from evidence where type = 'consent.ask_failed' and data::text ilike '%bounce@%'`) + a.count(`select count(*) from jobs where last_error ilike '%bounce@%'`); n != 0 {
		t.Error("the mail server's answer was stored with the address in it")
	}
	if a.count(`select count(*) from evidence where type = 'consent.asked' and data::jsonb->>'reason' = 'They bought from us this year'`) != 2 {
		t.Error("the reason is not in the evidence")
	}

	// A late yes still works, and the same link then shows the person's choices.
	late := in.token(t, "rohan@example.com", 1)
	p = visitor.ok("POST", "/public/consent/open", map[string]any{"token": late, "language": "en"})
	visitor.ok("POST", "/public/consent/answer", map[string]any{"token": late, "wording": p["wording"], "yes": []string{"marketing"}, "adult": true})
	p = visitor.ok("POST", "/public/consent/open", map[string]any{"token": late})
	if p["kind"] != "choices" || !slices.Equal(texts(p["agreed"]), []string{"marketing"}) || len(p["uses"].([]any)) != 2 {
		t.Fatalf("choices: %v", p)
	}

	// A no to something agreed to is a withdrawal, which needs nobody to check anything.
	visitor.ok("POST", "/public/consent/answer", map[string]any{"token": late, "wording": p["wording"], "no": []string{"marketing"}})
	if a.active("rohan@example.com", "marketing") != 0 {
		t.Fatal("still active")
	}
	if a.count(`select count(*) from requests where kind = 'withdrawal' and source = 'email' and verified_at is not null`) != 1 {
		t.Fatal("no withdrawal")
	}
	eventually(t, "the email tool to stop", func() bool { return !a.subscribed("rohan@example.com") })
	if got := approver.ok("POST", "/asks", map[string]any{"kind": "consent", "emails": []string{"rohan@example.com"}, "purposes": []string{"marketing"}, "reason": "Again"}); got["refused"] != 1.0 {
		t.Fatalf("asked after a no: %v", got)
	}
}

func TestMyChoicesLinkSaysNothingAboutWhoIsKnown(t *testing.T) {
	a, in := asking(t)
	a.admin.ok("POST", "/consents", map[string]any{"subject": map[string]any{"email": "neha@example.com"}, "purposes": []string{"orders"}, "notice_version": "v1"})
	a.admin.ok("PUT", "/consent-page", page(false))
	visitor := a.client()
	_, known := visitor.raw("POST", "/api/v1/public/consent/link", map[string]any{"email": "neha@example.com"})
	_, unknown := visitor.raw("POST", "/api/v1/public/consent/link", map[string]any{"email": "nobody@example.com"})
	if string(known) != string(unknown) {
		t.Fatalf("%s and %s", known, unknown)
	}
	if w := visitor.ok("GET", "/public/consent/words?lang=hi", nil); w["language"] != "hi" || len(w["uses"].([]any)) != 0 {
		t.Fatalf("words: %v", w)
	}
	token := in.token(t, "neha@example.com", 1)
	// The page is closed, but what was agreed to can still be taken back, with or without a translation.
	p := visitor.ok("POST", "/public/consent/open", map[string]any{"token": token, "language": "hi"})
	if p["language"] != "en" || !slices.Equal(texts(p["agreed"]), []string{"orders"}) || len(p["uses"].([]any)) != 1 {
		t.Fatalf("choices: %v", p)
	}
	visitor.refused(400, "does not ask", "POST", "/public/consent/answer", map[string]any{"token": token, "wording": p["wording"], "yes": []string{"marketing"}, "adult": true})
	visitor.ok("POST", "/public/consent/answer", map[string]any{"token": token, "wording": p["wording"], "no": []string{"orders"}})
	if a.active("neha@example.com", "orders") != 0 || len(in.to("nobody@example.com")) != 0 {
		t.Fatal("wrong answer")
	}
}

func TestWebsiteFormSendsWhatWasRead(t *testing.T) {
	a, _ := asking(t)
	key := a.keyed("consent:write")
	req, _ := http.NewRequest("GET", a.url+"/api/v1/public/consent", nil)
	req.Header.Set("Origin", "https://shop.example")
	res, err := http.DefaultClient.Do(req)
	must(t, err)
	defer res.Body.Close()
	if res.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Error("another website cannot read the questions")
	}
	var q map[string]any
	must(t, json.NewDecoder(res.Body).Decode(&q))
	body := map[string]any{"subject": map[string]any{"email": "new@example.com"}, "purposes": []string{"marketing"}, "declined": []string{"support"}, "wording": q["wording"]}
	key.ok("POST", "/consents", body)
	key.refused(400, "which words", "POST", "/consents", map[string]any{"subject": map[string]any{"email": "new@example.com"}, "purposes": []string{"orders"}, "wording": q["wording"]})
	if a.active("new@example.com", "marketing") != 1 || a.count(`select count(*) from consents where channel = 'api' and wording is not null and language = 'en'`) != 1 {
		t.Fatal("not saved with its proof")
	}
	if a.count(`select count(*) from refusals`) != 1 || a.count(`select count(*) from jobs where kind = 'start'`) != 0 {
		t.Fatal("wrong follow-up")
	}
	// Nobody who fills in a form with someone else's address can take back that person's consent.
	body["purposes"], body["declined"] = []string{}, []string{"marketing"}
	key.ok("POST", "/consents", body)
	if a.active("new@example.com", "marketing") != 1 {
		t.Fatal("an unticked box took consent back")
	}
}

func TestYesReachesConnectedSystems(t *testing.T) {
	a, _ := asking(t)
	a.open("withdrawal", "asha@example.com", map[string]any{"purposes": []string{"marketing"}})
	shop := func() (ok bool) {
		must(t, a.shop.QueryRow(context.Background(), `select marketing_ok from customers where email = 'asha@example.com'`).Scan(&ok))
		return ok
	}
	desk := func() bool {
		return slices.ContainsFunc(a.tools.Support(), func(c demo.Contact) bool { return c.Email == "asha@example.com" && c.Subscribed })
	}
	eventually(t, "use to stop", func() bool { return !shop() && !desk() && !a.subscribed("asha@example.com") })
	a.admin.ok("POST", "/consents", map[string]any{"subject": map[string]any{"email": "asha@example.com"}, "purposes": []string{"marketing"}, "notice_version": "v2"})
	eventually(t, "use to start", func() bool { return shop() && desk() && a.subscribed("asha@example.com") })
	eventually(t, "evidence", func() bool { return a.count(`select count(*) from evidence where type = 'use.started'`) == 3 })
	if a.count(`select count(*) from jobs where kind = 'start' and payload <> '{}' and status = 'done'`) != 0 {
		t.Error("the job kept the person's details")
	}

	// The desk has one switch for support and marketing, so a no to one keeps it off.
	a.open("withdrawal", "asha@example.com", map[string]any{"purposes": []string{"marketing"}})
	eventually(t, "use to stop", func() bool { return !desk() })
	a.admin.ok("POST", "/consents", map[string]any{"subject": map[string]any{"email": "asha@example.com"}, "purposes": []string{"support"}, "notice_version": "v2"})
	eventually(t, "the desk to be left off", func() bool { return a.count(`select count(*) from evidence where type = 'use.left_off'`) == 1 })
	if desk() {
		t.Fatal("a yes to support switched marketing on")
	}

	// A system that is down is tried again, then reported.
	a.tools.BreakSupport(true)
	a.admin.ok("POST", "/consents", map[string]any{"subject": map[string]any{"email": "neha@example.com"}, "purposes": []string{"support"}, "notice_version": "v2"})
	eventually(t, "a failure in the evidence", func() bool { return a.count(`select count(*) from evidence where type = 'use.start_failed'`) == 1 })
}

func TestImport(t *testing.T) {
	a, in := asking(t)
	a.open("withdrawal", "zoya@example.com", map[string]any{"purposes": []string{"marketing"}})
	csv := "\ufeffEmail;Purpose;Agreed at;Notice;How\n" +
		"asha@example.com;Marketing;2025-03-01;Notice 2025;Ticked the box at checkout\n" +
		"neha@example.com;marketing;;;\n" +
		"zoya@example.com;marketing;2024-01-01;;\n" +
		"not an address;marketing;;;\n" +
		"kabir@example.com;unknown;;;\n" +
		"kabir@example.com;marketing;2999-01-01;;\n"
	look := a.admin.ok("POST", "/consents/import", map[string]any{"csv": csv, "send_notice": true})
	if look["rows"] != 6.0 || look["added"] != 2.0 || look["refused"] != 1.0 || look["no_proof"] != 1.0 || look["bad"] != 3.0 || look["notices"] != 1.0 {
		t.Fatalf("a first look: %v", look)
	}
	if p := texts(look["problems"]); !strings.HasPrefix(p[0], "Line 5:") || !strings.Contains(p[2], "2025-12-31") {
		t.Errorf("problems: %v", p)
	}
	if a.count(`select count(*) from consents`)+a.count(`select count(*) from asks`) != 0 {
		t.Fatal("looking saved something")
	}
	a.admin.ok("POST", "/consents/import", map[string]any{"csv": csv, "save": true, "send_notice": true})
	if again := a.admin.ok("POST", "/consents/import", map[string]any{"csv": csv}); again["already"] != 2.0 || again["added"] != 0.0 {
		t.Fatalf("a second time: %v", again)
	}
	if a.count(`select count(*) from consents where granted_at::date = '2025-03-01' and confirmed <> ''`) != 1 {
		t.Fatal("the day it was given is lost")
	}
	if l := a.admin.list("/consents?unproven=true"); len(l) != 1 || l[0]["person"] != "n***@example.com" {
		t.Fatalf("without proof: %v", l)
	}
	token := in.token(t, "neha@example.com", 1)
	if !strings.Contains(in.to("neha@example.com")[0].body, "http://vowtro.test/notice") || len(in.to("asha@example.com")) != 0 {
		t.Fatal("the notice went to the wrong people")
	}
	eventually(t, "the notice to be noted", func() bool { return a.count(`select count(*) from consents where notice_sent_at is not null`) == 1 })
	if got := a.admin.ok("POST", "/asks", map[string]any{"kind": "notice", "emails": []string{"neha@example.com", "asha@example.com"}, "reason": "The law"}); got["nothing"] != 2.0 {
		t.Fatalf("sent the notice again: %v", got)
	}
	// A new yes with proof joins the old one.
	p := a.client().ok("POST", "/public/consent/open", map[string]any{"token": token})
	a.client().ok("POST", "/public/consent/answer", map[string]any{"token": token, "wording": p["wording"], "yes": []string{"marketing"}})
	if a.active("neha@example.com", "marketing") != 2 {
		t.Fatal("no proof was added")
	}
	a.admin.refused(400, "column", "POST", "/consents/import", map[string]any{"csv": "mail,purpose\na,b"})
}

func TestConsentPageSettings(t *testing.T) {
	a, _ := asking(t)
	set := func(change func(map[string]any)) map[string]any { p := page(true); change(p); return p }
	for _, c := range []struct {
		why string
		p   map[string]any
	}{
		{"no purpose called", set(func(p map[string]any) { p["purposes"] = []string{"nothing"} })},
		{"at least one use", set(func(p map[string]any) { p["purposes"] = []string{} })},
		{"what Orders means", set(func(p map[string]any) { p["purposes"] = []string{"orders"} })},
	} {
		a.admin.refused(400, c.why, "PUT", "/consent-page", c.p)
	}
	a.admin.ok("PUT", "/purposes", map[string]any{"key": "marketing", "name": "Marketing", "description": "Offers", "legal_basis": "legitimate_interests"})
	a.admin.refused(400, "does not rest on consent", "PUT", "/consent-page", page(true))
	a.admin.ok("PUT", "/purposes", map[string]any{"key": "marketing", "name": "Marketing", "description": "Offers", "legal_basis": "consent"})

	// People would land on a language that is not finished.
	a.admin.ok("PUT", "/languages", map[string]any{"own": "en", "on": []any{map[string]any{"code": "ja"}, map[string]any{"code": "en"}}})
	a.admin.refused(400, "first language", "PUT", "/consent-page", page(true))
}

func TestWhatsApp(t *testing.T) {
	a, _ := asking(t)
	const asha = "919800000001"
	connect := map[string]any{"phone_id": demo.WhatsAppPhoneID, "token": "wrong", "app_secret": demo.WhatsAppAppSecret}
	if err := a.tools.Say(asha, "", "Hello"); err == nil {
		t.Fatal("a message was taken before WhatsApp was connected")
	}
	a.admin.refused(400, "Invalid OAuth", "PUT", "/whatsapp", connect)
	connect["token"] = demo.WhatsAppToken
	s := a.admin.ok("PUT", "/whatsapp", connect)
	if s["number"] != "+91 98000 00000" || !strings.HasPrefix(s["link"].(string), "https://wa.me/919800000000?text=") {
		t.Fatalf("connected: %v", s)
	}
	if _, b := a.admin.raw("GET", "/api/v1/whatsapp", nil); strings.Contains(string(b), demo.WhatsAppToken) || strings.Contains(string(b), demo.WhatsAppAppSecret) {
		t.Fatal("the secrets are shown")
	}
	check := func(token string) (int, string) {
		status, b := a.client().raw("GET", "/api/v1/public/whatsapp?hub.mode=subscribe&hub.challenge=42&hub.verify_token="+url.QueryEscape(token), nil)
		return status, string(b)
	}
	if status, body := check(s["verify_token"].(string)); status != 200 || body != "42" {
		t.Fatalf("callback check: %d %s", status, body)
	}
	if status, _ := check(""); status != 403 {
		t.Fatal("a stranger passed the callback check")
	}
	if status, _ := a.client().raw("POST", "/api/v1/public/whatsapp", map[string]any{"entry": []any{}}); status != 403 {
		t.Fatal("an unsigned call was taken")
	}

	last := func() demo.Line { c := a.tools.Chat(asha); return c[len(c)-1] }
	press := func(title, then string) {
		t.Helper()
		for _, b := range last().Buttons {
			if b.Title == title {
				must(t, a.tools.Say(asha, b.ID, b.Title))
				eventually(t, "WhatsApp to say "+then, func() bool { return !last().Mine && strings.Contains(last().Text, then) })
				return
			}
		}
		t.Fatalf("no button %q in %+v", title, last())
	}
	must(t, a.tools.Say(asha, "", "Hello, I would like to set my privacy choices."))
	eventually(t, "the languages", func() bool { return !last().Mine && len(last().Buttons) == 2 })
	// WhatsApp shows ten choices, so the last one leads to the rest.
	var more []map[string]any
	for _, code := range []string{"bn", "mr", "te", "gu", "kn", "ml", "pa", "or", "as", "ur"} {
		more = append(more, map[string]any{"code": code, "uses": languages()["on"].([]any)[1].(map[string]any)["uses"]})
	}
	a.admin.ok("PUT", "/languages", languages(more...))
	press("हिन्दी", "http://vowtro.test/notice")
	must(t, a.tools.Say(asha, "", "Hello again"))
	eventually(t, "ten choices", func() bool { return len(last().Buttons) == 10 })
	press("… +3", "")
	eventually(t, "the rest", func() bool { return len(last().Buttons) == 3 && last().Buttons[2].Title == "اردو" })
	a.admin.ok("PUT", "/languages", languages())
	must(t, a.tools.Say(asha, "", "Hello again"))
	eventually(t, "two languages", func() bool { return !last().Mine && len(last().Buttons) == 2 })
	press("हिन्दी", "http://vowtro.test/notice")
	press("हाँ", "ईमेल से ऑफ़र")
	press("हाँ", "आपके सवालों के जवाब")
	press("नहीं", "/choices#")
	if n := a.count(`select count(*) from consents where channel = 'whatsapp' and language = 'hi' and wording is not null and subject_label = '***001'`); n != 1 {
		t.Fatalf("%d consents", n)
	}
	// Each message came twice, and was answered once.
	if n := len(a.tools.Chat(asha)); n != 19 {
		t.Fatalf("%d lines in the chat: %+v", n, a.tools.Chat(asha))
	}
	eventually(t, "the messages to be wiped", func() bool { return a.count(`select count(*) from whatsapp_messages where sealed is not null`) == 0 })
	eventually(t, "the email tool to know", func() bool {
		return a.count(`select count(*) from evidence where type = 'use.started' and summary like 'Email tool%'`) == 1
	})

	token := linkIn.FindStringSubmatch(last().Text)[1]
	if p := a.client().ok("POST", "/public/consent/open", map[string]any{"token": token}); p["person"] != "***001" || !slices.Equal(texts(p["agreed"]), []string{"marketing"}) {
		t.Fatalf("choices: %v", p)
	}
	must(t, a.tools.Say(asha, "", " stop. "))
	eventually(t, "WhatsApp to stop", func() bool { return strings.Contains(last().Text, "taken back") })
	if a.count(`select count(*) from consents where withdrawn_at is null`) != 0 || a.count(`select count(*) from requests where source = 'whatsapp'`) != 1 {
		t.Fatal("STOP did not take everything back")
	}
	if a.count(`select count(*) from jobs where payload::text like '%9800000001%' or last_error like '%9800000001%'`)+a.count(`select count(*) from evidence where data::text like '%9800000001%'`) != 0 {
		t.Error("the number is stored in the clear")
	}
	a.admin.ok("DELETE", "/whatsapp", nil)
	if err := a.tools.Say(asha, "", "Hello"); err == nil {
		t.Fatal("a message was taken after WhatsApp was disconnected")
	}
}
