package connector

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func dollar(n int, _ string) string { return "$" + strconv.Itoa(n) }

// Redshift and QuestDB speak the protocol of Postgres, but miss parts of its catalog and functions.
var redshiftDialect = dialect{
	quote: doubled, arg: dollar, text: func(c string) string { return "cast(" + c + " as varchar)" }, same: equals,
	digits: func(x string) string { return "regexp_replace(" + x + ", '[^0-9+]', '')" },
	random: "md5(cast(random() as varchar) || cast(getdate() as varchar))", typed: yesAs("true", "false"), limit: endLimit,
	columns: `select case when c.table_schema = current_schema() then c.table_name else c.table_schema || '.' || c.table_name end, c.column_name, c.data_type,
			coalesce(c.character_maximum_length, 0), case when c.is_nullable = 'NO' then 1 else 0 end, 0, '', 0
		from svv_columns c join svv_tables t on t.table_schema = c.table_schema and t.table_name = c.table_name
		where t.table_type = 'BASE TABLE' and c.table_schema not in ('information_schema', 'pg_catalog', 'pg_internal', 'pg_automv') %s order by 1, c.ordinal_position`,
	one:       "and case when c.table_schema = current_schema() then c.table_name else c.table_schema || '.' || c.table_name end = ?",
	databases: "select datname from pg_database where datallowconn order by 1", hides: []string{"template0", "template1", "padb_harvest", "awsdatacatalog"},
	try: func(q string) string { return "explain " + q },
}

var questdbDialect = dialect{
	quote: doubled, arg: dollar, text: func(c string) string { return "cast(" + c + " as string)" }, same: equals,
	random: "replace(cast(rnd_uuid4() as string), '-', '')", typed: yesAs("true", "false"), limit: endLimit, noDelete: true, uncounted: true,
	columns: `select table_name, column_name, data_type, 0, 0, 0, '', 0 from information_schema.columns()
		where table_schema = 'public' %s order by table_name, ordinal_position`,
	one: "and table_name = ?",
}

func openPostgresLike(d *dialect) func(network, Kind, string) (opener, address, error) {
	return func(n network, k Kind, dsn string) (opener, address, error) {
		a, err := n.readAddress(dsn, k)
		if err != nil {
			return nil, a, err
		}
		port, err := strconv.ParseUint(a.port, 10, 16)
		if err != nil || a.path == "" {
			return nil, a, fmt.Errorf("write the address like this: %s", k.Address)
		}
		return func(ctx context.Context) (store, error) {
			// Made from nothing, so that no setting of Vowtro's own server gets in.
			cfg, err := pgx.ParseConfig("host=localhost sslmode=disable")
			if err != nil {
				return nil, err
			}
			cfg.Host, cfg.Port, cfg.User, cfg.Password, cfg.Database = a.host, uint16(port), a.user, a.password, a.path
			cfg.TLSConfig, cfg.DialFunc, cfg.Fallbacks = a.tlsConfig(), n.dial, nil
			cfg.DefaultQueryExecMode = pgx.QueryExecModeExec
			db, err := openDriver(ctx, stdlib.OpenDB(*cfg), func(err error) error { return plainly(err, cfg) })
			if err != nil {
				return nil, err
			}
			return &sqlStore{d: d, db: db}, nil
		}, a, nil
	}
}
