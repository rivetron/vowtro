package api

import (
	"context"
	"testing"
	"time"
)

func TestOverviewCountsWhatWaitsForAPerson(t *testing.T) {
	a := start(t, nil)
	if o := a.admin.ok("GET", "/overview", nil); o["requests_waiting"] != 0.0 || o["incidents_open"] != 0.0 || o["notice_outdated"] != false {
		t.Fatal(o)
	}
	a.admin.ok("POST", "/requests", map[string]any{"kind": "grievance", "subject": map[string]any{"email": "asha@example.com"}})
	a.admin.ok("PUT", "/incidents", map[string]any{"title": "Laptop lost", "discovered_at": time.Now().Format(time.RFC3339)})
	a.admin.ok("PUT", "/vendors", map[string]any{"name": "Postbox", "contract": "missing"})
	a.admin.ok("POST", "/notice", map[string]any{"sections": []map[string]any{{"heading": "Hello", "body": "We care."}}})
	a.admin.ok("PUT", "/purposes", map[string]any{"key": "marketing", "name": "Marketing", "description": "Offers"})
	o := a.admin.ok("GET", "/overview", nil)
	if o["requests_waiting"] != 1.0 || o["incidents_open"] != 1.0 || o["vendors_without_contract"] != 1.0 || o["notice_outdated"] != true {
		t.Fatal(o)
	}
}

func TestActivityCoversThirtyDaysOnTheReadersClock(t *testing.T) {
	a := start(t, nil)
	_, err := a.db.Exec(context.Background(), `insert into requests (kind, status, source, subject_hashes, subject_label, due_at, created_at, closed_at) values
		('access', 'completed', 'staff', '{}', 'a', now(), (date_trunc('day', now() at time zone 'UTC') - interval '3 days' + interval '20 hours') at time zone 'UTC', now() - interval '1 hour'),
		('access', 'completed', 'staff', '{}', 'b', now(), now() - interval '90 days', now() - interval '80 days')`)
	must(t, err)
	opened := func(offset string) (string, int) {
		days := a.admin.list("/activity?offset=" + offset)
		if len(days) != 30 {
			t.Fatalf("%d days", len(days))
		}
		on, total := "", 0
		for _, d := range days {
			if n := int(d["opened"].(float64)); n > 0 {
				on, total = d["day"].(string), total+n
			}
		}
		return on, total
	}
	day := time.Now().UTC().AddDate(0, 0, -3)
	if on, n := opened("0"); n != 1 || on != day.Format(time.DateOnly) {
		t.Fatal(on, n)
	}
	// 20:00 in London is already the next day in India.
	if on, n := opened("330"); n != 1 || on != day.AddDate(0, 0, 1).Format(time.DateOnly) {
		t.Fatal(on, n)
	}
	a.admin.refused(400, "within 14 hours", "GET", "/activity?offset=9000", nil)
}
