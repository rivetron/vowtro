package connector

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestContentKinds(t *testing.T) {
	for value, want := range map[string]string{
		"asha@example.com": "email", "o'brien+tag@mail.example.co.uk": "email", "asha@okhdfc": "upi", "asha": "", "a@b": "",
		"+91 98765 43210": "phone", "9876543210": "phone", "919876543210": "phone", "09876543210": "phone", "+44 20 7946 0958": "phone",
		"1234567890": "", "2026-12-28": "", "2026-12-28 10:11:12": "", "1798454400": "", "12345": "",
		// 2341 2341 2346 is the made-up number that the Aadhaar authority uses in its own examples.
		"2341 2341 2346": "aadhaar", "234123412347": "",
		"ABCPE1234F": "pan", "ABCDE1234F": "", "27ABCPE1234F1Z5": "gstin",
		"4111 1111 1111 1111": "card", "4111111111111112": "", "5555-5555-5555-4444": "card",
		"GB82 WEST 1234 5698 7654 32": "iban", "GB82WEST12345698765433": "",
		"203.0.113.9": "ip", "2001:db8::1": "ip", "127.0.0.1": "", "1.2.3": "",
		"550e8400-e29b-41d4-a716-446655440000": "",
	} {
		if got := contentKind(value); got != want {
			t.Errorf("%s is %q, want %q", value, got, want)
		}
	}
}

func TestContentNeedsMoreThanAFewValues(t *testing.T) {
	count := func(values ...string) (Content, bool) {
		t := tally{}
		for _, v := range values {
			t.add(v)
		}
		return t.result("a.b")
	}
	if c, ok := count("a@x.test", "b@x.test", "c@x.test", "", "unknown"); !ok || c != (Content{"a.b", "email", false, 3, 4}) {
		t.Errorf("%+v", c)
	}
	if c, ok := count("a@x.test", "b@x.test", "none", "none", "none"); ok {
		t.Errorf("two addresses made a column personal: %+v", c)
	}
	notes := slices.Repeat([]string{"Called, no answer"}, 20)
	if c, ok := count(append(notes, "Write to a@x.test.", "Ring 98765 43210 after six", "Send it to b@x.test please", "ask c@x.test")...); !ok || !c.Inside || c.Kind != "email" || c.Rows != 3 {
		t.Errorf("%+v", c)
	}
}

func TestLookingInsideDatabases(t *testing.T) {
	for _, id := range []string{"postgres", "mysql", "mariadb", "clickhouse", "sqlserver", "oracle", "cockroachdb", "tidb", "rqlite", "turso"} {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			dsn, ctx, c := testAddress(t, id), t.Context(), sqlCases[id]
			opts := Options{Identity: "email", AllowPrivateNetworks: true}
			run := seeder(t, ctx, id, dsn, opts)
			run("drop table vc_things", true)
			defer run("drop table vc_things", true)
			run("create table vc_things (id "+c.number+", ref "+c.text+", note "+c.text+", colour "+c.text+")"+c.end, false)
			for i := range 12 {
				run(fmt.Sprintf("insert into vc_things (id, ref, note, colour) values (%d, 'p%d@example.com', 'Ring 98765 4321%d', 'red')", i+1, i, i%10), false)
			}
			name := func(s string) string {
				if c.upper {
					return strings.ToUpper(s)
				}
				return s
			}
			conn, err := Open(id, []byte(fmt.Sprintf(`{"dsn":%q,"table":"x","match_column":"x","key_column":"x","action":"delete"}`, dsn)), opts)
			if err != nil {
				t.Fatal(err)
			}
			looksRight(t, conn, name("vc_things")+".", name)
		})
	}
}

func looksRight(t *testing.T, conn Connector, table string, name func(string) string) {
	t.Helper()
	all, err := conn.(Inspector).Inspect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Other tests make tables of their own at the same time.
	all = slices.DeleteFunc(all, func(c Content) bool { return !strings.HasPrefix(c.Field, table) })
	want := []Content{{table + name("note"), "phone", true, 12, 12}, {table + name("ref"), "email", false, 12, 12}}
	if !slices.Equal(all, want) {
		t.Fatalf("found %+v", all)
	}
}

func TestLookingInsideMongoDB(t *testing.T) {
	dsn, ctx := testAddress(t, "mongodb"), t.Context()
	client, db, err := network{allowPrivate: true}.mongo(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	coll := db.Collection("vc_things")
	coll.Drop(ctx)
	defer coll.Drop(ctx)
	for i := range 12 {
		if _, err := coll.InsertOne(ctx, bson.M{"x": bson.M{"ref": fmt.Sprintf("p%d@example.com", i), "note": fmt.Sprintf("Ring 98765 4321%d", i%10)}, "colour": "red"}); err != nil {
			t.Fatal(err)
		}
	}
	conn := open(t, "mongodb", fmt.Sprintf(`{"dsn":%q,"table":"x","match_column":"x","key_column":"x","action":"delete"}`, dsn))
	looksRight(t, conn, "vc_things.x.", func(s string) string { return s })
}

func TestCautions(t *testing.T) {
	for id, create := range map[string][]string{
		"postgres": {"create function vt_noop() returns trigger language plpgsql as 'begin return old; end'", "create trigger vt_tell before delete on vk_people for each row execute function vt_noop()"},
		"mysql":    {"create trigger vt_tell before delete on vk_people for each row set @x = 1"},
		"mariadb":  {"create trigger vt_tell before delete on vk_people for each row set @x = 1"},
	} {
		t.Run(id, func(t *testing.T) {
			dsn, ctx, opts := testAddress(t, id), t.Context(), Options{Identity: "email", AllowPrivateNetworks: true}
			run := seeder(t, ctx, id, dsn, opts)
			clean := func() {
				for _, s := range []string{"drop table vk_logins", "drop table vk_bills", "drop table vk_known", "drop table vk_people", "drop function vt_noop()"} {
					run(s, true)
				}
			}
			clean()
			defer clean()
			run("create table vk_people (id int primary key, email varchar(60))", false)
			run("create table vk_logins (id int primary key, who int, foreign key (who) references vk_people (id) on delete cascade)", false)
			run("create table vk_bills (id int primary key, who int, foreign key (who) references vk_people (id))", false)
			run("create table vk_known (id int primary key, who int, foreign key (who) references vk_people (id) on delete cascade)", false)
			for _, s := range create {
				run(s, false)
			}
			conn, err := Open(id, []byte(fmt.Sprintf(`{"dsn":%q,"table":"vk_people","match_column":"email","key_column":"id","action":"delete","related":[{"table":"vk_known","column":"who","action":"delete"}]}`, dsn)), opts)
			if err != nil {
				t.Fatal(err)
			}
			got, err := conn.(Cautioner).Cautions(ctx)
			all := strings.Join(got, "\n")
			if err != nil || len(got) != 3 || !strings.Contains(all, "also deletes rows in vk_logins") || !strings.Contains(all, "vk_bills points at vk_people") || !strings.Contains(all, "trigger, vt_tell") {
				t.Fatalf("%q: %v", got, err)
			}
		})
	}
}
