package connector

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// effect is something a database does by itself when rows in Table change: a foreign key from another table, or a trigger.
type effect struct {
	Table   string `db:"changed"`
	From    string `db:"follows"`
	Rule    string `db:"rule"`
	Trigger string `db:"trigger"`
}

// cautions keeps what matters for these rules. Rows that a database takes along are in no count that anyone approved.
func (c databaseConfig) cautions(effects []effect) []string {
	short := func(name string) string { return strings.TrimPrefix(name, "public.") }
	changes, deletes := map[string]bool{}, map[string]bool{}
	for _, r := range append(slices.Clone(c.Related), related{rule: c.rule}) {
		changes[short(r.Table)] = changes[short(r.Table)] || r.Action != actionKeep
		deletes[short(r.Table)] = deletes[short(r.Table)] || r.Action == "delete"
	}
	var out []string
	for _, e := range effects {
		table, from := short(e.Table), short(e.From)
		text := ""
		switch {
		case e.Trigger != "" && changes[table]:
			text = fmt.Sprintf("%s has a trigger, %s. The database runs it when Vowtro changes rows there.", table, e.Trigger)
		case e.Trigger != "" || !deletes[table] || deletes[from] || from == table:
		case e.Rule == "cascade":
			text = fmt.Sprintf("The database also deletes rows in %s when rows in %s go. Add %s here, so that they are counted before anyone approves.", from, table, from)
		case e.Rule == "stop" && !changes[from]:
			text = fmt.Sprintf("%s points at %s, so the database refuses to delete a person with rows there. Add %s here.", from, table, from)
		}
		if text != "" && !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	return out
}

func (p *postgres) Cautions(ctx context.Context) ([]string, error) {
	conn, err := p.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `
		with t as (select c.oid, case when n.nspname = current_schema() or n.nspname = 'public' then '' else n.nspname || '.' end || c.relname as name
			from pg_class c join pg_namespace n on n.oid = c.relnamespace)
		select p.name as changed, f.name as follows, case k.confdeltype when 'c' then 'cascade' when 'n' then 'empty' when 'd' then 'empty' else 'stop' end as rule, '' as trigger
			from pg_constraint k join t p on p.oid = k.confrelid join t f on f.oid = k.conrelid where k.contype = 'f' and k.conparentid = 0
		union all select t.name, '', '', g.tgname from pg_trigger g join t on t.oid = g.tgrelid where not g.tgisinternal and g.tgenabled <> 'D' and g.tgtype & 24 <> 0
		order by 1, 2, 4`)
	if err != nil {
		return nil, err
	}
	effects, err := pgx.CollectRows(rows, pgx.RowToStructByName[effect])
	return p.cfg.cautions(effects), err
}

const mysqlEffects = `select k.referenced_table_name, k.table_name, case r.delete_rule when 'CASCADE' then 'cascade' when 'SET NULL' then 'empty' else 'stop' end, ''
	from information_schema.key_column_usage k join information_schema.referential_constraints r
		on r.constraint_schema = k.constraint_schema and r.constraint_name = k.constraint_name and r.table_name = k.table_name
	where k.table_schema = database() and k.referenced_table_name is not null
	union all select event_object_table, '', '', trigger_name from information_schema.triggers
	where trigger_schema = database() and event_manipulation in ('UPDATE', 'DELETE') order by 1, 2, 4`

func (t *tables) Cautions(ctx context.Context) (out []string, err error) {
	err = t.with(ctx, func(s store) error {
		db, ok := s.(*sqlStore)
		if !ok || db.d.effects == "" {
			return nil
		}
		var effects []effect
		if err := db.db.each(ctx, db.d.effects, nil, func(_ []heading, row []any) error {
			effects = append(effects, effect{textOfValue(row[0]), textOfValue(row[1]), textOfValue(row[2]), textOfValue(row[3])})
			return nil
		}); err != nil {
			return err
		}
		out = t.cfg.cautions(effects)
		return nil
	})
	return out, err
}
