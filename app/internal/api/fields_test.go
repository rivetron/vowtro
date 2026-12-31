package api

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/demo"
)

func (a *app) exec(sql string, args ...any) {
	a.t.Helper()
	_, err := a.shop.Exec(context.Background(), sql, args...)
	must(a.t, err)
}

func (a *app) proposal(id string) core.Proposal {
	a.t.Helper()
	for _, p := range a.waitStatus(id, "awaiting_approval").Proposal {
		if p.System == "Shop database" {
			return p
		}
	}
	a.t.Fatal("the shop is not in the proposal")
	return core.Proposal{}
}

func (a *app) deleteFromShop(id string) core.RequestDetail {
	a.t.Helper()
	a.approveAll(id)
	var d core.RequestDetail
	eventually(a.t, "deletion from the shop", func() bool {
		d = a.request(id)
		return find(d, "Shop database", "delete", 1).Status == "done"
	})
	return d
}

func (a *app) suggested(field string) map[string]any {
	a.t.Helper()
	var found map[string]any
	a.admin.ok("POST", "/suggestions/scan", nil)
	eventually(a.t, field+" to be suggested", func() bool {
		for _, s := range a.admin.list("/suggestions") {
			if s["field"] == field {
				found = s
			}
		}
		return found != nil
	})
	return found
}

func TestNewColumnIsFlaggedAnsweredAndHandled(t *testing.T) {
	a := start(t, nil).connect()
	ctx := context.Background()
	must(t, demo.AddShopColumn(ctx, a.shop))
	shop := "/systems/" + a.sys["Shop database"]
	if s := a.suggested("orders.gift_phone"); s["table"] != "clear" || s["handling"] != "" {
		t.Fatal(s)
	}

	// Until someone answers, whoever approves is told, and the evidence says so.
	first := a.open("erasure", "asha@example.com", nil)
	if p := a.proposal(first); !slices.Contains(p.Uncovered, "orders.gift_phone") || slices.Contains(p.Uncovered, "customers.phone") {
		t.Fatalf("a new column is missing from the warning, or a deleted row's is in it: %v", p.Uncovered)
	}
	d := a.deleteFromShop(first)
	warned := slices.ContainsFunc(d.Evidence, func(e core.Evidence) bool {
		return e.Type == "fields.uncovered" && strings.Contains(string(mustJSON(t, e.Data)), "orders.gift_phone")
	})
	if done := find(d, "Shop database", "delete", 1); !warned || !strings.Contains(done.Detail, "Not covered: orders.gift_phone.") {
		t.Fatalf("the gap is not in the evidence: %v, %q", warned, done.Detail)
	}
	var left int
	must(t, a.shop.QueryRow(ctx, `select count(*) from orders where customer_id is null and gift_phone like '+91%'`).Scan(&left))
	if left != 2 {
		t.Fatalf("%d numbers left, so the warning was wrong", left)
	}

	answer := func(field, handling string, more ...string) map[string]any {
		in := map[string]any{"field": field, "handling": handling}
		for i := 0; i < len(more); i += 2 {
			in[more[i]] = more[i+1]
		}
		return in
	}
	a.admin.refused(400, "rows in orders are kept", "POST", shop+"/fields", answer("orders.gift_phone", "delete"))
	a.admin.refused(400, "say why", "POST", shop+"/fields", answer("orders.gift_phone", "keep"))
	a.admin.refused(400, "handling must be", "POST", shop+"/fields", answer("orders.gift_phone", "shred"))
	a.admin.refused(400, "goes with them", "POST", shop+"/fields", answer("customers.phone", "mask"))
	a.admin.refused(400, "not text", "POST", shop+"/fields", answer("orders.total_rupees", "mask"))
	a.admin.refused(400, "mask it instead", "POST", shop+"/fields", answer("orders.total_rupees", "empty"))
	a.admin.refused(400, "no column", "POST", shop+"/fields", answer("orders.gift_phne", "mask"))
	a.admin.refused(400, "table.column", "POST", shop+"/fields", answer("gift phone", "mask"))
	a.admin.refused(400, "decides for itself", "POST", "/systems/"+a.sys["Email tool"]+"/fields", answer("a.b", "mask"))
	a.signedIn("approver").refused(403, "", "POST", shop+"/fields", answer("orders.gift_phone", "mask"))

	a.admin.ok("POST", shop+"/fields", answer("orders.gift_phone", "keep", "reason", "Couriers ask for it"))
	second := a.open("erasure", "kabir@example.com", nil)
	if p := a.proposal(second); len(p.Uncovered) != 0 || len(p.Kept) != 1 || p.Kept[0].Reason != "Couriers ask for it" {
		t.Fatalf("%+v", p)
	}
	// A changed mind applies to requests that are already open.
	a.admin.ok("POST", shop+"/fields", answer("orders.gift_phone", "mask"))
	if p := a.proposal(second); len(p.Uncovered)+len(p.Kept) != 0 {
		t.Fatalf("%+v", p)
	}
	d = a.deleteFromShop(second)
	if done := find(d, "Shop database", "delete", 1); !strings.Contains(done.Detail, "masked: gift_phone") {
		t.Fatal(done.Detail)
	}
	must(t, a.shop.QueryRow(ctx, `select count(distinct gift_phone) from orders where gift_phone ~ '^masked-[0-9a-f]{32}$'`).Scan(&left))
	if left != 2 {
		t.Fatalf("%d masked numbers", left)
	}
	must(t, a.shop.QueryRow(ctx, `select count(*) from orders where customer_id is not null and gift_phone like '+91%'`).Scan(&left))
	if left != 6 {
		t.Fatalf("other people's orders changed: %d of 6 left", left)
	}
	for _, s := range a.admin.list("/systems") {
		if s["name"] == "Shop database" && !strings.Contains(string(mustJSON(t, s["fields"])), `{"field":"orders.gift_phone","handling":"mask","reason":"","table":"clear"}`) {
			t.Fatal(s["fields"])
		}
	}
}

func TestNewTableGetsARule(t *testing.T) {
	a := start(t, nil).connect()
	shop := "/systems/" + a.sys["Shop database"]
	a.exec(`create table feedback (id int primary key, buyer int references customers on delete set null, reply_email text not null, stars int)`)
	a.exec(`insert into feedback select id, id, email, 5 from customers`)
	s := a.suggested("feedback.reply_email")
	if s["table"] != "" || s["link_column"] != "buyer" {
		t.Fatal(s)
	}
	in := map[string]any{"field": "feedback.reply_email", "handling": "empty"}
	a.admin.refused(400, "which column in feedback", "POST", shop+"/fields", in)
	in["link_column"] = "buyer"
	a.admin.refused(400, "mask it instead", "POST", shop+"/fields", in)
	in["handling"] = "delete"
	a.admin.ok("POST", shop+"/fields", in)
	a.deleteFromShop(a.open("erasure", "asha@example.com", nil))
	var left int
	must(t, a.shop.QueryRow(context.Background(), `select count(*) from feedback`).Scan(&left))
	if left != 4 {
		t.Fatalf("%d of 4 replies left", left)
	}
}

// Fields accepted before this question existed have no answer, so they still count as a gap.
func TestFieldsOnTheMapWithoutARuleAreGaps(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.Workers = 2 }).connect()
	must(t, demo.AddShopColumn(context.Background(), a.shop))
	_, err := a.db.Exec(context.Background(), `update systems set data_fields = data_fields || '{orders.gift_phone}' where name = 'Shop database'`)
	must(t, err)
	if o := a.admin.ok("GET", "/overview", nil); o["fields_not_covered"] != 1.0 {
		t.Fatal(o)
	}
	if p := a.proposal(a.open("erasure", "asha@example.com", nil)); !slices.Equal(p.Uncovered, []string{"orders.gift_phone"}) {
		t.Fatal(p.Uncovered)
	}
}

func TestMasking(t *testing.T) {
	t.Parallel()
	db, url := newDatabase(t)
	ctx := context.Background()
	_, err := db.Exec(ctx, `create domain tag as varchar(9);
		create table people (id int primary key, email text not null unique, code varchar(10) not null unique, nick tag, born date, note text not null);
		insert into people values (1, 'a@x.test', 'aaaa', 'al', '2000-01-01', 'n'), (2, 'b@x.test', 'bbbb', 'bo', '2000-01-02', 'n');
		create role masker login password 'm';
		grant select, update on people to masker;
		create table secret (id int, person int, phone text)`)
	must(t, err)
	t.Cleanup(func() { db.Exec(ctx, `drop owned by masker; drop role masker`) })
	open := func(dsn, rules string) connector.Connector {
		c, err := connector.Open("postgres", json.RawMessage(`{"dsn":"`+dsn+`","table":"people","match_column":"email","key_column":"id",`+rules+`}`),
			connector.Options{Identity: "email", AllowPrivateNetworks: true})
		must(t, err)
		return c
	}
	for rules, want := range map[string]string{
		`"action":"clear","mask_columns":["email","born"]`:                              "not text",
		`"action":"clear","mask_columns":["email"],"clear_columns":["note"]`:            "always have a value",
		`"action":"clear","mask_columns":["email","gone"]`:                              "no column gone",
		`"action":"delete","related":[{"table":"nope","column":"x","action":"delete"}]`: "nope",
	} {
		if err := open(url, rules).Test(ctx); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", rules, err, want)
		}
	}
	// A user without enough rights is noticed by the test, and still told about tables it cannot open.
	limited := regexp.MustCompile(`//[^@]+@`).ReplaceAllString(url, "//masker:m@")
	c := open(limited, `"action":"delete"`)
	if err := c.Test(ctx); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatal("missing rights were not noticed", err)
	}
	fields, err := c.(connector.Describer).Fields(ctx)
	must(t, err)
	if !slices.Contains(fields, connector.Field{Name: "secret.phone"}) {
		t.Fatal(fields)
	}

	c = open(limited, `"action":"clear","mask_columns":["email","code","nick"],"clear_columns":["born"]`)
	must(t, c.Test(ctx))
	for _, who := range []string{"a@x.test", "b@x.test"} {
		call := connector.Call{Subject: connector.Subject{Email: who}}
		if n, err := c.Delete(ctx, call); n != 1 || err != nil {
			t.Fatal(n, err)
		}
		if n, err := c.Find(ctx, call); n != 0 || err != nil {
			t.Fatal("still found", n, err)
		}
	}
	var masked int
	must(t, db.QueryRow(ctx, `select count(*) from people where email like 'masked-%' and code like 'masked-%' and nick like 'masked-%' and born is null`).Scan(&masked))
	if masked != 2 {
		t.Fatal(masked)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	must(t, err)
	return b
}
