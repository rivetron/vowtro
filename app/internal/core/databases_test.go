package core

import (
	"slices"
	"testing"

	"github.com/rivetron/vowtro/internal/connector"
)

func columns(table string, names ...string) []connector.Column {
	var out []connector.Column
	for i, n := range names {
		out = append(out, connector.Column{Table: table, Name: n, Text: true, Key: i == 0, Required: i == 0})
	}
	return out
}

func TestProposeFindsThePeople(t *testing.T) {
	order := columns("orders", "id", "customer_id", "gift_phone")
	order[1].To = "customers.id"
	for name, c := range map[string]struct {
		columns                     []connector.Column
		table, match, identity, key string
		related                     int
	}{
		"a list of people beats a log of emails":  {slices.Concat(columns("email_log", "id", "email", "phone", "ip_address"), columns("users", "id", "email")), "users", "email", "email", "id", 0},
		"rows that point at a person come along":  {slices.Concat(columns("customers", "id", "email"), order), "customers", "email", "email", "id", 1},
		"a recipient's phone is not the customer": {columns("shipments", "id", "customer_id", "phone"), "shipments", "customer_id", "external_id", "customer_id", 0},
		"the same ID in two tables":               {slices.Concat(columns("payments", "id", "user_id", "card_no"), columns("refunds", "id", "user_id")), "payments", "user_id", "external_id", "user_id", 1},
		"people known by phone":                   {columns("patients", "id", "mobile"), "patients", "mobile", "phone", "id", 0},
		"a log has many rows for one person":      {columns("email_log", "id", "email", "ip_address"), "email_log", "email", "email", "email", 0},
	} {
		p, ok := propose(c.columns)
		if !ok || p.table != c.table || p.match != c.match || p.identity != c.identity || p.key != c.key || len(p.related) != c.related {
			t.Errorf("%s: %+v", name, p)
		}
	}
	if p, ok := propose(columns("stock", "id", "colour")); ok {
		t.Errorf("found people in stock: %+v", p)
	}
}

func TestRuleKeepsRowsWhereItCan(t *testing.T) {
	c := columns("t", "id", "customer_id", "card_holder", "note")
	if r := ruleFor(c, c[1]); r.Action != "clear" || !slices.Equal(r.ClearColumns, []string{"customer_id", "card_holder"}) {
		t.Errorf("%+v", r)
	}
	c[2].Required = true
	if r := ruleFor(c, c[1]); r.Action != "clear" || !slices.Equal(r.MaskColumns, []string{"card_holder"}) {
		t.Errorf("%+v", r)
	}
	// A number that must be there can be neither emptied nor masked, so the row goes.
	c[1].Required, c[1].Text = true, false
	if r := ruleFor(c, c[1]); r.Action != "delete" {
		t.Errorf("%+v", r)
	}
}
