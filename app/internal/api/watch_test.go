package api

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/demo"
)

func delays(d ...time.Duration) func(*config.Config) {
	return func(c *config.Config) { c.RecheckDelays = d }
}

func keepAll(d core.RequestDetail) []core.Choice {
	var choices []core.Choice
	for _, p := range d.Proposal {
		choices = append(choices, core.Choice{SystemID: p.SystemID, Reason: "Still a customer"})
	}
	return choices
}

func (a *app) mailUsed(email string) bool {
	_, used := has(a.tools.Mail(), email)
	return used
}

// Importing an old list turns use back on. Vowtro turns it off again, whether or not anyone has decided yet.
func TestUseThatStartsAgainIsStopped(t *testing.T) {
	a := start(t, nil, delays(time.Second, 4*time.Second)).connect()
	a.admin.ok("POST", "/endpoints", map[string]any{"url": a.toolsU + "/events", "events": core.Events})
	id := a.open("withdrawal", "asha@example.com", map[string]any{"purposes": []string{"marketing"}})
	d := a.waitStatus(id, "awaiting_approval")

	a.tools.SyncMail()
	must(t, demo.ResetShop(context.Background(), a.shop))
	eventually(t, "the first checks", func() bool {
		d = a.request(id)
		return find(d, "Email tool", "recheck_use", 1).Status == "done" && find(d, "Shop database", "recheck_use", 1).Status == "done" &&
			find(d, "Support desk", "recheck_use", 1).Status == "done"
	})
	if a.mailUsed("asha@example.com") || !a.mailUsed("neha@example.com") {
		t.Fatalf("wrong people stopped: %+v", a.tools.Mail())
	}
	var shopUses int
	must(t, a.shop.QueryRow(context.Background(), `select count(*) from customers where marketing_ok`).Scan(&shopUses))
	if shopUses != len(demo.People)-1 {
		t.Fatalf("%d people in use in the shop", shopUses)
	}
	for name, want := range map[string]int{"Email tool": 1, "Shop database": 1, "Support desk": 0} {
		if got := find(d, name, "recheck_use", 1).Found; got == nil || *got != want {
			t.Fatalf("%s: found %v, want %d", name, got, want)
		}
	}
	if d.Status != "awaiting_approval" || d.Round != 1 {
		t.Fatalf("stopping use changed the request: %s, round %d", d.Status, d.Round)
	}
	eventually(t, "the alert", func() bool { return strings.Contains(strings.Join(a.tools.Events(), ""), "use.resumed") })

	// Keeping everything does not end the watch.
	a.approve(id, keepAll)
	if d = a.request(id); d.Status != "monitoring" || d.Subject == nil {
		t.Fatalf("status %s, person known: %v", d.Status, d.Subject != nil)
	}
	a.tools.SyncMail()
	d = a.waitStatus(id, "completed")
	if a.mailUsed("asha@example.com") {
		t.Fatal("use started again after the decision and was not stopped")
	}
	if d.Outcome != "Finished without deleting anything. Use was stopped in 3 systems at the last check" {
		t.Fatal(d.Outcome)
	}
	a.noPersonalData("asha@example.com")
}

func TestClosingAWithdrawalKeepsWatchingUse(t *testing.T) {
	a := start(t, nil, delays(2*time.Second)).connect()
	id := a.open("withdrawal", "zoya@example.com", map[string]any{"purposes": []string{"marketing"}})
	a.waitStatus(id, "awaiting_approval")
	a.admin.ok("POST", "/requests/"+id+"/finish", map[string]any{"outcome": "Kept for orders."})
	if d := a.request(id); d.Status != "monitoring" || d.Subject == nil {
		t.Fatalf("status %s, person known: %v", d.Status, d.Subject != nil)
	}
	a.tools.SyncMail()
	d := a.waitStatus(id, "completed")
	if a.mailUsed("zoya@example.com") {
		t.Fatal("not stopped again")
	}
	if d.Subject != nil || d.Outcome != "Kept for orders. Use was stopped in 3 systems at the last check" {
		t.Fatalf("%q, person known: %v", d.Outcome, d.Subject != nil)
	}
}

func TestANewConsentIsNotUndone(t *testing.T) {
	a := start(t, nil, delays(time.Second)).connect()
	id := a.open("withdrawal", "rohan@example.com", map[string]any{"purposes": []string{"marketing"}})
	a.waitStatus(id, "awaiting_approval")
	a.admin.ok("POST", "/consents", map[string]any{"subject": map[string]any{"email": "rohan@example.com"}, "purposes": []string{"marketing"}, "notice_version": "v2"})
	a.tools.SyncMail()
	eventually(t, "the check", func() bool { return find(a.request(id), "Email tool", "recheck_use", 1).Status == "kept" })
	if !a.mailUsed("rohan@example.com") {
		t.Fatal("a new consent was undone")
	}
}

// Data that returns after a deletion is in use again too. That must not wait for an approval.
func TestReturnedDataIsNotUsedWhileItWaits(t *testing.T) {
	a := start(t, nil, delays(time.Second)).connect()
	id := a.open("withdrawal", "neha@example.com", map[string]any{"purposes": []string{"marketing"}})
	a.approveAll(id)
	a.waitStatus(id, "monitoring")
	a.tools.SyncMail()
	eventually(t, "a second round", func() bool { return a.request(id).Round == 2 })
	eventually(t, "use to stop", func() bool { return find(a.request(id), "Email tool", "stop", 2).Status == "done" })
	stored, used := has(a.tools.Mail(), "neha@example.com")
	if !stored || used {
		t.Fatalf("stored %v, used %v", stored, used)
	}
	if d := a.request(id); d.Status != "awaiting_approval" {
		t.Fatal(d.Status)
	}
	// Closing now leaves the returned data in place, so nothing may say it is gone.
	a.admin.ok("POST", "/requests/"+id+"/finish", map[string]any{"outcome": "Kept this time"})
	// How many systems it names depends on how many checks were done before the approval.
	if d := a.waitStatus(id, "completed"); !strings.HasPrefix(d.Outcome, "Kept this time. Use was stopped in ") || strings.Contains(d.Outcome, "gone") {
		t.Fatal(d.Outcome)
	}
}

// A system that cannot say whether data is in use is stopped again, and never reported as checked.
func TestASystemThatCannotSayIsStoppedAgain(t *testing.T) {
	a := start(t, nil, delays(time.Second)).connect()
	i := slices.IndexFunc(a.tools.Systems(a.toolsU, a.shopU), func(s map[string]any) bool { return s["name"] == "Support desk" })
	old := a.tools.Systems(a.toolsU, a.shopU)[i]
	old["name"] = "Old desk"
	delete(old["config"].(map[string]any), "stop_field")
	delete(old["config"].(map[string]any), "stop_value")
	a.admin.ok("POST", "/systems", old)

	id := a.open("withdrawal", "kabir@example.com", map[string]any{"purposes": []string{"marketing"}})
	a.approve(id, keepAll)
	d := a.waitStatus(id, "completed")
	check := find(d, "Old desk", "recheck_use", 1)
	if check.Status != "done" || check.Found != nil || check.Detail == "" {
		t.Fatalf("%+v", check)
	}
	if !strings.HasSuffix(d.Outcome, "Use was stopped in 3 systems at the last check") {
		t.Fatal(d.Outcome)
	}
}
