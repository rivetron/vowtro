package api

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/demo"
)

func has(list []demo.Contact, email string) (stored, used bool) {
	for _, c := range list {
		if c.Email == email {
			return true, c.Subscribed
		}
	}
	return false, false
}

// The whole promise: withdraw, stop, approve, delete, catch the data coming back, delete again, prove it.
func TestWithdrawalIsFollowedUntilDataStaysGone(t *testing.T) {
	a := start(t, nil).connect()
	key := a.keyed("consent:write", "requests:write", "requests:read")
	key.ok("POST", "/consents", map[string]any{"subject": map[string]any{"email": "Asha@Example.com "}, "purposes": []string{"marketing"}, "notice_version": "v1"})
	a.admin.ok("POST", "/endpoints", map[string]any{"url": a.toolsU + "/events", "events": core.Events})
	a.admin.ok("PUT", "/modules/usage", map[string]any{"enabled": true})

	id := key.ok("POST", "/requests", map[string]any{"kind": "withdrawal", "subject": map[string]any{"email": "asha@example.com"},
		"purposes": []string{"marketing"}, "message": "Please stop. Asha, 9800000001", "verified_note": "Signed in to the shop"})["id"].(string)

	d := a.waitStatus(id, "awaiting_approval")
	if _, used := has(a.tools.Mail(), "asha@example.com"); used {
		t.Fatal("the email tool still uses the data")
	}
	if _, used := has(a.tools.Support(), "asha@example.com"); used {
		t.Fatal("the support desk still uses the data")
	}
	if len(d.Proposal) != 3 || !slices.Contains(d.Missing, "Accounts") {
		t.Fatalf("proposal %+v, not included %v", d.Proposal, d.Missing)
	}
	for _, p := range d.Proposal {
		if p.System == "Shop database" && !slices.Equal(p.OtherUses, []string{"Orders"}) {
			t.Fatalf("other uses not shown: %+v", p)
		}
	}
	stored, _ := has(a.tools.Mail(), "asha@example.com")
	if !stored {
		t.Fatal("data was deleted before anyone approved")
	}

	// Keep the shop account, which is still needed for orders.
	choices := []core.Choice{
		{SystemID: a.sys["Shop database"], Reason: "Still a customer"},
		{SystemID: a.sys["Email tool"], Delete: true},
		{SystemID: a.sys["Support desk"], Delete: true},
	}
	key.refused(403, "a person has to sign in", "POST", "/requests/"+id+"/approve", map[string]any{"round": 1, "choices": choices})
	a.admin.refused(400, "say why Shop database", "POST", "/requests/"+id+"/approve", map[string]any{"round": 1,
		"choices": append([]core.Choice{{SystemID: a.sys["Shop database"]}}, choices[1:]...)})
	a.admin.ok("POST", "/requests/"+id+"/approve", map[string]any{"round": 1, "choices": choices})

	a.waitStatus(id, "monitoring")
	if stored, _ := has(a.tools.Mail(), "asha@example.com"); stored {
		t.Fatal("not deleted from the email tool")
	}
	a.tools.SyncMail()

	eventually(t, "the recheck to notice", func() bool { return a.request(id).Round == 2 })
	d = a.request(id)
	if d.Status != "awaiting_approval" || len(d.Proposal) != 1 || d.Proposal[0].System != "Email tool" {
		t.Fatalf("second round is wrong: %s %+v", d.Status, d.Proposal)
	}
	a.admin.refused(409, "moved on", "POST", "/requests/"+id+"/approve", map[string]any{"round": 1, "choices": choices})
	a.approveAll(id)

	d = a.waitStatus(id, "completed")
	if d.Outcome != "Deleted from 2 systems and still gone at the last check. Use was stopped in 1 system at the last check" {
		t.Fatal(d.Outcome)
	}
	if d.Subject != nil || d.Message != "" {
		t.Fatal("the person's details were not wiped")
	}
	if v, err := a.core.VerifyEvidence(context.Background()); err != nil || !v.OK {
		t.Fatal(v, err)
	}
	eventually(t, "the completed event", func() bool { return strings.Contains(strings.Join(a.tools.Events(), ""), "request.completed") })
	a.noPersonalData("asha@example.com", "9800000001", "Asha")
	if strings.Contains(strings.ToLower(strings.Join(a.tools.Events(), "")), "asha") {
		t.Fatal("an event names the person")
	}
}

// noPersonalData searches every column of every table.
func (a *app) noPersonalData(words ...string) {
	a.t.Helper()
	ctx := context.Background()
	rows, err := a.db.Query(ctx, `select tablename from pg_tables where schemaname = 'public'`)
	must(a.t, err)
	var tables []string
	for rows.Next() {
		var name string
		must(a.t, rows.Scan(&name))
		tables = append(tables, name)
	}
	if len(tables) < 15 {
		a.t.Fatal("the search did not cover the database")
	}
	for _, table := range tables {
		for _, w := range words {
			if n := a.count(`select count(*) from `+table+` x where x::text ilike '%' || $1 || '%'`, w); n > 0 {
				a.t.Errorf("%q is still in %s", w, table)
			}
		}
	}
}

func TestErasureWithBrokenSystemHoldAndManualStep(t *testing.T) {
	a := start(t, nil).connect()
	id := a.open("erasure", "kabir@example.com", nil)
	d := a.waitStatus(id, "awaiting_approval")
	if len(d.Proposal) != 4 || len(d.Missing) != 0 {
		t.Fatalf("%+v %v", d.Proposal, d.Missing)
	}
	var choices []core.Choice
	for _, p := range d.Proposal {
		choices = append(choices, core.Choice{SystemID: p.SystemID, Delete: true})
	}
	a.admin.refused(400, "on hold", "POST", "/requests/"+id+"/approve", map[string]any{"round": 1, "choices": choices})
	if len(a.request(id).Tasks) != 4 {
		t.Fatal("a refused approval left something behind")
	}

	a.tools.BreakSupport(true)
	a.approveAll(id)
	eventually(t, "the support desk step to fail", func() bool { return find(a.request(id), "Support desk", "delete", 1).Status == "failed" })
	eventually(t, "the step by hand", func() bool { return find(a.request(id), "Accounts", "delete", 1).Status == "needs_person" })
	d = a.request(id)
	if d.Status != "deleting" || !d.Attention {
		t.Fatalf("status %s, attention %v", d.Status, d.Attention)
	}
	a.tools.BreakSupport(false)
	a.admin.ok("POST", "/tasks/"+find(d, "Support desk", "delete", 1).ID+"/retry", nil)

	manual := find(d, "Accounts", "delete", 1)
	if manual.Status != "needs_person" {
		t.Fatalf("%+v", manual)
	}
	a.admin.refused(400, "required", "POST", "/tasks/"+manual.ID+"/confirm", map[string]any{"note": " "})
	for _, note := range []string{"1", "done", "  ok     ", "12345678901"} {
		a.admin.refused(400, "only proof", "POST", "/tasks/"+manual.ID+"/confirm", map[string]any{"note": note})
	}
	a.admin.ok("POST", "/tasks/"+manual.ID+"/confirm", map[string]any{"note": "Removed from the ledger, ticket 12"})

	a.waitStatus(id, "completed")
	var customers, orders, named int
	must(t, a.shop.QueryRow(context.Background(), `select (select count(*) from customers where email = 'kabir@example.com'),
		(select count(*) from orders), (select count(*) from orders where delivery_address is null and customer_id is null)`).Scan(&customers, &orders, &named))
	if customers != 0 || orders != 10 || named != 2 {
		t.Fatalf("customers %d, orders %d, cleared %d", customers, orders, named)
	}
	a.noPersonalData("kabir@example.com")
}

func TestRestoredBackupIsNoticed(t *testing.T) {
	a := start(t, nil).connect()
	id := a.open("erasure", "neha@example.com", nil)
	a.approveAll(id)
	eventually(t, "manual step", func() bool { return find(a.request(id), "Accounts", "delete", 1).Status == "needs_person" })
	a.admin.ok("POST", "/tasks/"+find(a.request(id), "Accounts", "delete", 1).ID+"/confirm", map[string]any{"note": "Removed by hand"})
	a.waitStatus(id, "completed")

	must(t, demo.ResetShop(context.Background(), a.shop))
	a.tools.SyncMail()
	key := a.keyed("restores:write")
	for _, name := range []string{"Shop database", "Email tool"} {
		key.ok("POST", "/systems/"+a.sys[name]+"/restored", nil)
	}
	a.admin.refused(400, "cannot be checked automatically", "POST", "/systems/"+a.sys["Support desk"]+"/restored", nil)

	var restored []map[string]any
	eventually(t, "a request for each system", func() bool {
		restored = nil
		for _, r := range a.admin.list("/requests?open=true") {
			if r["source"] == "restore" && r["status"] == "awaiting_approval" {
				restored = append(restored, r)
			}
		}
		return len(restored) == 2
	})
	// Only the deleted person is reported, not everyone in the backup.
	for _, r := range restored {
		if r["person"] != "n***@example.com" {
			t.Fatal(r)
		}
	}
	a.approveAll(restored[0]["id"].(string))
	a.waitStatus(restored[0]["id"].(string), "completed")

	// The person really signed up again, so the next restore check must leave them alone.
	second := restored[1]["id"].(string)
	a.admin.ok("POST", "/requests/"+second+"/finish", map[string]any{"outcome": "Signed up again", "new_signup": true})
	before := a.count(`select count(*) from evidence where type = 'restore.checked'`)
	key.ok("POST", "/systems/"+a.sys["Shop database"]+"/restored", nil)
	key.ok("POST", "/systems/"+a.sys["Email tool"]+"/restored", nil)
	eventually(t, "both checks", func() bool {
		return a.count(`select count(*) from evidence where type = 'restore.checked'`) == before+2
	})
	if n := len(a.admin.list("/requests?open=true")); n != 0 {
		t.Fatalf("%d requests opened for someone who signed up again", n)
	}
}

func TestSameRequestTwiceIsOneRequest(t *testing.T) {
	a := start(t, nil).connect()
	var wg sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		wg.Go(func() {
			_, b := a.admin.raw("POST", "/api/v1/requests", map[string]any{"kind": "erasure", "subject": map[string]any{"email": "zoya@example.com"}, "verified_note": "ok"})
			var out struct{ ID string }
			json.Unmarshal(b, &out)
			ids[i] = out.ID
		})
	}
	wg.Wait()
	if slices.Sort(ids); ids[0] == "" || ids[0] != ids[7] {
		t.Fatal(ids)
	}

	one := a.open("grievance", "zoya@example.com", map[string]any{"message": "first"})
	two := a.open("grievance", "zoya@example.com", map[string]any{"message": "second"})
	if one == two {
		t.Fatal("the second grievance was lost")
	}
	if got := a.request(two).Message; got != "second" {
		t.Fatal(got)
	}
	a.admin.ok("POST", "/requests/"+two+"/finish", map[string]any{"outcome": "Answered by email", "answered": true})
	if d := a.request(two); d.Status != "completed" || d.Message != "" {
		t.Fatalf("%+v", d)
	}
}

func TestWithdrawingAgainAfterAgreeingAgain(t *testing.T) {
	a := start(t, nil).connect()
	agree := map[string]any{"subject": map[string]any{"email": "rohan@example.com"}, "purposes": []string{"marketing"}, "notice_version": "v1"}
	a.admin.ok("POST", "/consents", agree)
	a.admin.ok("POST", "/consents", agree)
	if n := a.count(`select count(*) from consents`); n != 1 {
		t.Fatalf("%d consents after agreeing twice", n)
	}
	first := a.open("withdrawal", "rohan@example.com", nil)
	a.waitStatus(first, "awaiting_approval")
	if n := a.count(`select count(*) from consents where withdrawn_at is null`); n != 0 {
		t.Fatal("consent still active")
	}
	if again := a.open("withdrawal", "rohan@example.com", map[string]any{"purposes": []string{"marketing"}}); again != first {
		t.Fatal("a repeated withdrawal opened a second request")
	}
	a.admin.ok("POST", "/consents", agree)
	if d := a.request(first); !slices.Equal(d.AgreedAgain, []string{"Marketing"}) {
		t.Fatalf("agreed again: %v", d.AgreedAgain)
	}
	second := a.open("withdrawal", "rohan@example.com", map[string]any{"purposes": []string{"marketing"}})
	if second == first {
		t.Fatal("the new withdrawal was swallowed by the old one")
	}
	a.waitStatus(second, "awaiting_approval")
	if n := a.count(`select count(*) from consents where withdrawn_at is null`); n != 0 {
		t.Fatal("the new consent was not withdrawn")
	}
}

func TestCannotCloseWhileASystemStillUsesTheData(t *testing.T) {
	a := start(t, nil).connect()
	a.tools.BreakSupport(true)
	id := a.open("withdrawal", "asha@example.com", map[string]any{"purposes": []string{"marketing"}})
	d := a.waitStatus(id, "awaiting_approval")
	if !d.Attention || find(d, "Support desk", "stop", 1).Status != "failed" || find(d, "Support desk", "preview", 1).Status != "failed" {
		t.Fatalf("%+v", d.Tasks)
	}
	a.admin.refused(409, "still be using", "POST", "/requests/"+id+"/finish", map[string]any{"outcome": "Keep everything"})
	a.tools.BreakSupport(false)
	a.admin.ok("POST", "/tasks/"+find(d, "Support desk", "stop", 1).ID+"/retry", nil)
	a.admin.ok("POST", "/tasks/"+find(d, "Support desk", "preview", 1).ID+"/retry", nil)
	eventually(t, "both retries", func() bool {
		d = a.request(id)
		return !d.Attention && d.Status == "awaiting_approval" && find(d, "Support desk", "preview", 1).Status == "done"
	})
	a.admin.ok("POST", "/requests/"+id+"/finish", map[string]any{"outcome": "Keep everything"})
}

func TestMissingIdentifierIsNeverReportedAsClean(t *testing.T) {
	a := start(t, nil).connect()
	id := a.admin.ok("POST", "/requests", map[string]any{"kind": "erasure", "subject": map[string]any{"phone": "+91 98000 00001"}, "verified_note": "OTP"})["id"].(string)
	d := a.waitStatus(id, "awaiting_approval")
	for _, p := range d.Proposal {
		if p.Kind == "postgres" && (p.Status != "needs_person" || p.Found != nil) {
			t.Fatalf("%+v", p)
		}
	}
}

// A worker that dies mid-step leaves its job locked. Another must pick it up, but only after the lock ends.
func TestStepOfACrashedWorkerIsPickedUp(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.RecheckDelays = []time.Duration{time.Hour} }).connect()
	id := a.open("withdrawal", "asha@example.com", map[string]any{"purposes": []string{"marketing"}})
	a.approveAll(id)
	a.waitStatus(id, "monitoring")
	_, err := a.db.Exec(context.Background(), `update jobs set run_at = now(), attempts = 1, lock_token = gen_random_uuid(),
		locked_until = now() + interval '1 second' where kind = 'task' and status = 'queued'`)
	must(t, err)
	time.Sleep(500 * time.Millisecond)
	if d := a.request(id); d.Status != "monitoring" {
		t.Fatal("a locked job was run twice")
	}
	a.waitStatus(id, "completed")
}
