package api

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/demo"
)

// service starts one of the pretend company's small services with its own database.
func (a *app) service(i int) (*pgxpool.Pool, string) {
	a.t.Helper()
	db, url := newDatabase(a.t)
	must(a.t, demo.Services[i].Fill(context.Background(), db))
	_, name := connector.Place(url)
	return db, name
}

func (a *app) look(in map[string]any) []core.FoundDatabase {
	a.t.Helper()
	status, b := a.admin.raw("POST", "/api/v1/databases/look", in)
	if status != 200 {
		a.t.Fatalf("%d %s", status, b)
	}
	var out []core.FoundDatabase
	must(a.t, json.Unmarshal(b, &out))
	return out
}

// Each service has its own database and knows people only by the shop's customer ID.
func TestManyDatabasesAndOnePerson(t *testing.T) {
	a := start(t, nil).connect()
	ctx := context.Background()
	payments, paymentsName := a.service(0)
	delivery, deliveryName := a.service(1)

	var read connector.Column
	for _, f := range a.look(map[string]any{"system_id": a.sys["Shop database"]}) {
		switch f.Name {
		case paymentsName:
			read.Name = f.Match
			if f.Table != "payments" || f.Identity != "external_id" || f.System != "" || !slices.Contains(f.Fields, "refunds.bank_account_no") {
				t.Fatalf("%+v", f)
			}
		case "template1":
			t.Fatal("a server's own database was listed")
		}
	}
	if read.Name != "customer_id" {
		t.Fatal("payments was not found on the shop's server")
	}
	add := func(database, name string) map[string]any {
		s := a.admin.ok("POST", "/databases", map[string]any{"system_id": a.sys["Shop database"], "database": database, "name": name, "area": "Shop", "purposes": []string{"orders"}})
		if s["health"] != "ok" || s["allow_delete"] != false || s["database"] != database || s["area"] != "Shop" {
			t.Fatal(s)
		}
		return s
	}
	for database, name := range map[string]string{paymentsName: "Payments", deliveryName: "Delivery"} {
		s := add(database, name)
		if strings.Contains(string(mustJSON(t, s)), "postgres://") {
			t.Fatal("the address got out")
		}
		for _, f := range s["fields"].([]any) {
			if f.(map[string]any)["handling"] == "" {
				t.Fatalf("a proposed rule misses %v", f)
			}
		}
		cfg := a.admin.ok("GET", "/systems/"+s["id"].(string)+"/config", nil)
		a.admin.ok("PUT", "/systems/"+s["id"].(string), map[string]any{"name": name, "kind": "postgres", "area": "Shop", "identity": "external_id",
			"allow_delete": true, "data_fields": s["data_fields"], "purposes": []string{"orders"}, "config": cfg})
	}

	// The request has only an email address. The shop gives the ID, and the others are searched with it.
	id := a.open("erasure", "asha@example.com", nil)
	d := a.waitStatus(id, "awaiting_approval")
	for name, want := range map[string]int{"Payments": 12, "Delivery": 1} {
		if got := find(d, name, "preview", 1).Found; got == nil || *got != want {
			t.Fatalf("%s: %+v", name, find(d, name, "preview", 1))
		}
	}
	if d.Subject.ExternalID != "1" {
		t.Fatal(d.Subject)
	}
	n := 0
	for _, e := range d.Evidence {
		if e.Type == "person.identified" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the ID was recorded %d times", n)
	}
	a.approveAll(id)
	eventually(t, "both services to delete", func() bool {
		d = a.request(id)
		return find(d, "Payments", "delete", 1).Status == "done" && find(d, "Delivery", "delete", 1).Status == "done"
	})
	var rows, linked, others int
	must(t, payments.QueryRow(ctx, `select count(*), count(*) filter (where customer_id = 1), count(card_holder) from payments`).Scan(&rows, &linked, &others))
	if rows != 60 || linked != 0 || others != 48 {
		t.Fatalf("payments: %d rows, %d still linked, %d with a name", rows, linked, others)
	}
	must(t, payments.QueryRow(ctx, `select count(bank_account_no) from refunds`).Scan(&others))
	if others != 4 {
		t.Fatalf("%d bank accounts left, want 4", others)
	}
	must(t, delivery.QueryRow(ctx, `select count(*), count(*) filter (where customer_id = 1) from shipments`).Scan(&rows, &linked))
	if rows != 4 || linked != 0 {
		t.Fatalf("delivery: %d rows, %d of the person", rows, linked)
	}
}

func TestNoOwnIDMeansAPersonLooks(t *testing.T) {
	a := start(t, nil).connect()
	_, name := a.service(0)
	in := map[string]any{"address": a.shopU, "database": name, "name": "Payments", "purposes": []string{"orders"}}
	a.admin.ok("POST", "/databases", in)
	ask := func(email, want string) {
		t.Helper()
		if p := find(a.waitStatus(a.open("erasure", email, nil), "awaiting_approval"), "Payments", "preview", 1); p.Status != want {
			t.Fatalf("%s: %+v", email, p)
		}
	}
	// Two IDs for one address could be two people. Guessing would delete the wrong one.
	a.exec(`insert into customers (id, email) values (90, 'asha@example.com')`)
	ask("asha@example.com", "needs_person")
	ask("kabir@example.com", "done")
	ask("stranger@example.com", "needs_person")
}

// blind adds a database that only knows people by an ID, and that Vowtro may delete from.
func (a *app) blind(name string, i int) {
	a.t.Helper()
	_, database := a.service(i)
	s := a.admin.ok("POST", "/databases", map[string]any{"address": a.shopU, "database": database, "name": name, "purposes": []string{"orders"}})
	cfg := a.admin.ok("GET", "/systems/"+s["id"].(string)+"/config", nil)
	a.admin.ok("PUT", "/systems/"+s["id"].(string), map[string]any{"name": name, "kind": "postgres", "identity": "external_id",
		"allow_delete": true, "data_fields": s["data_fields"], "purposes": []string{"orders"}, "config": cfg})
}

func TestNobodyFoundIsSaidOnce(t *testing.T) {
	in, withMail := newInbox(t)
	a := start(t, nil, withMail).connect()
	a.blind("Payments", 0)
	id, _ := a.sent("erasure", map[string]any{"subject": map[string]any{"email": "stranger@example.com"}})
	a.admin.ok("POST", "/requests/"+id+"/verify", map[string]any{"note": "Called them back"})
	a.approveAll(id)
	confirm := func(system string, body map[string]any) {
		t.Helper()
		eventually(t, "the step in "+system, func() bool { return find(a.request(id), system, "delete", 1).Status == "needs_person" })
		a.admin.ok("POST", "/tasks/"+find(a.request(id), system, "delete", 1).ID+"/confirm", body)
	}
	confirm("Payments", map[string]any{"note": "Searched by email, no account", "nothing": true})
	confirm("Accounts", map[string]any{"note": "Searched the ledger", "nothing": true})

	// Nobody is asked to look a second time, because there is still nothing to look with.
	d := a.waitStatus(id, "completed")
	for _, task := range d.Tasks {
		if task.Action == "recheck" {
			t.Fatalf("asked again: %+v", task)
		}
	}
	if d.Outcome != "Nothing was found about this person" {
		t.Fatal(d.Outcome)
	}
	if n := a.count(`select count(*) from evidence where request_id = $1 and (type = 'recheck.skipped' and summary like '%: Payments' or summary like 'Payments: % looked and found nothing')`, id); n != 2 {
		t.Fatalf("%d entries say why", n)
	}
	eventually(t, "the last email", func() bool { return len(in.to("stranger@example.com")) == 2 })
	if last := in.to("stranger@example.com")[1]; !strings.Contains(last.body, "found no data about you") {
		t.Fatal(last.body)
	}
}

func TestNothingIsOnlySaidWhenItIsTrue(t *testing.T) {
	in, withMail := newInbox(t)
	a := start(t, nil, withMail).connect()
	a.blind("Payments", 0)
	a.lookOnly()
	id, _ := a.sent("erasure", map[string]any{"subject": map[string]any{"email": "asha@example.com"}})
	a.admin.ok("POST", "/requests/"+id+"/verify", map[string]any{"note": "Called them back"})
	a.approveAll(id)
	eventually(t, "the steps for the team", func() bool {
		return find(a.request(id), "Shop database", "delete", 1).Status == "needs_person" && find(a.request(id), "Accounts", "delete", 1).Status == "needs_person"
	})
	d := a.request(id)
	// Vowtro saw a record there itself.
	a.admin.refused(409, "Vowtro found 1 record in Shop database", "POST", "/tasks/"+find(d, "Shop database", "delete", 1).ID+"/confirm",
		map[string]any{"note": "Searched by email", "nothing": true})
	_, err := a.shop.Exec(t.Context(), `update orders set customer_id = null, delivery_address = null where customer_id = 1; delete from customers where id = 1`)
	must(t, err)
	a.admin.ok("POST", "/tasks/"+find(d, "Shop database", "delete", 1).ID+"/confirm", map[string]any{"note": "Deleted in the shop"})
	a.admin.ok("POST", "/tasks/"+find(d, "Accounts", "delete", 1).ID+"/confirm", map[string]any{"note": "Searched the ledger", "nothing": true})
	d = a.waitStatus(id, "completed")
	// The shop gave their ID, so Payments was looked at again without anyone's help.
	if r := find(d, "Payments", "recheck", 1); r.Status != "done" || r.Found == nil || *r.Found != 0 {
		t.Fatalf("%+v", r)
	}
	if !strings.HasPrefix(d.Outcome, "Deleted from ") || !strings.Contains(d.Outcome, "still gone at the last check") {
		t.Fatal(d.Outcome)
	}
	eventually(t, "the last email", func() bool { return len(in.to("asha@example.com")) == 2 })
	if last := in.to("asha@example.com")[1]; strings.Contains(last.body, "found no data") {
		t.Fatal(last.body)
	}
}

func TestDatabaseOffTheMapIsFlagged(t *testing.T) {
	a := start(t, nil).connect()
	_, name := a.service(2)
	s := a.suggested(name)
	if s["kind"] != "database" || s["system"] != "Shop database" {
		t.Fatal(s)
	}
	_, shop := connector.Place(a.shopU)
	for _, s := range a.admin.list("/suggestions") {
		if s["field"] == shop {
			t.Fatal("a database on the map was flagged")
		}
	}
	if o := a.admin.ok("GET", "/overview", nil); o["databases_not_on_map"].(float64) < 1 {
		t.Fatal(o)
	}
	a.admin.ok("POST", "/databases", map[string]any{"system_id": a.sys["Shop database"], "database": name, "name": "Reviews"})
	if slices.ContainsFunc(a.admin.list("/suggestions"), func(s map[string]any) bool { return s["field"] == name }) {
		t.Fatal("still flagged after it was added")
	}
	a.admin.refused(400, "postgres://", "POST", "/databases/look", map[string]any{"address": "host=localhost user=x"})
	a.admin.refused(400, "is not a database", "POST", "/databases/look", map[string]any{"system_id": a.sys["Email tool"]})
	a.signedIn("approver").refused(403, "", "POST", "/databases/look", map[string]any{"address": a.shopU})
}

// The address goes to a stored server, so nothing in a database's name may change where it points.
func TestDatabaseNamesCannotMoveTheAddress(t *testing.T) {
	for _, name := range []string{"a", "a?host=evil", "x/../y", "@evil:1/z", "a b"} {
		dsn, err := connector.WithDatabase("postgres://u:p@db:5432/shop?sslmode=disable&dbname=old", name)
		must(t, err)
		if server, database := connector.Place(dsn); server != "db:5432" || database != name {
			t.Errorf("%q went to %s %q", name, server, database)
		}
	}
}

func TestByHandSystemsCanBeConnectedLater(t *testing.T) {
	a := start(t, nil).connect()
	in := map[string]any{"name": "Chat", "kind": "manual", "identity": "email"}
	path := "/systems/" + a.admin.ok("POST", "/systems", in)["id"].(string)
	in["kind"], in["config"] = "webhook", map[string]any{"url": a.toolsU + "/mailer", "secret": a.tools.WebhookSecret}
	if s := a.admin.ok("PUT", path, in); s["kind"] != "webhook" {
		t.Fatal(s)
	}
	if s := a.admin.ok("POST", path+"/test", nil); s["health"] != "ok" {
		t.Fatal(s)
	}
	in["kind"] = "manual"
	a.admin.refused(400, "kind cannot change", "PUT", path, in)
}

// Small shops often keep everything in the database that the server came with.
func TestTheUsualDatabaseCounts(t *testing.T) {
	a := start(t, nil)
	u, err := url.Parse(a.shopU)
	must(t, err)
	names := func() []string {
		var out []string
		for _, f := range a.look(map[string]any{"address": a.shopU}) {
			out = append(out, f.Name)
		}
		return out
	}
	if slices.Contains(names(), "postgres") {
		t.Fatal("the empty one was listed")
	}
	u.Path = "/postgres"
	db, err := pgxpool.New(t.Context(), u.String())
	must(t, err)
	defer db.Close()
	// Other tests share this server and look at it too, so this is quick and always cleaned up.
	_, err = db.Exec(t.Context(), `create table usual_people (id int primary key, email text)`)
	must(t, err)
	found := names()
	_, err = db.Exec(t.Context(), `drop table usual_people`)
	must(t, err)
	if !slices.Contains(found, "postgres") {
		t.Fatalf("a shop's only database is missing from %v", found)
	}
}
