package api

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/rivetron/vowtro/internal/core"
)

func (a *app) copyDone(id string) core.RequestDetail {
	a.t.Helper()
	d := a.waitStatus(id, "in_review")
	a.admin.ok("POST", "/tasks/"+find(d, "Accounts", "copy", 1).ID+"/confirm", map[string]any{"note": "Looked in the ledger", "holds": "Invoice 7, 2 June"})
	return a.request(id)
}

func TestACopyOfSomeonesData(t *testing.T) {
	a := start(t, nil).connect()
	_, err := a.shop.Exec(t.Context(), `alter table customers add password_hash text; update customers set password_hash = 'secret-hash'`)
	must(t, err)
	a.admin.ok("PUT", "/vendors", map[string]any{"name": "Parcel Co", "data_shared": "Name and address", "purpose": "Delivery", "contract": "signed"})
	a.admin.ok("POST", "/consents", map[string]any{"subject": map[string]any{"email": "asha@example.com"}, "purposes": []string{"marketing"}, "notice_version": "1"})
	id := a.open("access", "asha@example.com", nil)
	d := a.waitStatus(id, "in_review")
	shop := find(d, "Shop database", "copy", 1)
	if shop.Status != "done" || shop.Found == nil || *shop.Found != 3 || !strings.Contains(shop.Detail, "customers.password_hash") {
		t.Fatalf("shop step %+v", shop)
	}
	if s := find(d, "Email tool", "copy", 1); s.Status != "done" || !strings.Contains(s.Detail, "unsubscribe_token") {
		t.Fatalf("email step %+v", s)
	}
	check := map[string]any{"check": "Called the number on their account", "format": "json"}
	// Nobody gets a file while a system is missing from it.
	a.admin.refused(409, "1 system is missing", "POST", "/requests/"+id+"/copy/file", check)
	a.copyDone(id)

	// Only people who handle requests may look, and every look leaves a trace.
	viewer := a.signedIn("viewer")
	viewer.refused(403, "", "POST", "/requests/"+id+"/copy", nil)
	a.keyed("requests:read", "requests:write").refused(403, "", "POST", "/requests/"+id+"/copy", nil)
	seen := a.admin.ok("POST", "/requests/"+id+"/copy", nil)
	if len(seen["systems"].([]any)) != 4 || len(seen["shared_with"].([]any)) != 1 || len(seen["agreed"].([]any)) != 1 {
		t.Fatalf("copy %v", seen)
	}
	a.admin.refused(400, "second time", "POST", "/requests/"+id+"/copy/file", map[string]any{"check": " "})
	// The team has nobody to email here, so it hands the file over itself.
	a.admin.refused(409, "cannot email", "POST", "/requests/"+id+"/copy/send", map[string]any{"check": "Called them"})
	check["leave_out"] = []map[string]any{{"system_id": a.sys["Shop database"], "table": "orders", "column": "total_rupees"}, {"system_id": a.sys["Support desk"]}}
	status, b := a.admin.raw("POST", "/api/v1/requests/"+id+"/copy/file", check)
	if status != 200 {
		t.Fatalf("file: %d %s", status, b)
	}
	var f core.PersonFile
	must(t, json.Unmarshal(b, &f))
	if len(f.Systems) != 3 || f.Company != "Harbour Tea" || f.Person.Email != "asha@example.com" || len(f.Uses) != 3 {
		t.Fatalf("file %s", b)
	}
	for _, no := range []string{"secret-hash", "\"total_rupees\"", "\"u-1\""} {
		if strings.Contains(string(b), no) {
			t.Errorf("the file has %s", no)
		}
	}
	for _, yes := range []string{"Invoice 7", "delivery_address", "Shop database: orders.total_rupees", "Parcel Co"} {
		if !strings.Contains(string(b), yes) {
			t.Errorf("the file lacks %s: %s", yes, b)
		}
	}
	if a.count(`select count(*) from evidence where type in ('copy.viewed', 'copy.taken') and request_id = $1`, id) != 2 {
		t.Error("the looks were not noted")
	}
	if a.count(`select count(*) from evidence where data::text like '%Asha%' or summary like '%asha@%'`) != 0 {
		t.Error("the evidence names them")
	}

	// A fresh copy replaces the old one.
	a.admin.ok("POST", "/requests/"+id+"/copy/again", nil)
	d = a.copyDone(id)
	if n := len(d.Tasks); n != 4 {
		t.Fatalf("%d steps after gathering again", n)
	}
	a.admin.ok("POST", "/requests/"+id+"/finish", map[string]any{"outcome": "Handed over in the shop", "answered": true})
	if a.count(`select count(*) from tasks where copy_enc is not null`) != 0 {
		t.Error("the copy outlived the request")
	}
}

func TestTheFileNeedsMoreThanTheInbox(t *testing.T) {
	in, withMail := newInbox(t)
	a := start(t, nil, withMail).connect()
	// Whoever writes a name in a form writes it into this file too.
	_, err := a.shop.Exec(t.Context(), `update customers set full_name = '<script>alert(1)</script>' where email = 'asha@example.com'`)
	must(t, err)
	a.admin.ok("PUT", "/languages", map[string]any{"own": "en", "on": []map[string]any{{"code": "en"}, {"code": "de"}}})
	id, _ := a.sent("access", map[string]any{"language": "de"})
	c := a.client()
	c.ok("POST", "/public/requests/confirm", map[string]any{"token": in.token(t, "asha@example.com", 1)})
	a.copyDone(id)
	sent := a.admin.ok("POST", "/requests/"+id+"/copy/send", map[string]any{"check": "Called the number on their account", "answer": "Call us with questions."})
	code := sent["code"].(string)
	if !regexp.MustCompile(`^[A-Z2-9]{4}-[A-Z2-9]{4}$`).MatchString(code) {
		t.Fatalf("code %q", code)
	}
	link := in.token(t, "asha@example.com", 2)
	mail := in.to("asha@example.com")[1]
	if strings.Contains(mail.body, code) || strings.Contains(mail.body, "Shop") || !strings.Contains(mail.subject, "Ihre Daten sind bereit") || !strings.Contains(mail.body, "Call us with questions.") {
		t.Fatalf("email %+v", mail)
	}
	d := a.waitStatus(id, "completed")
	if d.File == nil || d.File.OpenedAt != nil || a.count(`select count(*) from evidence where data::text like '%' || $1 || '%'`, code) != 0 {
		t.Fatalf("after sending: %+v", d.File)
	}
	page := c.ok("POST", "/public/requests/open", map[string]any{"token": link})
	if page["state"] != "ready" || page["words"].(map[string]any)["file_code"] != "Code" {
		t.Fatalf("page %v", page)
	}

	get := func(code, format string) (int, string) {
		s, b := c.raw("POST", "/api/v1/public/requests/file", map[string]any{"token": link, "code": code, "format": format})
		return s, string(b)
	}
	for range 10 {
		if s, b := get("AAAA-AAAA", "json"); s != 403 || !strings.Contains(b, "code_wrong") {
			t.Fatalf("wrong code: %d %s", s, b)
		}
	}
	// Even the right one is of no use now, or guessing would only cost time.
	if s, _ := get(code, "json"); s != 403 {
		t.Fatalf("locked file: %d", s)
	}
	if !a.request(id).File.Locked {
		t.Fatal("the team cannot see that it is locked")
	}
	next := a.admin.ok("POST", "/requests/"+id+"/copy/code", nil)["code"].(string)
	if s, _ := get(code, "json"); s != 403 {
		t.Fatal("the old code still works")
	}
	// People type what they hear.
	s, html := get(" "+strings.ToLower(strings.ReplaceAll(next, "-", " ")), "")
	if s != 200 || !strings.Contains(html, "Ihre personenbezogenen Daten") || !strings.Contains(html, "&lt;script&gt;") || strings.Contains(html, "<script") {
		t.Fatalf("file: %d %s", s, html)
	}
	if s, b := get(next, "json"); s != 200 || !json.Valid([]byte(b)) {
		t.Fatalf("json: %d %s", s, b)
	}
	if d := a.request(id); d.File.OpenedAt == nil || d.File.Locked || a.count(`select count(*) from evidence where type = 'copy.opened'`) != 1 {
		t.Fatalf("after opening: %+v", d.File)
	}

	_, err = a.db.Exec(t.Context(), `update person_files set expires_at = now() - interval '1 second', opened_at = null`)
	must(t, err)
	if s, _ := get(next, "json"); s != http.StatusForbidden {
		t.Fatal("the file is still there after its time")
	}
	if page := c.ok("POST", "/public/requests/open", map[string]any{"token": link}); page["state"] != "finished" {
		t.Fatalf("page %v", page)
	}
	_, err = a.db.Exec(t.Context(), `update schedules set next_run_at = now() where kind = 'cleanup'`)
	must(t, err)
	eventually(t, "the file to be deleted", func() bool {
		return a.count(`select count(*) from person_files`) == 0 && a.count(`select count(*) from evidence where type = 'copy.deleted' and summary like '%never opened%'`) == 1
	})
	a.admin.refused(409, "no file waiting", "POST", "/requests/"+id+"/copy/code", nil)
}
