package api

import (
	"strings"
	"testing"
	"time"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
)

// addTable makes the shop's rules reach one more table.
func (a *app) addTable(rule map[string]any) {
	a.t.Helper()
	in := a.tools.Systems(a.toolsU, a.shopU)[0]
	cfg := in["config"].(map[string]any)
	related := cfg["related"].([]map[string]any)
	cfg["related"] = append(related[:len(related):len(related)], rule)
	a.admin.ok("PUT", "/systems/"+a.sys["Shop database"], in)
}

func TestADeletionNeverGoesBeyondItsApproval(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.DeleteDelay = 700 * time.Millisecond }).connect()
	a.exec(`create table reviews (id serial primary key, customer_id int, words text)`)
	a.exec(`insert into reviews (customer_id, words) select id, 'Lovely tea' from customers, generate_series(1, 3)`)
	reviews := func() (n int) {
		must(t, a.shop.QueryRow(t.Context(), `select count(*) from reviews`).Scan(&n))
		return n
	}
	before := reviews()
	id := a.open("erasure", "asha@example.com", nil)
	d := a.waitStatus(id, "awaiting_approval")
	for _, p := range d.Proposal {
		if p.System == "Shop database" && (len(p.Parts) < 2 || p.Parts[0].Table != "customers" || p.Parts[0].Rows != 1) {
			t.Fatalf("the approver cannot see what goes: %+v", p.Parts)
		}
	}
	a.approveAll(id)
	// Someone changes the rules after the approval.
	a.addTable(map[string]any{"table": "reviews", "column": "customer_id", "action": "delete"})
	shop := func() core.Task { return find(a.request(id), "Shop database", "delete", 1) }
	eventually(t, "the deletion to stop", func() bool { return shop().Status == "failed" })
	s := shop()
	if !strings.Contains(s.Error, "reviews (0 approved, 3 now)") || strings.Contains(s.Error, "customers") {
		t.Fatal(s.Error)
	}
	var left int
	must(t, a.shop.QueryRow(t.Context(), `select count(*) from customers where email = 'asha@example.com'`).Scan(&left))
	if left != 1 || reviews() != before {
		t.Fatalf("a stopped deletion changed something: %d people, %d of %d reviews", left, reviews(), before)
	}
	if n := a.count(`select count(*) from evidence where request_id = $1 and type = 'deletion.stopped'`, id); n != 1 {
		t.Fatalf("%d entries say that it stopped", n)
	}
	// Trying again does not get around it.
	a.admin.ok("POST", "/tasks/"+s.ID+"/retry", nil)
	eventually(t, "the deletion to stop again", func() bool { return shop().Status == "failed" })
	total := 0
	for _, p := range shop().Parts {
		if p.Action != "keep" {
			total += p.Rows
		}
	}
	approve := "/tasks/" + s.ID + "/approve"
	a.admin.refused(409, "numbers have changed", "POST", approve, map[string]any{"rows": total + 1})
	a.signedIn("approver").ok("POST", approve, map[string]any{"rows": total})
	eventually(t, "the deletion", func() bool { return shop().Status == "done" })
	if reviews() != before-3 {
		t.Fatalf("%d of %d reviews left", reviews(), before)
	}
	a.admin.refused(409, "not waiting", "POST", approve, map[string]any{"rows": total})
	if v := a.admin.ok("GET", "/evidence/verify", nil); v["ok"] != true {
		t.Fatal(v)
	}
}

func TestPausedDeletionsWait(t *testing.T) {
	a := start(t, nil).connect()
	a.admin.refused(400, "why", "PUT", "/deletions/pause", map[string]any{"reason": " "})
	a.admin.refused(409, "not paused", "DELETE", "/deletions/pause", nil)
	a.admin.ok("PUT", "/deletions/pause", map[string]any{"reason": "Moving the shop"})
	a.admin.refused(409, "already paused", "PUT", "/deletions/pause", map[string]any{"reason": "Again"})
	if p, _ := a.admin.ok("GET", "/overview", nil)["deletions_paused"].(map[string]any); p["reason"] != "Moving the shop" || p["by"] != "Mira Admin" {
		t.Fatal(p)
	}
	id := a.open("erasure", "asha@example.com", nil)
	a.approveAll(id)
	eventually(t, "the worker to put the deletions back", func() bool {
		return a.count(`select count(*) from jobs j join tasks t on t.id = (j.payload->>'task_id')::uuid where t.action = 'delete' and j.status = 'queued' and j.attempts = 0 and j.run_at > now() + interval '2 seconds'`) ==
			a.count(`select count(*) from tasks where action = 'delete' and status = 'pending'`)
	})
	if n := a.count(`select count(*) from tasks where action = 'delete' and (started_at is not null or status not in ('pending', 'kept'))`); n != 0 {
		t.Fatalf("%d deletions began while they were paused", n)
	}
	// It has not begun, so it can still be cancelled.
	a.admin.ok("POST", "/requests/"+id+"/approve/cancel", nil)
	a.approveAll(id)
	a.admin.ok("DELETE", "/deletions/pause", nil)
	eventually(t, "the deletion", func() bool { return find(a.request(id), "Shop database", "delete", 1).Status == "done" })
	if n := a.count(`select count(*) from evidence where type in ('deletions.paused', 'deletions.resumed')`); n != 2 {
		t.Fatalf("%d entries", n)
	}
}

func TestSuggestionsReachTablesFurtherAway(t *testing.T) {
	a := start(t, nil).connect()
	a.exec(`create table parcels (id serial primary key, order_id int references orders, weight int);
		create table signatures (id serial primary key, parcel_id int references parcels, signed_email text)`)
	a.exec(`insert into parcels (order_id, weight) select id, 5 from orders`)
	a.exec(`insert into signatures (parcel_id, signed_email) select id, 'neighbour@example.com' from parcels`)
	if s := a.suggested("signatures.signed_email"); s["link_column"] != "parcel_id" {
		t.Fatal(s)
	}
	var all, hers int
	must(t, a.shop.QueryRow(t.Context(), `select count(*), count(*) filter (where o.customer_id = (select id from customers where email = 'asha@example.com')) from parcels p join orders o on o.id = p.order_id`).Scan(&all, &hers))
	a.admin.ok("POST", "/systems/"+a.sys["Shop database"]+"/fields", map[string]any{"field": "signatures.signed_email", "handling": "empty", "link_column": "parcel_id"})
	a.deleteFromShop(a.open("erasure", "asha@example.com", nil))
	var left int
	must(t, a.shop.QueryRow(t.Context(), `select count(signed_email) from signatures`).Scan(&left))
	if hers == 0 || left != all-hers {
		t.Fatalf("%d of %d signatures left, %d were hers", left, all, hers)
	}
}
