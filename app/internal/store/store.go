// Package store opens Postgres and applies the embedded migrations.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

// DB is what a pool and a transaction have in common.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Open waits up to a minute for the database, because containers often start before it accepts connections.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for wait := 250 * time.Millisecond; ; wait = min(wait*2, 4*time.Second) {
		if err = pool.Ping(ctx); err == nil {
			return pool, nil
		}
		select {
		case <-ctx.Done():
			pool.Close()
			return nil, fmt.Errorf("database not reachable: %w", err)
		case <-time.After(wait):
		}
	}
}

// Migrate changes nothing when the database is up to date, so a login that may not change tables can call it too.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7361001)`); err != nil {
			return err
		}
		var begun bool
		if err := tx.QueryRow(ctx, `select to_regclass('schema_migrations') is not null`).Scan(&begun); err != nil {
			return err
		}
		if !begun {
			if _, err := tx.Exec(ctx, `create table schema_migrations (name text primary key, applied_at timestamptz not null default now())`); err != nil {
				return err
			}
		}
		files, err := fs.Glob(migrations, "migrations/*.sql")
		if err != nil {
			return err
		}
		for _, file := range files {
			var done bool
			if err := tx.QueryRow(ctx, `select exists (select from schema_migrations where name = $1)`, file).Scan(&done); err != nil {
				return err
			}
			if done {
				continue
			}
			if _, err := tx.Exec(ctx, `insert into schema_migrations (name) values ($1)`, file); err != nil {
				return err
			}
			sql, err := migrations.ReadFile(file)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
		}
		return nil
	})
}

// AllowApp gives the login in appURL what the app needs and nothing more: it reads and writes rows, but cannot change
// tables, and can only add to the evidence. It makes that login the first time. pool belongs to the owner.
func AllowApp(ctx context.Context, pool *pgxpool.Pool, appURL string) error {
	app, err := pgx.ParseConfig(appURL)
	if err != nil {
		return err
	}
	if app.User == pool.Config().ConnConfig.User {
		return errors.New("the app and the owner need different logins")
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `select exists (select from pg_roles where rolname = $1)`, app.User).Scan(&exists); err != nil {
			return err
		}
		verb := "create"
		if exists {
			verb = "alter"
		}
		// These statements take no parameters, so Postgres quotes the values first.
		var login, role string
		if err := tx.QueryRow(ctx, `select format('%s role %I login password %L', $1::text, $2::text, $3::text), quote_ident($2)`, verb, app.User, app.Password).
			Scan(&login, &role); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, login+`;
			revoke create on schema public from public;
			grant usage on schema public to `+role+`;
			grant usage on all sequences in schema public to `+role+`;
			grant select, insert, update, delete on all tables in schema public to `+role+`;
			revoke update, delete on evidence, evidence_stamps from `+role+`;
			revoke insert, update, delete on schema_migrations from `+role)
		return err
	})
}

// Others counts the programs that are connected to the database besides this one.
func Others(ctx context.Context, db DB) (int, error) {
	var n int
	err := db.QueryRow(ctx, `select count(*) from pg_stat_activity where datname = current_database() and pid <> pg_backend_pid()
		and usename is not null and coalesce(backend_type, 'client backend') = 'client backend'`).Scan(&n)
	return n, err
}

// Owns says whether this login could change the tables, or do anything at all as a superuser.
func Owns(ctx context.Context, db DB) (bool, error) {
	var owns bool
	err := db.QueryRow(ctx, `select rolsuper or pg_has_role(current_user, (select relowner from pg_class where oid = 'evidence'::regclass), 'member')
		from pg_roles where rolname = current_user`).Scan(&owns)
	return owns, err
}
