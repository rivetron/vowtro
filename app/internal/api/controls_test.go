package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rivetron/vowtro/internal/core"
)

func TestControlsCoverTheCriteria(t *testing.T) {
	want := []string{"P1.1", "P2.1", "P7.1", "P8.1"}
	for prefix, n := range map[string]int{"CC1": 5, "CC2": 3, "CC3": 4, "CC4": 2, "CC5": 3, "CC6": 8, "CC7": 5, "CC8": 1, "CC9": 2, "A1": 3, "C1": 2, "P3": 2, "P4": 3, "P5": 2, "P6": 7} {
		for i := range n {
			want = append(want, fmt.Sprintf("%s.%d", prefix, i+1))
		}
	}
	covered, keys := map[string]bool{}, map[string]bool{}
	for _, c := range core.Controls {
		if keys[c.Key] {
			t.Errorf("%s is used twice", c.Key)
		}
		keys[c.Key] = true
		for _, criterion := range c.Criteria {
			covered[criterion] = true
			if !slices.Contains(want, criterion) {
				t.Errorf("%s names %s, which does not exist", c.Key, criterion)
			}
		}
	}
	for _, criterion := range want {
		if !covered[criterion] {
			t.Errorf("no control covers %s", criterion)
		}
	}
}

type controls struct {
	t *testing.T
	a *app
}

func (c controls) get(key string) map[string]any {
	for _, s := range c.a.admin.ok("GET", "/controls", nil)["controls"].([]any) {
		if s := s.(map[string]any); s["key"] == key {
			return s
		}
	}
	return nil
}

func TestControls(t *testing.T) {
	a := start(t, nil).connect()
	c := controls{t, a}
	a.admin.refused(404, "switched off", "GET", "/controls", nil)
	a.turnOn("soc2")
	eventually(t, "the first check", func() bool { return c.get("VC-35")["state"] == "in_place" })
	if s := c.get("VC-32"); s["state"] != "gap" || !strings.Contains(s["detail"].(string), "1 account") {
		t.Fatalf("two-step: %v", s)
	}
	if c.get("VC-25") != nil || c.get("VC-41") != nil {
		t.Fatal("controls outside the scope are listed")
	}
	a.admin.refused(400, "unknown category", "PUT", "/controls/scope", map[string]any{"scope": []string{"speed"}})
	a.sql(`update systems set retention = '' where name = 'Accounts'`)
	a.admin.ok("PUT", "/controls/scope", map[string]any{"scope": []string{"privacy"}})
	eventually(t, "the wider scope", func() bool { return c.get("VC-41")["state"] == "gap" })

	review := map[string]any{"state": "working", "owner": "Mira", "note": "Read the minutes", "link": "https://docs.example/minutes"}
	a.admin.refused(400, "by itself", "POST", "/controls/VC-35/review", review)
	a.admin.refused(400, "full web address", "POST", "/controls/VC-02/review", map[string]any{"state": "working", "note": "x", "link": "javascript:alert(1)"})
	a.admin.refused(400, "what you saw", "POST", "/controls/VC-02/review", map[string]any{"state": "working"})
	a.admin.refused(404, "", "POST", "/controls/VC-99/review", review)
	a.signedIn("viewer").refused(403, "permission", "POST", "/controls/VC-02/review", review)
	a.admin.ok("POST", "/controls/VC-02/review", review)
	if s := c.get("VC-02"); s["state"] != "in_place" {
		t.Fatalf("%v", s)
	}
	a.sql(`update control_reviews set reviewed_at = now() - interval '13 months'`)
	if s := c.get("VC-02"); s["state"] != "due" {
		t.Fatalf("an old review still counts: %v", s)
	}

	export := func(from, to time.Time) string {
		status, b := a.admin.raw("GET", "/api/v1/controls/export?from="+from.Format(time.DateOnly)+"&to="+to.Format(time.DateOnly), nil)
		if status != 200 {
			t.Fatalf("%d %s", status, b)
		}
		return string(b)
	}
	now := time.Now().UTC()
	if f := export(now.AddDate(0, 0, -7), now); !strings.Contains(f, "2017 Trust Services Criteria") || !strings.Contains(f, "VC-32,") || !strings.Contains(f, "Checked by Vowtro,Gap") || !strings.Contains(f, "Nothing recorded in this period") || strings.Contains(f, "Read the minutes") {
		t.Fatal(f)
	}
	if f := export(now.AddDate(-2, 0, 0), now); !strings.Contains(f, "Read the minutes") {
		t.Fatal(f)
	}
	a.admin.refused(400, "must be a date", "GET", "/controls/export?from=x&to=y", nil)
	a.admin.refused(400, "after its start", "GET", "/controls/export?from=2026-12-31&to=2026-01-01", nil)
}

func TestAControlThatStopsWorkingIsAnnouncedOnce(t *testing.T) {
	a := start(t, nil).connect()
	a.admin.ok("POST", "/endpoints", map[string]any{"url": a.toolsU + "/events", "events": []string{"control.failed"}})
	a.turnOn("soc2")
	c := controls{t, a}
	eventually(t, "the first check", func() bool { return c.get("VC-38")["state"] == "in_place" })
	a.admin.ok("PUT", "/vendors", map[string]any{"name": "Mailer", "contract": "missing"})
	for range 2 {
		a.admin.ok("POST", "/controls/check", nil)
	}
	if n := a.count(`select count(*) from jobs where kind = 'event' and payload #>> '{body,data,control}' = 'VC-38'`); n != 1 {
		t.Fatalf("%d messages", n)
	}
	if v := a.admin.ok("GET", "/evidence/verify", nil); v["ok"] != true {
		t.Fatalf("%v", v)
	}
	a.admin.ok("PUT", "/modules/vendors", map[string]any{"enabled": false})
	a.admin.ok("POST", "/controls/check", nil)
	if s := c.get("VC-38"); s["state"] != "off" {
		t.Fatalf("%v", s)
	}
}
