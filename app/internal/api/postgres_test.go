package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/rivetron/vowtro/internal/connector"
)

func TestPostgresConnector(t *testing.T) {
	t.Parallel()
	db, url := newDatabase(t)
	ctx := context.Background()
	_, err := db.Exec(ctx, `create schema crm;
		create table crm."People List" (id uuid primary key default gen_random_uuid(), "E-mail" text, phone text, city text, ok boolean default true);
		insert into crm."People List" ("E-mail", phone, city) values (' Asha@X.test ', '+91 98000-1', 'Pune'), ('b@x.test', null, 'Pune');
		insert into crm."People List" ("E-mail", city) select 'n' || i || '@x.test', 'Delhi' from generate_series(1, 11) i`)
	must(t, err)
	open := func(identity, match, extra string) connector.Connector {
		dsn, _ := json.Marshal(url)
		c, err := connector.Open("postgres", json.RawMessage(`{"dsn":`+string(dsn)+`,"table":"crm.People List","match_column":"`+match+`","key_column":"id"`+extra+`}`),
			connector.Options{Identity: identity, AllowPrivateNetworks: true})
		must(t, err)
		must(t, c.Test(ctx))
		return c
	}
	asha := connector.Call{Subject: connector.Subject{Email: "asha@x.test", Phone: "+91980001"}}

	byPhone := open("phone", "phone", `,"action":"delete"`)
	if n, err := byPhone.Find(ctx, asha); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	c := open("email", "E-mail", `,"action":"clear","clear_columns":["E-mail","phone"],"stop_column":"ok","stop_value":"false"`)
	if _, err := byPhone.InUse(ctx, asha); !errors.Is(err, connector.ErrUnsupported) {
		t.Fatal("without a stop column, use cannot be checked", err)
	}
	inUse := func(want int) {
		t.Helper()
		if n, err := c.InUse(ctx, asha); n != want || err != nil {
			t.Fatal(n, err)
		}
	}
	inUse(1)
	must(t, c.Stop(ctx, asha))
	inUse(0)
	// An empty value is not the stop value, so it counts as in use.
	_, err = db.Exec(ctx, `update crm."People List" set ok = null where phone = '+91 98000-1'`)
	must(t, err)
	inUse(1)
	must(t, c.Stop(ctx, asha))
	var on int
	must(t, db.QueryRow(ctx, `select count(*) from crm."People List" where not ok`).Scan(&on))
	if on != 1 {
		t.Fatalf("stopped %d people", on)
	}
	if n, err := c.Delete(ctx, asha); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := c.Delete(ctx, asha); n != 0 || err != nil {
		t.Fatal("repeating a deletion failed", n, err)
	}

	wrong := open("external_id", "city", `,"action":"delete"`)
	if _, err := wrong.Delete(ctx, connector.Call{Subject: connector.Subject{ExternalID: "Delhi"}}); err == nil || !strings.Contains(err.Error(), "nothing was deleted") {
		t.Fatal("a wrong match column deleted many people", err)
	}
	inject := connector.Call{Subject: connector.Subject{Email: "x' or '1'='1"}}
	if n, err := c.Find(ctx, inject); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	var left int
	must(t, db.QueryRow(ctx, `select count(*) from crm."People List"`).Scan(&left))
	if left != 13 {
		t.Fatal(left)
	}
}
