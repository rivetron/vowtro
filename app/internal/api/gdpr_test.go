package api

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rivetron/vowtro/internal/config"
)

func (a *app) turnOn(modules ...string) {
	a.t.Helper()
	for _, m := range modules {
		a.admin.ok("PUT", "/modules/"+m, map[string]any{"enabled": true})
	}
}

func (a *app) sql(query string, args ...any) {
	a.t.Helper()
	_, err := a.db.Exec(context.Background(), query, args...)
	must(a.t, err)
}

type step = map[string]any

func steps(incident map[string]any) map[string]step {
	out := map[string]step{}
	for _, s := range incident["steps"].([]any) {
		out[s.(step)["key"].(string)] = s.(step)
	}
	return out
}

func TestIncidentStepsFollowTheLaws(t *testing.T) {
	a := start(t, nil)
	report := func(at time.Time) string {
		return a.admin.ok("PUT", "/incidents", map[string]any{"title": "Laptop lost", "discovered_at": at.Format(time.RFC3339)})["id"].(string)
	}
	list := func(id string) map[string]any {
		all := a.admin.list("/incidents")
		return all[slices.IndexFunc(all, func(i map[string]any) bool { return i["id"] == id })]
	}
	id := report(time.Now())
	if s := steps(list(id)); s["board_informed"] == nil || s["authority_informed"] != nil {
		t.Fatalf("India only: %v", s)
	}
	a.admin.refused(404, "switched off", "POST", "/incidents/"+id+"/risk", map[string]any{"risk": "high", "reason": "x"})

	a.turnOn("gdpr")
	if s := steps(list(id)); s["board_informed"] == nil || s["authority_informed"]["needed"] != true || s["authority_informed"]["due"] == nil {
		t.Fatalf("both laws: %v", s)
	}
	a.admin.ok("PUT", "/modules/dpdp", map[string]any{"enabled": false})
	if s := steps(list(id)); s["board_informed"] != nil || s["people_informed"]["needed"] != false {
		t.Fatalf("GDPR only: %v", s)
	}
	a.admin.refused(409, "Decide how risky", "POST", "/incidents/"+id+"/resolved", map[string]any{})
	a.admin.refused(400, "reason is required", "POST", "/incidents/"+id+"/risk", map[string]any{"risk": "unlikely"})
	s := steps(a.admin.ok("POST", "/incidents/"+id+"/risk", map[string]any{"risk": "high", "reason": "Names and health notes"}))
	if s["people_informed"]["needed"] != true {
		t.Fatalf("high risk: %v", s)
	}
	a.admin.refused(409, "authority", "POST", "/incidents/"+id+"/resolved", map[string]any{})
	s = steps(a.admin.ok("POST", "/incidents/"+id+"/risk", map[string]any{"risk": "unlikely", "reason": "The disk was encrypted"}))
	if s["authority_informed"]["needed"] != false || s["people_informed"]["needed"] != false {
		t.Fatalf("unlikely risk: %v", s)
	}
	a.admin.ok("POST", "/incidents/"+id+"/resolved", map[string]any{})
	a.admin.refused(409, "already resolved", "POST", "/incidents/"+id+"/risk", map[string]any{"risk": "high", "reason": "x"})

	old := report(time.Now().Add(-73 * time.Hour))
	a.admin.ok("POST", "/incidents/"+old+"/risk", map[string]any{"risk": "risk", "reason": "Email addresses"})
	a.admin.refused(400, "why it is late", "POST", "/incidents/"+old+"/authority_informed", map[string]any{})
	if i := a.admin.ok("POST", "/incidents/"+old+"/authority_informed", map[string]any{"note": "We found out over a holiday"}); i["late_reason"] != "We found out over a holiday" {
		t.Fatalf("%v", i)
	}
}

func TestIncidentAlertsOnceBeforeTheReportIsDue(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.SMTPAddr = "127.0.0.1:1" })
	a.turnOn("gdpr")
	a.admin.ok("PUT", "/incidents", map[string]any{"title": "Laptop lost", "discovered_at": time.Now().Add(-50 * time.Hour).Format(time.RFC3339)})
	mails := func() int {
		return a.count(`select count(*) from jobs where kind = 'email' and payload ->> 'subject' like '%due within a day'`)
	}
	for range 2 {
		before := a.count(`select count(*) from jobs where kind = 'due_alerts' and status = 'done'`)
		a.sql(`update schedules set next_run_at = now() where kind = 'due_alerts'`)
		eventually(t, "the hourly check", func() bool {
			return a.count(`select count(*) from jobs where kind = 'due_alerts' and status = 'done'`) > before
		})
	}
	if n := mails(); n != 1 {
		t.Fatalf("%d alerts", n)
	}
}

func TestObjectionStopsUseAndKeepsWatching(t *testing.T) {
	a := start(t, nil).connect()
	asha := map[string]any{"email": "asha@example.com"}
	body := map[string]any{"kind": "objection", "subject": asha, "purposes": []string{"marketing"}, "verified_note": "Signed in"}
	a.admin.refused(400, "GDPR module", "POST", "/requests", body)
	a.turnOn("gdpr")
	a.admin.ok("POST", "/consents", map[string]any{"subject": asha, "purposes": []string{"marketing"}, "notice_version": "1"})
	id := a.admin.ok("POST", "/requests", body)["id"].(string)
	d := a.waitStatus(id, "in_review")
	if len(d.Proposal) > 0 || find(d, "Email tool", "stop", 1).Status != "done" {
		t.Fatalf("%+v", d.Tasks)
	}
	if n := a.count(`select count(*) from consents where withdrawn_at is null`); n != 0 {
		t.Fatal("the objection left a consent active")
	}
	a.admin.ok("POST", "/requests/"+id+"/finish", map[string]any{"outcome": "Marketing stopped", "answered": true})
	d = a.waitStatus(id, "completed")
	if !strings.HasPrefix(d.Outcome, "Marketing stopped") || find(d, "Email tool", "recheck_use", 1).Status != "done" {
		t.Fatalf("%q %+v", d.Outcome, d.Tasks)
	}
	if n := a.count(`select count(*) from tasks where action = 'delete'`); n != 0 {
		t.Fatal("an objection deleted something")
	}
}

func TestRestrictionStopsUseButKeepsConsent(t *testing.T) {
	a := start(t, nil).connect()
	a.turnOn("gdpr")
	asha := map[string]any{"email": "asha@example.com"}
	a.admin.ok("POST", "/consents", map[string]any{"subject": asha, "purposes": []string{"marketing"}, "notice_version": "1"})
	id := a.open("restriction", "asha@example.com", map[string]any{"purposes": []string{"marketing"}})
	d := a.waitStatus(id, "in_review")
	if find(d, "Email tool", "stop", 1).Status != "done" {
		t.Fatalf("an older consent kept the use going: %+v", d.Tasks)
	}
	if n := a.count(`select count(*) from consents where withdrawn_at is null`); n != 1 {
		t.Fatal("a restriction withdrew consent")
	}
	a.admin.ok("POST", "/requests/"+id+"/finish", map[string]any{"outcome": "Turned down: we sent our reasons", "answered": false})
	a.waitStatus(id, "closed")
}

func TestDeadlinesUnderGDPR(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.DueDays = 90 }).connect()
	if due := a.request(a.open("access", "asha@example.com", nil)).DueAt; time.Until(due) < 89*24*time.Hour {
		t.Fatalf("without GDPR it is due %s", due)
	}
	a.turnOn("gdpr")
	id := a.open("portability", "asha@example.com", nil)
	d := a.waitStatus(id, "in_review")
	if left := time.Until(d.DueAt); left > 31*24*time.Hour {
		t.Fatalf("one month is over after %s", left)
	}
	extend := func(id string) (string, string, map[string]any) {
		return "POST", "/requests/" + id + "/extend", map[string]any{"months": 2, "reason": "Many systems to search"}
	}
	method, path, body := extend(id)
	a.admin.refused(400, "one or two", method, path, map[string]any{"months": 3, "reason": "x"})
	a.admin.ok(method, path, body)
	if got := a.request(id); time.Until(got.DueAt) < 88*24*time.Hour || got.ExtensionReason != "Many systems to search" {
		t.Fatalf("%+v", got.Request)
	}
	a.admin.refused(409, "already moved", method, path, body)
	method, path, body = extend(a.open("grievance", "asha@example.com", nil))
	a.admin.refused(409, "only requests about", method, path, body)
	late := a.open("correction", "asha@example.com", nil)
	a.sql(`update requests set due_at = now() - interval '1 hour' where id = $1`, late)
	method, path, body = extend(late)
	a.admin.refused(409, "has passed", method, path, body)
}

func TestRecordsComeFromTheMap(t *testing.T) {
	a := start(t, nil).connect()
	a.turnOn("gdpr")
	texts := func() string {
		var all []string
		for _, g := range a.admin.ok("GET", "/records", nil)["gaps"].([]any) {
			all = append(all, g.(map[string]any)["text"].(string))
		}
		return strings.Join(all, "\n")
	}
	a.admin.refused(400, "two-letter", "PUT", "/vendors", map[string]any{"name": "Mailer", "country": "XX"})
	a.admin.refused(400, "no purpose", "PUT", "/vendors", map[string]any{"name": "Mailer", "purposes": []string{"nope"}})
	mailer := a.admin.ok("PUT", "/vendors", map[string]any{"name": "Mailer", "contract": "signed", "country": "US", "purposes": []string{"marketing"}})
	if g := texts(); !strings.Contains(g, "Mailer is outside the EEA without a safeguard") || !strings.Contains(g, "Marketing has no legal basis") {
		t.Fatal(g)
	}
	mailer["safeguard"] = "contract_clauses"
	a.admin.ok("PUT", "/vendors", mailer)
	a.admin.refused(400, "not allowed", "PUT", "/purposes", map[string]any{"key": "marketing", "name": "Marketing", "legal_basis": "because"})
	a.admin.ok("PUT", "/purposes", map[string]any{"key": "marketing", "name": "Marketing", "legal_basis": "legitimate_interests", "basis_note": "=telling customers about offers",
		"people": "Customers", "assessment": "not_needed"})
	a.admin.ok("PUT", "/records/controller", map[string]any{"name": "Shopwell GmbH", "address": "Berlin", "contact": "privacy@shop.example", "security": "Encrypted"})
	if g := texts(); strings.Contains(g, "Mailer") || strings.Contains(g, "Marketing") || strings.Contains(g, "Say who") {
		t.Fatal(g)
	}
	_, file := a.admin.raw("GET", "/api/v1/records/export", nil)
	for _, want := range []string{"Shopwell GmbH", "Legitimate interests", "'=telling customers", "Mailer (United States): standard contractual clauses"} {
		if !strings.Contains(string(file), want) {
			t.Fatalf("the export misses %q:\n%s", want, file)
		}
	}
	_, draft := a.admin.raw("GET", "/api/v1/notice", nil)
	for _, want := range []string{"Shopwell GmbH", "We have a legitimate interest in this", "They handle it in the United States", "object at any time", "data protection authority where you live", "Board of India"} {
		if !strings.Contains(string(draft), want) {
			t.Fatalf("the notice misses %q:\n%s", want, draft)
		}
	}
	if _, form := a.client().raw("GET", "/api/v1/public/form", nil); strings.Contains(string(form), "telling customers") {
		t.Fatal("the public form shows the team's legal notes")
	}
}

func TestNomination(t *testing.T) {
	a := start(t, nil)
	in := map[string]any{"kind": "nomination", "subject": map[string]any{"email": "asha@example.com"}, "message": "Ravi, ravi@example.com", "verified_note": "Known customer"}
	r := a.admin.ok("POST", "/requests", in)
	if r["status"] != "in_review" {
		t.Fatal("a person has to answer this", r["status"])
	}
	a.admin.ok("POST", "/requests/"+r["id"].(string)+"/finish", map[string]any{"outcome": "Saved in the customer record", "answered": true})
	if done := a.admin.ok("GET", "/requests/"+r["id"].(string), nil); done["status"] != "completed" || strings.Contains(string(mustJSON(t, done)), "ravi@") {
		t.Fatal("the name of a third person must not stay behind", done)
	}
	a.admin.ok("PUT", "/modules/dpdp", map[string]any{"enabled": false})
	a.admin.refused(400, "DPDP module", "POST", "/requests", in)
}
