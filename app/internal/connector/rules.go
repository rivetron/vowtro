package connector

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// What deletion does to one field. An empty handling means that nobody has decided.
const (
	HandleDelete = "delete"
	HandleEmpty  = "empty"
	HandleMask   = "mask"
	HandleKeep   = "keep"
)

// rule says what happens to a person's rows in one table. "delete" removes them. "clear" keeps them,
// empties ClearColumns and masks MaskColumns.
type rule struct {
	Table        string   `json:"table"`
	Action       string   `json:"action"`
	ClearColumns []string `json:"clear_columns,omitempty"`
	MaskColumns  []string `json:"mask_columns,omitempty"`
}

func (r rule) check() error {
	if r.Action != "delete" && r.Action != "clear" {
		return errors.New("action must be delete or clear")
	}
	if r.Action == "clear" && len(r.ClearColumns)+len(r.MaskColumns) == 0 {
		return errors.New("choose which columns to empty or mask")
	}
	for _, c := range r.MaskColumns {
		if slices.Contains(r.ClearColumns, c) {
			return fmt.Errorf("%s cannot be both emptied and masked", c)
		}
	}
	return nil
}

func (r rule) handles(col string) string {
	switch {
	case r.Action == "delete":
		return HandleDelete
	case slices.Contains(r.ClearColumns, col):
		return HandleEmpty
	case slices.Contains(r.MaskColumns, col):
		return HandleMask
	}
	return ""
}

// Rules reads and changes what deletion does to each field of a database.
type Rules struct{ cfg databaseConfig }

func ReadRules(raw json.RawMessage) (*Rules, error) {
	r := &Rules{}
	return r, decode(raw, &r.cfg)
}

// GivesID says whether the system can look up the company's own ID for a person.
func (r *Rules) GivesID() bool { return r.cfg.IDColumn != "" }

// Place returns the server and the database.
func (r *Rules) Place() (server, database string) { return Place(r.cfg.DSN) }

func (r *Rules) JSON() (json.RawMessage, error) { return json.Marshal(r.cfg) }

// split is SplitField for this database. A name can have more dots: in front of the table for its schema, and after it
// for a field inside another one, such as customers.contact.email.
func (r *Rules) split(field string) (table, column string, ok bool) {
	field = strings.TrimPrefix(field, "public.")
	names := []string{r.cfg.Table}
	for _, x := range r.cfg.Related {
		names = append(names, x.Table)
	}
	known := ""
	for _, name := range names {
		if name = strings.TrimPrefix(name, "public."); len(name) > len(known) && len(field) > len(name)+1 && strings.HasPrefix(field, name+".") {
			known = name
		}
	}
	if known != "" {
		return known, field[len(known)+1:], true
	}
	if k, _ := kindAt(r.cfg.DSN); k.Group == groupDocuments {
		table, column, ok = strings.Cut(field, ".")
		return table, column, ok && table != "" && column != ""
	}
	return SplitField(field)
}

// SplitField turns "orders.note" into its table and column.
func SplitField(field string) (table, column string, ok bool) {
	i := strings.LastIndex(field, ".")
	if i < 1 || i == len(field)-1 {
		return "", "", false
	}
	return strings.TrimPrefix(field[:i], "public."), field[i+1:], true
}

// of returns the rules for a table. A table can be related to a person in more than one way.
func (r *Rules) of(table string) []*rule {
	var found []*rule
	if strings.TrimPrefix(r.cfg.Table, "public.") == table {
		found = append(found, &r.cfg.rule)
	}
	for i := range r.cfg.Related {
		if x := r.cfg.Related[i]; strings.TrimPrefix(x.Table, "public.") == table && x.Action != actionKeep {
			found = append(found, &r.cfg.Related[i].rule)
		}
	}
	return found
}

// Table returns "delete" or "clear", or nothing if deletion leaves the field's table alone.
func (r *Rules) Table(field string) string {
	table, _, _ := r.split(field)
	action := ""
	for _, x := range r.of(table) {
		if action = x.Action; action == "clear" {
			break
		}
	}
	return action
}

// Handling returns what happens to a field. It is empty if any way of reaching the table misses it.
func (r *Rules) Handling(field string) string {
	table, col, ok := r.split(field)
	if !ok {
		return ""
	}
	handling := ""
	for _, x := range r.of(table) {
		h := x.handles(col)
		if h == "" {
			return ""
		}
		if handling == "" || handling == HandleDelete {
			handling = h
		}
	}
	return handling
}

// Set changes what happens to a field. A table without a rule needs link, the column that leads to the person, and to,
// what that column points at when it is not the person.
func (r *Rules) Set(field, handling, link, to string) error {
	table, col, ok := r.split(field)
	if !ok {
		return errors.New("write the field as table.column, such as orders.note")
	}
	rules := r.of(table)
	switch r.Table(field) {
	case "delete":
		if handling != HandleDelete {
			return fmt.Errorf("rows in %s are deleted, and %s goes with them; edit the system to keep the rows", table, col)
		}
		return nil
	case "clear":
		if handling == HandleDelete {
			return fmt.Errorf("rows in %s are kept; empty or mask %s, or edit the system to delete the rows", table, col)
		}
	default:
		if handling == HandleKeep {
			return nil
		}
		if link == "" {
			return fmt.Errorf("say which column in %s holds the person's key", table)
		}
		added := related{rule: rule{Table: table, Action: "clear"}, Column: link}
		if to != "" {
			if added.Via, added.Key, ok = r.split(to); !ok {
				return errors.New("write what the column points at as table.column, such as orders.id")
			}
		}
		if handling == HandleDelete {
			added.Action = "delete"
		}
		// The rows may have led to other tables until now.
		if i := r.passes(table); i >= 0 {
			r.cfg.Related[i].Action = added.Action
		} else {
			r.cfg.Related = append(r.cfg.Related, added)
		}
		rules = r.of(table)
	}
	same := func(c string) bool { return c == col }
	for _, x := range rules {
		if x.Action != "clear" {
			continue
		}
		x.ClearColumns, x.MaskColumns = slices.DeleteFunc(x.ClearColumns, same), slices.DeleteFunc(x.MaskColumns, same)
		switch handling {
		case HandleEmpty:
			x.ClearColumns = append(x.ClearColumns, col)
		case HandleMask:
			x.MaskColumns = append(x.MaskColumns, col)
		}
	}
	// A related table with nothing left to change needs no rule, unless others hang from it.
	leads := func(table string) bool {
		return slices.ContainsFunc(r.cfg.Related, func(x related) bool { return x.Via == table })
	}
	for i, x := range r.cfg.Related {
		if x.Action == "clear" && len(x.ClearColumns)+len(x.MaskColumns) == 0 && leads(x.Table) {
			r.cfg.Related[i].Action = actionKeep
		}
	}
	r.cfg.Related = slices.DeleteFunc(r.cfg.Related, func(x related) bool {
		return x.Action == "clear" && len(x.ClearColumns)+len(x.MaskColumns) == 0
	})
	return nil
}

// passes finds a table whose rows only lead to others.
func (r *Rules) passes(table string) int {
	return slices.IndexFunc(r.cfg.Related, func(x related) bool {
		return x.Action == actionKeep && strings.TrimPrefix(x.Table, "public.") == table
	})
}

// Reach adds the tables between a person and table, as fields describe them, so that a rule for it has a way there.
func (r *Rules) Reach(fields []Field, table string) {
	have := func(name string) bool {
		return strings.TrimPrefix(r.cfg.Table, "public.") == name || slices.ContainsFunc(r.cfg.Related, func(x related) bool { return strings.TrimPrefix(x.Table, "public.") == name })
	}
	for range maxSteps {
		if have(table) {
			return
		}
		i := slices.IndexFunc(fields, func(f Field) bool { return strings.HasPrefix(f.Name, table+".") && f.Link != "" })
		if i < 0 {
			return
		}
		between := related{rule: rule{Table: table, Action: actionKeep}, Column: fields[i].Link}
		if to := fields[i].To; to != "" {
			dot := strings.LastIndex(to, ".")
			between.Via, between.Key = to[:dot], to[dot+1:]
		}
		r.cfg.Related = append(r.cfg.Related, between)
		if table = between.Via; table == "" {
			return
		}
	}
}

// Plan says what a person who deletes by hand has to do, in the order that works.
func (r *Rules) Plan() string {
	var parts []string
	for _, x := range append(slices.Clone(r.cfg.Related), related{rule: r.cfg.rule}) {
		if x.Action == actionKeep {
			continue
		}
		if x.Action == "delete" {
			parts = append(parts, "delete the rows in "+x.Table)
			continue
		}
		if len(x.ClearColumns) > 0 {
			parts = append(parts, fmt.Sprintf("empty %s in %s", strings.Join(x.ClearColumns, ", "), x.Table))
		}
		if len(x.MaskColumns) > 0 {
			parts = append(parts, fmt.Sprintf("mask %s in %s", strings.Join(x.MaskColumns, ", "), x.Table))
		}
	}
	return strings.Join(parts, ", then ")
}

// Summary says which rows stay after a deletion and what is changed in them.
func (r *Rules) Summary() string {
	var parts []string
	for _, x := range append([]related{{rule: r.cfg.rule}}, r.cfg.Related...) {
		if x.Action != "clear" {
			continue
		}
		var done []string
		if len(x.ClearColumns) > 0 {
			done = append(done, "emptied: "+strings.Join(x.ClearColumns, ", "))
		}
		if len(x.MaskColumns) > 0 {
			done = append(done, "masked: "+strings.Join(x.MaskColumns, ", "))
		}
		parts = append(parts, fmt.Sprintf("Rows in %s stay (%s).", x.Table, strings.Join(done, "; ")))
	}
	return strings.Join(parts, " ")
}
