package core

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/store"
)

// FieldRule is what a deletion does to one personal data field.
type FieldRule struct {
	Field string `json:"field"`
	// Handling is delete, empty, mask or keep. It is empty while nobody has decided.
	Handling string `json:"handling"`
	Reason   string `json:"reason"`
	// Table says what happens to the rows around the field: delete, clear, or nothing if no rule reaches them.
	Table string `json:"table"`
}

// systemRules is what deletion does in one database. Other kinds of system decide for themselves.
type systemRules struct {
	*connector.Rules
	Fields []FieldRule
}

func (s systemRules) with(handling string) []FieldRule {
	return slices.DeleteFunc(slices.Clone(s.Fields), func(f FieldRule) bool { return f.Handling != handling })
}

func (s systemRules) uncovered() []string {
	names := []string{}
	for _, f := range s.with("") {
		names = append(names, f.Field)
	}
	return names
}

// describe says what was left behind or changed instead of removed. It goes into the evidence.
func (s systemRules) describe() string {
	var parts []string
	if changed := s.Summary(); changed != "" {
		parts = append(parts, changed)
	}
	for _, f := range s.with(connector.HandleKeep) {
		parts = append(parts, "Kept "+f.Field+" ("+f.Reason+").")
	}
	if open := s.uncovered(); len(open) > 0 {
		parts = append(parts, "Not covered: "+strings.Join(open, ", ")+".")
	}
	return strings.Join(parts, " ")
}

// fieldRules reads the rules of the given systems, or of all. With suggested, fields that look personal
// and still wait for an answer count too.
func (c *Core) fieldRules(ctx context.Context, db store.DB, ids []string, suggested bool) (map[string]systemRules, error) {
	type row struct {
		ID        string            `db:"id"`
		ConfigEnc []byte            `db:"config_enc"`
		Kept      map[string]string `db:"kept_fields"`
		Names     []string          `db:"names"`
	}
	rows, err := many[row](ctx, db, `select s.id::text, s.config_enc, s.kept_fields, s.data_fields || array(
			select g.field from map_suggestions g where $2 and g.system_id = s.id and g.kind = 'field' and g.status = 'open' and g.field <> all(s.data_fields)
			order by g.field) as names
		from systems s where s.kind = any($3) and s.archived_at is null and ($1::uuid[] is null or s.id = any($1))`, ids, suggested, connector.DatabaseKinds())
	if err != nil {
		return nil, err
	}
	out := map[string]systemRules{}
	for _, r := range rows {
		cfg, err := c.openConfig(r.ConfigEnc)
		if err != nil {
			return nil, err
		}
		rules, err := connector.ReadRules(cfg)
		if err != nil {
			return nil, err
		}
		s := systemRules{Rules: rules, Fields: []FieldRule{}}
		for _, name := range r.Names {
			f := FieldRule{Field: name, Handling: rules.Handling(name), Table: rules.Table(name)}
			if reason, ok := r.Kept[name]; ok && f.Handling == "" {
				f.Handling, f.Reason = connector.HandleKeep, reason
			}
			s.Fields = append(s.Fields, f)
		}
		out[r.ID] = s
	}
	return out, nil
}

// openRules includes fields that wait for an answer, as long as someone can still answer them.
func (c *Core) openRules(ctx context.Context, db store.DB, ids []string) (map[string]systemRules, error) {
	on, err := c.ModuleOn(ctx, "suggestions")
	if err != nil {
		return nil, err
	}
	return c.fieldRules(ctx, db, ids, on)
}

func (c *Core) withFields(ctx context.Context, db store.DB, systems []SystemRow) error {
	ids := make([]string, len(systems))
	for i, s := range systems {
		ids[i] = s.ID
	}
	rules, err := c.fieldRules(ctx, db, ids, false)
	if err != nil {
		return err
	}
	for i := range systems {
		k, _ := connector.FindKind(systems[i].Kind)
		systems[i].Product, systems[i].Form = k.Name, k.Form
		r, ok := rules[systems[i].ID]
		if !ok {
			continue
		}
		systems[i].Fields, systems[i].GivesID = r.Fields, r.GivesID()
		systems[i].Server, systems[i].Database = r.Place()
	}
	return nil
}

type FieldAnswer struct {
	Field    string `json:"field"`
	Handling string `json:"handling"`
	// Reason is required to keep a field.
	Reason string `json:"reason"`
	// LinkColumn holds the person's key. It is needed when no rule covers the field's table yet.
	LinkColumn string `json:"link_column"`
}

var handled = map[string]string{
	connector.HandleDelete: "deleted with its row", connector.HandleEmpty: "emptied",
	connector.HandleMask: "masked", connector.HandleKeep: "kept",
}

// AnswerField decides what a deletion does to a field, puts it on the data map and changes the system's rules.
func (c *Core) AnswerField(ctx context.Context, actor Actor, systemID string, in FieldAnswer) error {
	in.Reason = strings.TrimSpace(in.Reason)
	keep := in.Handling == connector.HandleKeep
	switch {
	case handled[in.Handling] == "":
		return invalid("handling must be delete, empty, mask or keep")
	case keep && in.Reason == "":
		return invalid("say why %s is kept", in.Field)
	case !keep:
		in.Reason = ""
	}
	if len(in.Field) > 200 || len(in.Reason) > 500 {
		return invalid("the field or reason is too long")
	}
	sys, err := c.loadSystem(ctx, systemID)
	if err != nil {
		return err
	}
	if !connector.IsDatabase(sys.Kind) {
		return invalid("%s decides for itself what a deletion removes", sys.Name)
	}
	cfg, err := c.openConfig(sys.ConfigEnc)
	if err != nil {
		return err
	}
	rules, err := connector.ReadRules(cfg)
	if err != nil {
		return err
	}
	to := ""
	if !keep && in.LinkColumn != "" && rules.Table(in.Field) == "" {
		to = c.wayTo(ctx, sys, rules, in)
	}
	if err := rules.Set(in.Field, in.Handling, in.LinkColumn, to); err != nil {
		return invalid("%s", err)
	}
	next, err := rules.JSON()
	if err != nil {
		return err
	}
	conn, err := c.connectWith(sys, next)
	if err != nil {
		return invalid("%s", err)
	}
	// Find out now, not in the middle of a deletion, that a column is missing or cannot be changed.
	if err := conn.Test(ctx); err != nil {
		return invalid("%s refused this rule: %s", sys.Name, scrub(err.Error(), Subject{}))
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		now, err := one[openSystem](ctx, tx, openSystemSQL+` and id = $1 for update`, systemID)
		if err != nil {
			return known(err, "")
		}
		if !bytes.Equal(now.ConfigEnc, sys.ConfigEnc) {
			return conflict("someone changed this system just now; try again")
		}
		if _, err := tx.Exec(ctx, `update systems set config_enc = $2,
			data_fields = case when $3 = any(data_fields) then data_fields else array_append(data_fields, $3) end,
			kept_fields = case when $4 then kept_fields || jsonb_build_object($3::text, $5::text) else kept_fields - $3 end
			where id = $1`, systemID, c.keys.Seal("system-config", next), in.Field, keep, in.Reason); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update map_suggestions set status = 'accepted' where system_id = $1 and kind = 'field' and field = $2`, systemID, in.Field); err != nil {
			return err
		}
		data := map[string]any{"field": in.Field, "handling": in.Handling}
		if keep {
			data["reason"] = in.Reason
		}
		return c.record(ctx, tx, actor, "", "field.answered", sys.Name+": "+in.Field+" will be "+handled[in.Handling]+" in a deletion", data)
	})
}

// wayTo asks the database how a table hangs from the person, which can be through other tables. It adds those to the
// rules, and returns what the link column points at when that is not the person. A database that does not say leaves
// everything as the caller wrote it.
func (c *Core) wayTo(ctx context.Context, sys openSystem, rules *connector.Rules, in FieldAnswer) string {
	conn, err := c.connect(sys)
	if err != nil {
		return ""
	}
	d, ok := conn.(connector.Describer)
	if !ok {
		return ""
	}
	fields, err := d.Fields(ctx)
	if err != nil {
		return ""
	}
	i := slices.IndexFunc(fields, func(f connector.Field) bool { return f.Name == strings.TrimPrefix(in.Field, "public.") })
	if i < 0 || fields[i].To == "" || in.LinkColumn != fields[i].Link {
		return ""
	}
	rules.Reach(fields, fields[i].To[:strings.LastIndex(fields[i].To, ".")])
	return fields[i].To
}

// Suggestion is something that looks personal and is not on the map: a field in a system, or a whole
// database next to one. Field then holds the database's name.
type Suggestion struct {
	ID         string    `json:"id" db:"id"`
	Kind       string    `json:"kind" db:"kind"`
	SystemID   string    `json:"system_id" db:"system_id"`
	System     string    `json:"system" db:"system"`
	Field      string    `json:"field" db:"field"`
	Reason     string    `json:"reason" db:"reason"`
	LinkColumn string    `json:"link_column" db:"link_column"`
	FoundAt    time.Time `json:"found_at" db:"created_at"`
	// Table and Handling are as in FieldRule.
	Table    string `json:"table" db:"-"`
	Handling string `json:"handling" db:"-"`
}

func (c *Core) ListSuggestions(ctx context.Context) ([]Suggestion, error) {
	list, err := many[Suggestion](ctx, c.db, `select g.id::text, g.kind, g.system_id::text, s.name as system, g.field, g.reason, g.link_column, g.created_at
		from map_suggestions g join systems s on s.id = g.system_id
		where g.status = 'open' and s.archived_at is null order by g.kind, s.name, g.field`)
	if err != nil {
		return nil, err
	}
	rules, err := c.fieldRules(ctx, c.db, nil, false)
	if err != nil {
		return nil, err
	}
	for i, g := range list {
		if r, ok := rules[g.SystemID]; ok && g.Kind == "field" {
			list[i].Table, list[i].Handling = r.Table(g.Field), r.Handling(g.Field)
		}
	}
	return list, nil
}

// DismissSuggestion records that a suggested field or database holds no personal data.
func (c *Core) DismissSuggestion(ctx context.Context, actor Actor, id string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var kind, field string
		err := tx.QueryRow(ctx, `update map_suggestions set status = 'dismissed' where id = $1 and status = 'open' returning kind, field`, id).Scan(&kind, &field)
		if err != nil {
			return known(err, "")
		}
		return c.record(ctx, tx, actor, "", "suggestion.dismissed", "Suggested "+kind+" "+field+" holds no personal data", nil)
	})
}
