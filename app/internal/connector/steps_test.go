package connector

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestBeyondAnApproval(t *testing.T) {
	seen := []Part{{"customers", "delete", 1, true}, {"orders", "clear", 200, false}, {"visits", "delete", 3, false}, {"empty", "delete", 0, false}}
	with := func(p Part) []Part { return append(slices.Clone(seen), p) }
	for name, c := range map[string]struct {
		now  []Part
		want bool
	}{
		"the same":               {seen, false},
		"less":                   {seen[:1], false},
		"another person":         {[]Part{{"customers", "delete", 2, true}}, true},
		"a few more visits":      {[]Part{{"visits", "delete", 13, false}}, false},
		"many more visits":       {[]Part{{"visits", "delete", 14, false}}, true},
		"a tenth more orders":    {[]Part{{"orders", "clear", 220, false}}, false},
		"more than a tenth":      {[]Part{{"orders", "clear", 221, false}}, true},
		"rows go that stayed":    {[]Part{{"orders", "delete", 1, false}}, true},
		"a table nobody saw":     {with(Part{"payments", "delete", 1, false}), true},
		"a new table, no rows":   {with(Part{"payments", "delete", 0, false}), false},
		"a table that is a path": {with(Part{"lines", "keep", 900, false}), false},
		"two ways to one table":  {with(Part{"visits", "delete", 11, false}), true},
	} {
		if got := Beyond(seen, c.now); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if !Beyond([]Part{}, seen) {
		t.Error("an approval of nothing allowed a deletion")
	}
}

func TestRelatedTablesNeedAWayToThePerson(t *testing.T) {
	for name, c := range map[string]struct{ related, problem string }{
		"no such table": {`{"table":"lines","column":"order_id","action":"delete","via":"orders","key":"id"}`, "add orders too"},
		"no column":     {`{"table":"lines","column":"order_id","action":"delete","via":"people"}`, "needs both"},
		"itself":        {`{"table":"lines","column":"parent","action":"delete","via":"lines","key":"id"}`, "itself"},
		"a circle":      {`{"table":"a","column":"b_id","action":"delete","via":"b","key":"id"},{"table":"b","column":"a_id","action":"keep","via":"a","key":"id"}`, "circle"},
		"kept root":     {`{"table":"refunds","column":"payment_id","action":"delete","via":"people","key":"payment_id"}`, ""},
	} {
		_, err := readDatabaseConfig(json.RawMessage(`{"dsn":"postgres://a","table":"people","match_column":"email","key_column":"id","action":"delete","related":[` + c.related + `]}`))
		if c.problem == "" && err != nil || c.problem != "" && (err == nil || !strings.Contains(err.Error(), c.problem)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFieldsLeadThroughOtherTables(t *testing.T) {
	columns := []Column{{Table: "customers", Name: "id"}, {Table: "gifts", Name: "line_id", To: "lines.id"}, {Table: "gifts", Name: "to_phone"},
		{Table: "lines", Name: "order_id", To: "orders.id"}, {Table: "orders", Name: "customer_id", To: "customers.id"}, {Table: "stock", Name: "email"}}
	fields := fieldsOf(columns, databaseConfig{rule: rule{Table: "customers"}, KeyColumn: "id"})
	if f := fields[2]; f != (Field{"gifts.to_phone", "line_id", "lines.id"}) || fields[4].Link != "customer_id" || fields[4].To != "" || fields[5].Link != "" {
		t.Fatalf("%+v", fields)
	}
	r := &Rules{cfg: databaseConfig{rule: rule{Table: "customers", Action: "delete"}, KeyColumn: "id"}}
	r.Reach(fields, "lines")
	if err := r.Set("gifts.to_phone", HandleEmpty, "line_id", "lines.id"); err != nil {
		t.Fatal(err)
	}
	if err := r.cfg.checkRelated(); err != nil || len(r.cfg.Related) != 3 || r.Handling("gifts.to_phone") != HandleEmpty || r.Table("lines.note") != "" {
		t.Fatalf("%+v: %v", r.cfg.Related, err)
	}
	// A table on the way that gets a rule of its own keeps its place.
	if err := r.Set("orders.note", HandleMask, "customer_id", ""); err != nil {
		t.Fatal(err)
	}
	if len(r.cfg.Related) != 3 || r.Handling("orders.note") != HandleMask {
		t.Fatalf("%+v", r.cfg.Related)
	}
	if err := r.Set("orders.note", HandleKeep, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := r.cfg.checkRelated(); err != nil || len(r.cfg.Related) != 3 {
		t.Fatalf("a table on the way was lost: %+v: %v", r.cfg.Related, err)
	}
}

// A gift belongs to a person through the line of an order.
var deepRules = []map[string]any{
	{"table": "vd_gifts", "column": "line_id", "action": "delete", "via": "vd_lines", "key": "id"},
	{"table": "vd_orders", "column": "customer_id", "action": "clear", "clear_columns": []string{"address"}},
	{"table": "vd_lines", "column": "order_id", "action": "keep", "via": "vd_orders", "key": "id"},
}

func TestDeepRelations(t *testing.T) {
	for id, c := range sqlCases {
		if c.noDelete {
			continue
		}
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			dsn, ctx := testAddress(t, id), t.Context()
			opts := Options{Identity: "email", AllowPrivateNetworks: true, Bridge: Bridge{URL: os.Getenv("VOWTRO_TEST_BRIDGE"), Token: "test-bridge-token"}}
			run := seeder(t, ctx, id, dsn, opts)
			tables := []string{"vd_gifts", "vd_lines", "vd_orders", "vd_people"}
			clean := func() {
				for _, table := range tables {
					run("drop table "+table, true)
				}
			}
			clean()
			defer clean()
			number := plainNumber(c.number)
			run("create table vd_people (id "+c.number+", email "+c.text+")"+c.end, false)
			run("create table vd_orders (id "+c.number+", customer_id "+number+", address "+c.text+")"+c.end, false)
			run("create table vd_lines (id "+c.number+", order_id "+number+", item "+c.text+")"+c.end, false)
			run("create table vd_gifts (id "+c.number+", line_id "+number+", to_name "+c.text+")"+c.end, false)
			for _, row := range []string{"vd_people (id, email) values (1, 'asha@example.com')", "vd_people (id, email) values (2, 'jose@example.com')",
				"vd_orders (id, customer_id, address) values (10, 1, 'Pune')", "vd_orders (id, customer_id, address) values (11, 1, 'Mumbai')", "vd_orders (id, customer_id, address) values (12, 2, 'Madrid')",
				"vd_lines (id, order_id, item) values (20, 10, 'tea')", "vd_lines (id, order_id, item) values (21, 11, 'cup')", "vd_lines (id, order_id, item) values (22, 12, 'pot')",
				"vd_gifts (id, line_id, to_name) values (30, 20, 'Ravi')", "vd_gifts (id, line_id, to_name) values (31, 21, 'Meera')", "vd_gifts (id, line_id, to_name) values (32, 22, 'Lucia')"} {
				run("insert into "+row, false)
			}
			name := func(s string) string {
				if c.upper {
					return strings.ToUpper(s)
				}
				return s
			}
			rules := make([]map[string]any, len(deepRules))
			for i, r := range deepRules {
				rules[i] = maps.Clone(r)
				for k, v := range r {
					if s, ok := v.(string); ok && k != "action" {
						rules[i][k] = name(s)
					}
				}
			}
			rules[1]["clear_columns"] = []string{name("address")}
			raw, err := json.Marshal(map[string]any{"dsn": dsn, "table": name("vd_people"), "match_column": name("email"), "key_column": name("id"), "action": "delete", "related": rules})
			if err != nil {
				t.Fatal(err)
			}
			conn, err := Open(id, raw, opts)
			if err != nil {
				t.Fatal(err)
			}
			live(t, ctx, conn, name)
			if left := dump(t, ctx, id, dsn, opts, name("vd_gifts")); strings.Contains(left, "Ravi") || strings.Contains(left, "Meera") || !strings.Contains(left, "Lucia") {
				t.Errorf("gifts after deleting: %s", left)
			}
			if left := dump(t, ctx, id, dsn, opts, name("vd_lines")); !strings.Contains(left, "tea") {
				t.Errorf("a table that only leads to others changed: %s", left)
			}
		})
	}
}

// live takes one person through a plan, a copy, a refused deletion and a real one.
func live(t *testing.T, ctx context.Context, conn Connector, name func(string) string) {
	t.Helper()
	asha := Call{ID: "1", Subject: Subject{Email: "asha@example.com"}}
	if err := conn.Test(ctx); err != nil {
		t.Fatal(err)
	}
	plan, err := conn.(Planner).Plan(ctx, asha)
	want := []Part{{name("vd_people"), "delete", 1, true}, {name("vd_orders"), "clear", 2, false}, {name("vd_lines"), "keep", 2, false}, {name("vd_gifts"), "delete", 2, false}}
	if err != nil || !slices.Equal(plan, want) {
		t.Fatalf("plan %+v: %v", plan, err)
	}
	copied, err := conn.(Reader).Read(ctx, asha)
	if all, _ := json.Marshal(copied); err != nil || !strings.Contains(string(all), "Meera") || strings.Contains(string(all), "Lucia") {
		t.Fatalf("copied %s: %v", all, err)
	}
	asha.Approved = []Part{plan[0], plan[1]}
	more := new(MoreError)
	if n, err := conn.Delete(ctx, asha); n != 0 || !errors.As(err, &more) || !slices.Equal(more.Parts, want) {
		t.Fatalf("deleted %d rows from a table nobody approved: %v", n, err)
	}
	if again, err := conn.(Planner).Plan(ctx, asha); err != nil || !slices.Equal(again, want) {
		t.Fatalf("a refused deletion changed something: %+v: %v", again, err)
	}
	asha.Approved = plan
	if n, err := conn.Delete(ctx, asha); n != 5 || err != nil {
		t.Fatalf("deleted %d, want 5: %v", n, err)
	}
	if n, err := conn.Delete(ctx, asha); n != 0 || err != nil {
		t.Fatalf("deleted %d again: %v", n, err)
	}
}

func TestDeepRelationsInMongoDB(t *testing.T) {
	dsn, ctx := testAddress(t, "mongodb"), t.Context()
	client, db, err := network{allowPrivate: true}.mongo(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	order := bson.NewObjectID()
	docs := map[string][]any{
		"vd_people": {bson.M{"_id": 1, "email": "asha@example.com"}, bson.M{"_id": 2, "email": "jose@example.com"}},
		// One kind of ID is an object, and the lines keep it as text, which is common.
		"vd_orders": {bson.M{"id": order, "customer_id": 1, "address": "Pune"}, bson.M{"id": "o2", "customer_id": "1", "address": "Mumbai"}, bson.M{"id": "o3", "customer_id": 2, "address": "Madrid"}},
		"vd_lines":  {bson.M{"id": 20, "order_id": order.Hex()}, bson.M{"id": 21, "order_id": "o2"}, bson.M{"id": 22, "order_id": "o3"}},
		"vd_gifts":  {bson.M{"line_id": 20, "to_name": "Ravi"}, bson.M{"line_id": 21, "to_name": "Meera"}, bson.M{"line_id": 22, "to_name": "Lucia"}},
	}
	for table, rows := range docs {
		db.Collection(table).Drop(ctx)
		defer db.Collection(table).Drop(context.WithoutCancel(ctx))
		if _, err := db.Collection(table).InsertMany(ctx, rows); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(map[string]any{"dsn": dsn, "table": "vd_people", "match_column": "email", "key_column": "_id", "action": "delete", "related": deepRules})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := Open("mongodb", raw, Options{Identity: "email", AllowPrivateNetworks: true})
	if err != nil {
		t.Fatal(err)
	}
	live(t, ctx, conn, func(s string) string { return s })
	if n, err := db.Collection("vd_gifts").CountDocuments(ctx, bson.D{}); n != 1 || err != nil {
		t.Errorf("%d gifts left: %v", n, err)
	}
}
