package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// Every product runs through the same life of a person, on a real server. Without its address in the environment, such
// as VOWTRO_TEST_CLICKHOUSE, a product is skipped.
func testAddress(t *testing.T, id string) string {
	t.Helper()
	dsn := os.Getenv("VOWTRO_TEST_" + strings.ToUpper(id))
	if dsn == "" {
		t.Skip("no test server for " + id)
	}
	return dsn
}

func eventually(t *testing.T, what string, try func() error) {
	t.Helper()
	var err error
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if err = try(); err == nil {
			return
		}
	}
	t.Fatalf("%s: %v", what, err)
}

type sqlCase struct {
	text, number, yes, end string
	// upper databases write names in capitals.
	upper bool
	// noDelete and noRequired databases cannot delete rows, or make a column required.
	noDelete, noRequired bool
}

var sqlCases = map[string]sqlCase{
	"postgres":    {text: "varchar(60)", number: "int primary key", yes: "boolean"},
	"cockroachdb": {text: "varchar(60)", number: "int primary key", yes: "boolean"},
	"yugabytedb":  {text: "varchar(60)", number: "int primary key", yes: "boolean"},
	"opengauss":   {text: "varchar(60)", number: "int primary key", yes: "boolean"},
	"mysql":       {text: "varchar(60)", number: "int primary key", yes: "boolean"},
	"mariadb":     {text: "varchar(60)", number: "int primary key", yes: "boolean"},
	"tidb":        {text: "varchar(60)", number: "int primary key", yes: "boolean"},
	"sqlserver":   {text: "nvarchar(60)", number: "int primary key", yes: "bit"},
	"oracle":      {text: "varchar2(60)", number: "number(10) primary key", yes: "number(1)", upper: true},
	"clickhouse":  {text: "Nullable(String)", number: "Int32", yes: "Bool", end: " engine = MergeTree order by id"},
	"turso":       {text: "text", number: "integer primary key", yes: "boolean"},
	"rqlite":      {text: "text", number: "integer primary key", yes: "boolean"},
	"trino":       {text: "varchar(60)", number: "int primary key", yes: "boolean"},
	"databend":    {text: "varchar", number: "int", yes: "boolean", noRequired: true},
	"doris":       {text: "varchar(60)", number: "int", yes: "boolean", end: " unique key(id) distributed by hash(id) buckets 1 properties('replication_num'='1')"},
	"starrocks":   {text: "varchar(60)", number: "int not null", yes: "boolean", end: " primary key(id) distributed by hash(id) buckets 1 properties('replication_num'='1')"},
	"questdb":     {text: "varchar", number: "int", yes: "boolean", noDelete: true, noRequired: true},
	"bigquery":    {text: "string", number: "int64", yes: "bool"},
	"spanner":     {text: "string(60)", number: "int64 not null", yes: "bool", end: " primary key(id)"},
	"jdbc":        {text: "varchar(60)", number: "int primary key", yes: "boolean", upper: true},
	"h2":          {text: "varchar(60)", number: "int primary key", yes: "boolean", upper: true},
	"sqlite":      {text: "varchar(60)", number: "integer primary key", yes: "boolean"},
	"duckdb":      {text: "varchar", number: "int primary key", yes: "boolean"},
	"firebird":    {text: "varchar(60)", number: "int not null primary key", yes: "boolean", upper: true},
	"ignite":      {text: "varchar(60)", number: "int primary key", yes: "boolean", upper: true},
	"iris":        {text: "varchar(60)", number: "int primary key", yes: "bit"},
	"access":      {text: "varchar(60)", number: "int primary key", yes: "yesno"},
}

func TestSQLDatabases(t *testing.T) {
	for id, c := range sqlCases {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			lifeInTables(t, id, testAddress(t, id), c)
		})
	}
}

func lifeInTables(t *testing.T, id, dsn string, c sqlCase) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	opts := Options{Identity: "email", AllowPrivateNetworks: true, Bridge: Bridge{URL: os.Getenv("VOWTRO_TEST_BRIDGE"), Token: "test-bridge-token"}}
	people, orders, visits := "vt_customers", "vt_orders", "vt_visits"
	name := func(s string) string {
		if c.upper {
			return strings.ToUpper(s)
		}
		return s
	}
	run := seeder(t, ctx, id, dsn, opts)
	clean := func() {
		for _, table := range []string{visits, orders, people} {
			run("drop table "+table, true)
		}
	}
	clean()
	defer clean()
	required := " not null"
	if c.noRequired {
		required = ""
	}
	if id == "clickhouse" {
		required = ""
		run("create table "+people+" (id Int32, email Nullable(String), phone Nullable(String), full_name String, marketing Bool)"+c.end, false)
	} else {
		run("create table "+people+" (id "+c.number+", email "+c.text+", phone "+c.text+", full_name "+c.text+required+", marketing "+c.yes+")"+c.end, false)
	}
	run("create table "+orders+" (id "+c.number+", customer_id "+plainNumber(c.number)+", address "+c.text+", total "+plainNumber(c.number)+")"+c.end, false)
	run("create table "+visits+" (id "+c.number+", customer_id "+plainNumber(c.number)+", ip "+c.text+")"+c.end, false)
	yes := "true"
	if slices.Contains([]string{"sqlserver", "oracle", "turso", "rqlite", "iris"}, id) {
		yes = "1"
	}
	for _, row := range []string{
		"1, ' Asha@Example.com', '+91 98765-43210', 'Asha Rao', " + yes, "2, 'jose@example.com', '+34 600', 'Jose', " + yes,
		"3, 'josé@example.com', '+34 601', 'José', " + yes, "4, 'o''brien@example.com', '+44 1', 'Miles', " + yes,
		"5, 'twin@example.com', null, 'T', " + yes,
	} {
		if id == "bigquery" || id == "spanner" {
			row = strings.ReplaceAll(row, "o''brien", `o\'brien`)
		}
		if id == "sqlserver" {
			row = strings.ReplaceAll(row, " '", " N'")
		}
		run("insert into "+people+" (id, email, phone, full_name, marketing) values ("+row+")", false)
	}
	for _, row := range []string{"10, 1, 'Pune', 500", "11, 1, 'Mumbai', 700", "12, 2, 'Madrid', 90"} {
		run("insert into "+orders+" (id, customer_id, address, total) values ("+row+")", false)
	}
	for _, row := range []string{"20, 1, '10.0.0.1'", "21, 2, '10.0.0.2'"} {
		run("insert into "+visits+" (id, customer_id, ip) values ("+row+")", false)
	}

	cfg := map[string]any{"dsn": dsn, "table": name(people), "match_column": name("email"), "key_column": name("id"), "id_column": name("id"), "action": "delete",
		"stop_column": name("marketing"), "stop_value": "false", "start_value": "true", "related": []map[string]any{
			{"table": name(orders), "column": name("customer_id"), "action": "clear", "mask_columns": []string{name("address")}},
			{"table": name(visits), "column": name("customer_id"), "action": "delete"}}}
	if c.noDelete {
		cfg["action"], cfg["clear_columns"], cfg["mask_columns"] = "clear", []string{name("email"), name("phone")}, []string{name("full_name")}
		cfg["related"].([]map[string]any)[1] = map[string]any{"table": name(visits), "column": name("customer_id"), "action": "clear", "clear_columns": []string{name("ip")}}
	}
	open := func(change map[string]any, identity string) Connector {
		t.Helper()
		merged := maps.Clone(cfg)
		maps.Copy(merged, change)
		raw, err := json.Marshal(merged)
		if err != nil {
			t.Fatal(err)
		}
		o := opts
		o.Identity = identity
		conn, err := Open(id, raw, o)
		if err != nil {
			t.Fatal(err)
		}
		return conn
	}
	conn := open(nil, "email")
	asha := Call{ID: "1", Subject: Subject{Email: "asha@example.com"}}
	who := func(email string) Call { return Call{ID: "2", Subject: Subject{Email: email}} }
	found := func(c Call, want int) {
		t.Helper()
		if n, err := conn.Find(ctx, c); err != nil || n != want {
			t.Errorf("found %d of %s, want %d: %v", n, c.Subject.Email, want, err)
		}
	}
	if id == "questdb" {
		eventually(t, "rows to appear", func() error {
			if n, err := conn.Find(ctx, who("twin@example.com")); err != nil || n != 1 {
				return errors.Join(errors.New("not there yet"), err)
			}
			return nil
		})
	}
	if err := conn.Test(ctx); err != nil {
		t.Fatalf("the test of good settings failed: %v", err)
	}
	for what, bad := range map[string]map[string]any{
		"no column":  {"match_column": "nothing"},
		"no table":   {"table": "nothing_here"},
		"not text":   {"action": "clear", "clear_columns": []string{name("email")}, "mask_columns": []string{name("marketing")}},
		"not a rule": {"related": []map[string]any{{"table": name(orders), "column": "nothing", "action": "delete"}}},
	} {
		merged := maps.Clone(cfg)
		maps.Copy(merged, bad)
		raw, err := json.Marshal(merged)
		if err != nil {
			t.Fatal(err)
		}
		conn, err := Open(id, raw, opts)
		if err == nil {
			err = conn.Test(ctx)
		}
		if err == nil {
			t.Errorf("settings with a mistake (%s) passed the test", what)
		} else if strings.Contains(err.Error(), "password") && strings.Contains(err.Error(), "@") {
			t.Errorf("an error shows the address: %v", err)
		}
	}
	found(asha, 1)
	found(who("jose@example.com"), 1)
	found(who("josé@example.com"), 1)
	found(who("o'brien@example.com"), 1)
	found(who("nobody@example.com"), 0)
	found(who(`x' or '1'='1`), 0)
	found(who(`x\' or 1=1 -- `), 0)
	if n, err := open(map[string]any{"match_column": name("phone")}, "phone").Find(ctx, Call{Subject: Subject{Phone: "+919876543210"}}); err != nil || n != 1 {
		t.Errorf("found %d by phone: %v", n, err)
	}

	inUse := func(c Call, want int) {
		t.Helper()
		if n, err := conn.InUse(ctx, c); err != nil || n != want {
			t.Errorf("in use %d for %s, want %d: %v", n, c.Subject.Email, want, err)
		}
	}
	inUse(asha, 1)
	if err := conn.Stop(ctx, asha); err != nil {
		t.Fatal(err)
	}
	inUse(asha, 0)
	inUse(who("jose@example.com"), 1)
	if err := conn.Start(ctx, asha); err != nil {
		t.Fatal(err)
	}
	inUse(asha, 1)
	if err := conn.Start(ctx, who("nobody@example.com")); !errors.Is(err, ErrUnknown) {
		t.Errorf("starting for a stranger gave %v", err)
	}

	ids, err := conn.(Identifier).OwnIDs(ctx, asha)
	if err != nil || !slices.Equal(ids, []string{"1"}) {
		t.Errorf("own IDs %v: %v", ids, err)
	}
	key := []byte("a key")
	back, err := conn.(Matcher).Match(ctx, key, [][]byte{MatchHash(key, "email", "asha@example.com"), MatchHash(key, "email", "gone@example.com")})
	if err != nil || len(back) != 1 || back[0].Email != "asha@example.com" {
		t.Errorf("matched %v: %v", back, err)
	}
	fields, err := conn.(Describer).Fields(ctx)
	if err != nil || !slices.ContainsFunc(fields, func(f Field) bool { return f.Name == name(orders)+"."+name("address") }) {
		t.Errorf("fields %v: %v", fields, err)
	}
	if columns, err := Columns(ctx, dsn, opts); err != nil || !slices.ContainsFunc(columns, func(c Column) bool { return c.Table == name(people) && c.Name == name("id") && c.Key }) {
		t.Errorf("no key among the columns %+v: %v", columns, err)
	}
	if _, err := Databases(ctx, dsn, opts); err != nil {
		t.Errorf("databases: %v", err)
	}

	copy, err := conn.(Reader).Read(ctx, asha)
	if err != nil || len(copy) != 3 || len(copy[0].Rows) != 1 {
		t.Fatalf("copied %+v: %v", copy, err)
	}
	all, err := json.Marshal(copy)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Asha Rao", "Pune", "Mumbai", "10.0.0.1"} {
		if !strings.Contains(string(all), want) {
			t.Errorf("the copy misses %s: %s", want, all)
		}
	}
	if strings.Contains(string(all), "Madrid") || strings.Contains(string(all), "Jose") {
		t.Errorf("the copy has someone else's rows: %s", all)
	}

	// An identifier that fits this many people is a mistake in the settings, which must stop a deletion.
	for i := range maxPeople + 1 {
		run(fmt.Sprintf("insert into %s (id, email, phone, full_name, marketing) values (%d, 'shared@example.com', null, 'X', %s)", people, 100+i, yes), false)
	}
	if id == "questdb" {
		eventually(t, "more rows to appear", func() error {
			if n, err := conn.Find(ctx, who("shared@example.com")); err != nil || n != maxPeople+1 {
				return errors.Join(errors.New("not there yet"), err)
			}
			return nil
		})
	}
	if n, err := conn.Delete(ctx, who("shared@example.com")); err == nil || n != 0 {
		t.Errorf("deleted %d rows of too many people: %v", n, err)
	}
	found(who("shared@example.com"), maxPeople+1)
	// In a table of events that many rows are fine. There the match column is the key column as well.
	events := open(map[string]any{"key_column": name("email"), "related": nil, "id_column": ""}, "email")
	if copy, err := events.(Reader).Read(ctx, who("shared@example.com")); err != nil || len(copy) != 1 || len(copy[0].Rows) != maxPeople+1 {
		t.Errorf("copied %+v of a table of events: %v", copy, err)
	}
	if n, err := events.Delete(ctx, who("shared@example.com")); err != nil || n != maxPeople+1 {
		t.Errorf("deleted %d rows of a table of events: %v", n, err)
	}
	found(who("shared@example.com"), 0)
	n, err := conn.Delete(ctx, asha)
	if err != nil || n != 4 {
		t.Fatalf("deleted %d, want 4: %v", n, err)
	}
	found(asha, 0)
	found(who("jose@example.com"), 1)
	if n, err := conn.Delete(ctx, asha); err != nil || n != 0 {
		t.Errorf("deleted %d again: %v", n, err)
	}
	left := dump(t, ctx, id, dsn, opts, name(orders))
	if strings.Contains(left, "Pune") || strings.Contains(left, "Mumbai") || !strings.Contains(left, "Madrid") {
		t.Errorf("orders after deleting: %s", left)
	}
	masked := regexp.MustCompile(`masked-[0-9a-f]{32}`).FindAllString(left, -1)
	if len(masked) != 2 || masked[0] == masked[1] {
		t.Errorf("masked %v in %s", masked, left)
	}
	if left := dump(t, ctx, id, dsn, opts, name(visits)); strings.Contains(left, "10.0.0.1") || !strings.Contains(left, "10.0.0.2") {
		t.Errorf("visits after deleting: %s", left)
	}
}

func plainNumber(kind string) string {
	return strings.TrimSuffix(strings.TrimSuffix(kind, " primary key"), " not null")
}

// seeder runs setup statements through the same connection code. Postgres has its own.
func seeder(t *testing.T, ctx context.Context, id, dsn string, opts Options) func(statement string, mayFail bool) {
	return func(statement string, mayFail bool) {
		t.Helper()
		var err error
		k, _ := FindKind(id)
		at := dsn
		if id == "trino" {
			// Trino has no tables of its own. It looks at this schema in the test Postgres.
			k, at = Kind{}, os.Getenv("VOWTRO_TEST_POSTGRES")
			statement = "set search_path to viatrino; " + statement
		}
		if k.open == nil {
			conn, e := network{allowPrivate: true}.postgres(ctx, at)
			if e != nil {
				t.Fatal(e)
			}
			defer conn.Close(ctx)
			_, err = conn.Exec(ctx, statement)
		} else if id == "spanner" && !strings.HasPrefix(statement, "insert") {
			err = spannerDDL(ctx, dsn, statement)
		} else {
			err = lookAt(ctx, k, dsn, opts, func(s store) error {
				if b, ok := s.(*bridged); ok {
					return b.exec(ctx, statement, nil)
				}
				_, err := s.(*sqlStore).db.exec(ctx, statement, nil)
				return err
			})
		}
		if err != nil && !mayFail {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

func lookAt(ctx context.Context, k Kind, dsn string, opts Options, do func(store) error) error {
	open, _, err := k.open(network{allowPrivate: true, bridge: opts.Bridge}, k, dsn)
	if err != nil {
		return err
	}
	s, err := open(ctx)
	if err != nil {
		return err
	}
	defer s.close()
	return do(s)
}

func dump(t *testing.T, ctx context.Context, id, dsn string, opts Options, table string) string {
	t.Helper()
	k, _ := FindKind(id)
	out := ""
	if k.open == nil {
		conn, err := network{allowPrivate: true}.postgres(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(ctx)
		if err := conn.QueryRow(ctx, "select coalesce(string_agg(t::text, ' '), '') from "+table+" t").Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if err := lookAt(ctx, k, dsn, opts, func(s store) error {
		if b, ok := s.(*bridged); ok {
			return b.ask(ctx, "select * from "+table, nil, 0, func(_ []string, row []json.RawMessage) error {
				for _, v := range row {
					out += textIn(v) + " "
				}
				return nil
			})
		}
		return s.(*sqlStore).db.each(ctx, "select * from "+s.(*sqlStore).table(table), nil, func(_ []heading, row []any) error {
			for _, v := range row {
				out += textOfValue(v) + " "
			}
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func spannerDDL(ctx context.Context, dsn, statement string) error {
	k, _ := FindKind("spanner")
	return lookAt(ctx, k, dsn, Options{}, func(s store) error {
		r := s.(*sqlStore).db.(*spannerRunner)
		path := r.session[:strings.Index(r.session, "/sessions")] + "/ddl"
		var op struct {
			Name  string `json:"name"`
			Done  bool   `json:"done"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := r.call(ctx, "PATCH", path, map[string]any{"statements": []string{statement}}, &op); err != nil {
			return err
		}
		for !op.Done {
			if err := pause(ctx, 50*time.Millisecond); err != nil {
				return err
			}
			if err := r.call(ctx, "GET", "/v1/"+op.Name, nil, &op); err != nil {
				return err
			}
		}
		if op.Error.Message != "" {
			return errors.New(op.Error.Message)
		}
		return nil
	})
}
