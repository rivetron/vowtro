package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func onServer(t *testing.T, name string) string {
	t.Helper()
	dsn := os.Getenv(name)
	if dsn == "" {
		t.Skip("set " + name)
	}
	return dsn
}

// A large table must be searched through an index, for every type a link can have.
func TestPostgresUsesIndexes(t *testing.T) {
	dsn, ctx := onServer(t, "VOWTRO_TEST_POSTGRES"), context.Background()
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	run := func(sql string) {
		t.Helper()
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	run(`drop schema if exists indexes cascade; create schema indexes;
		create table indexes.people (id bigint primary key, code uuid not null, ref varchar(20) not null, email text not null);
		insert into indexes.people select n, md5(n::text)::uuid, 'r' || n, 'P' || n || '@Shop.example ' from generate_series(1, 12000) n;
		create table indexes.orders (id bigint primary key, person int, code uuid, ref varchar(20));
		insert into indexes.orders select n, n, md5(n::text)::uuid, 'r' || n from generate_series(1, 12000) n;
		create table indexes.few (person text); insert into indexes.few values ('7'), ('07');
		analyze indexes.people; analyze indexes.orders; analyze indexes.few`)
	defer run("drop schema indexes cascade")

	connect := func(identity, match, key, link string) *postgres {
		t.Helper()
		config := map[string]any{"dsn": dsn, "table": "indexes.people", "match_column": match, "key_column": key, "action": "delete",
			"related": []any{map[string]any{"table": "indexes.orders", "column": link, "action": "delete"},
				map[string]any{"table": "indexes.few", "column": "person", "action": "delete"}}}
		raw, _ := json.Marshal(config)
		c, err := Open("postgres", raw, Options{Identity: identity, AllowPrivateNetworks: true})
		if err != nil {
			t.Fatal(err)
		}
		return c.(*postgres)
	}
	for _, tc := range []struct{ key, link string }{{"id", "person"}, {"code", "code"}, {"ref", "ref"}} {
		c := connect("email", "email", tc.key, tc.link)
		advice, err := c.Advice(ctx)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{`create index concurrently on "indexes"."orders" ("` + tc.link + `");`, `create index concurrently on "indexes"."people" (lower(trim("email"::text)));`}
		if !slices.Equal(advice, want) {
			t.Fatalf("%s: %q", tc.key, advice)
		}
		for _, sql := range advice {
			run(strings.Replace(sql, "concurrently ", "", 1))
		}
		if advice, err = c.Advice(ctx); err != nil || len(advice) != 0 {
			t.Fatalf("%s, with the indexes: %q %v", tc.key, advice, err)
		}
		run(`drop index if exists indexes.people_lower_idx, indexes.orders_` + tc.link + `_idx`)
	}
	// Someone's own number is its own index, and text such as 07 is not that number.
	c := connect("external_id", "id", "id", "person")
	if advice, err := c.Advice(ctx); err != nil || len(advice) != 1 || !strings.Contains(advice[0], "orders") {
		t.Fatalf("%q %v", advice, err)
	}
	for id, want := range map[string]int{"07": 0, "x": 0, "7": 3} {
		if n, err := c.Delete(ctx, Call{Subject: Subject{ExternalID: id}}); err != nil || n != want {
			t.Errorf("%s: %d %v", id, n, err)
		}
	}
	var left int
	if err := db.QueryRow(ctx, "select count(*) from indexes.few").Scan(&left); err != nil || left != 1 {
		t.Errorf("%d left, %v", left, err)
	}
}

// A login that may only read can find people and copy their data, and passes the test of a system where people delete.
func TestReadOnlyLogin(t *testing.T) {
	dsn, ctx := onServer(t, "VOWTRO_TEST_POSTGRES"), context.Background()
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	if _, err := db.Exec(ctx, `drop table if exists look_people; drop role if exists looker; create role looker login password 'look';
		create table look_people (id int primary key, email text); insert into look_people values (1, 'asha@example.com'); grant select on look_people to looker`); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(ctx, "drop table look_people; drop role looker")
	cfg, _ := pgx.ParseConfig(dsn)
	raw := json.RawMessage(fmt.Sprintf(`{"dsn":"postgres://looker:look@%s:%d/%s","table":"look_people","match_column":"email","key_column":"id","action":"delete"}`, cfg.Host, cfg.Port, cfg.Database))
	who := Call{Subject: Subject{Email: "asha@example.com"}}
	for _, look := range []bool{true, false} {
		c, err := Open("postgres", raw, Options{Identity: "email", AllowPrivateNetworks: true, LookOnly: look})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Test(ctx); (err == nil) != look {
			t.Errorf("look only %v: %v", look, err)
		}
		if n, err := c.Find(ctx, who); n != 1 || err != nil {
			t.Error(n, err)
		}
		if rows, err := c.(Reader).Read(ctx, who); len(rows) != 1 || err != nil {
			t.Error(rows, err)
		}
	}
}

func TestMySQLUsesIndexes(t *testing.T) {
	s := &sqlStore{d: &mysqlDialect}
	hexed := func(v string) string { return fmt.Sprintf("%X", v) }
	for _, tc := range []struct{ kind, key, want string }{
		{"int", hexed("42"), "`c` in (42)"},
		{"int", hexed("042"), "hex(cast(`c` as binary)) in (?)"},
		{"int", hexed("1) or (1=1"), "hex(cast(`c` as binary)) in (?)"},
		{"varchar", hexed("a-1"), "`c` in (?) and hex(cast(`c` as binary)) in (?)"},
		{"varchar", hexed("é"), "hex(cast(`c` as binary)) in (?)"},
		{"binary", hexed("a-1"), "hex(cast(`c` as binary)) in (?)"},
	} {
		if got := s.where(&statement{d: s.d}, where{column: "c", values: []string{tc.key}, kind: tc.kind}); got != tc.want {
			t.Errorf("%s: %s", tc.kind, got)
		}
	}
}

func TestMongoUsesIndexes(t *testing.T) {
	dsn, ctx := onServer(t, "VOWTRO_TEST_MONGODB"), context.Background()
	client, db, err := network{allowPrivate: true}.mongo(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	orders := db.Collection("indexed_orders")
	orders.Drop(ctx)
	defer orders.Drop(ctx)
	id := bson.NewObjectID()
	docs := []any{bson.M{"who": id}, bson.M{"who": id.Hex()}, bson.M{"who": 7}, bson.M{"who": "7"}, bson.M{"who": 7.0}, bson.M{"who": bson.A{"cus_1", "x"}}, bson.M{"who": "07"}, bson.M{"who": true}}
	if _, err := orders.InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]int64{id.Hex(): 2, "7": 3, "cus_1": 1, "07": 1, "true": 1} {
		slow, err := orders.CountDocuments(ctx, holds("who", textOf, []string{key}))
		if err != nil {
			t.Fatal(err)
		}
		if n, err := orders.CountDocuments(ctx, theirs("who", []string{key}), options.Count()); err != nil || n != want || n != slow {
			t.Errorf("%s: %d, %d without an index, %v", key, n, slow, err)
		}
	}
}
