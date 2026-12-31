package connector

import (
	"context"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

func placePostgres(dsn string) (server, database string) {
	cfg, err := pgx.ParseConfig(asPostgres(dsn))
	if err != nil {
		return "", ""
	}
	return net.JoinHostPort(cfg.Host, strconv.Itoa(int(cfg.Port))), cfg.Database
}

func postgresWithDatabase(dsn, database string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil || u.Host == "" {
		return "", errAddress
	}
	u.Path = "/" + database
	q := u.Query()
	q.Del("dbname")
	q.Del("database")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Usual is the database that every new server comes with. Most companies leave it empty.
const Usual = "postgres"

func (n network) postgresDatabases(ctx context.Context, dsn string) ([]string, error) {
	conn, err := n.postgres(ctx, dsn)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `select datname from pg_database where not datistemplate and datallowconn order by datname`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (n network) postgresColumns(ctx context.Context, dsn string) ([]Column, error) {
	conn, err := n.postgres(ctx, dsn)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)
	return columnsOf(ctx, conn, "'r', 'p'")
}

func columnsOf(ctx context.Context, conn *pgx.Conn, kinds string) ([]Column, error) {
	rows, err := conn.Query(ctx, `
		with t as (select c.oid, case when n.nspname = 'public' then '' else n.nspname || '.' end || c.relname as name
			from pg_class c join pg_namespace n on n.oid = c.relnamespace
			where c.relkind in (`+kinds+`) and not exists (select 1 from pg_inherits i join pg_class q on q.oid = i.inhparent where i.inhrelid = c.oid and q.relkind = 'p') and n.nspname <> 'information_schema' and n.nspname !~ '^pg_')
		select t.name as table_name, a.attname as name, y.typcategory = 'S' as is_text, y.typcategory = 'B' as is_bool,
			a.attnotnull or y.typnotnull as required,
			exists (select 1 from pg_constraint k where k.conrelid = t.oid and k.contype = 'p' and k.conkey = array[a.attnum]) as is_key,
			coalesce((select o.name || '.' || b.attname from pg_constraint f join t o on o.oid = f.confrelid
				join pg_attribute b on b.attrelid = f.confrelid and b.attnum = f.confkey[1]
				where f.conrelid = t.oid and f.contype = 'f' and f.conkey = array[a.attnum] limit 1), ' ') as points_to
		from t join pg_attribute a on a.attrelid = t.oid join pg_type y on y.oid = a.atttypid
		where a.attnum > 0 and not a.attisdropped order by t.name, a.attnum`)
	if err != nil {
		return nil, err
	}
	columns, err := pgx.CollectRows(rows, pgx.RowToStructByName[Column])
	for i := range columns {
		// openGauss takes an empty text for null, so a column that points nowhere says so with a space.
		columns[i].To = strings.TrimSpace(columns[i].To)
	}
	return columns, err
}
