// Package core holds Vowtro's rules. HTTP, jobs and MCP all go through it.
package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/crypt"
	"github.com/rivetron/vowtro/internal/store"
)

type Core struct {
	db   database
	cfg  config.Config
	keys *crypt.Keys
	http *http.Client
	log  *slog.Logger
	sink Sink
}

// database is the pool, or inside a transaction, that transaction.
type database interface {
	store.DB
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Sink receives batches of usage events. Sending the same batch twice must be harmless.
type Sink interface {
	Send(ctx context.Context, batchID string, events []UsageEvent) error
}

func New(db *pgxpool.Pool, cfg config.Config, keys *crypt.Keys, sink Sink, log *slog.Logger) *Core {
	return &Core{db: db, cfg: cfg, keys: keys, sink: sink, log: log, http: connector.Client(cfg.AllowPrivateNetworks)}
}

func (c *Core) Ping(ctx context.Context) error {
	_, err := c.db.Exec(ctx, `select 1`)
	return err
}

// tx hands fn a Core that does everything in the transaction. With the outer one, each transaction could wait for a
// second connection, and a few at the same time would wait for each other for ever.
func (c *Core) tx(ctx context.Context, fn func(c *Core, tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, c.db, func(tx pgx.Tx) error {
		inside := *c
		inside.db = tx
		return fn(&inside, tx)
	})
}

// Error is safe to show to the caller.
type Error struct {
	Status  int
	Message string
	// Code tells the app apart cases that have the same status.
	Code string
}

func (e *Error) Error() string { return e.Message }

func invalid(format string, args ...any) error {
	return &Error{Status: http.StatusBadRequest, Message: fmt.Sprintf(format, args...)}
}
func conflict(format string, args ...any) error {
	return &Error{Status: http.StatusConflict, Message: fmt.Sprintf(format, args...)}
}

var ErrNotFound = &Error{Status: http.StatusNotFound, Message: "not found"}

// known turns database errors a caller can cause into clear messages.
func known(err error, duplicate string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pg.Code {
		case "23505":
			return conflict("%s", duplicate)
		case "23503":
			return conflict("this refers to something that does not exist or is still in use")
		case "23514", "22P02", "22007", "22008":
			return invalid("one of the values is not allowed")
		}
	}
	return err
}

// Actor is who did something, as shown in the evidence.
type Actor struct {
	ID   string
	Name string
}

var System = Actor{Name: "Vowtro"}

func one[T any](ctx context.Context, db store.DB, sql string, args ...any) (T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		var zero T
		return zero, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[T])
}

func many[T any](ctx context.Context, db store.DB, sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[T])
	if out == nil {
		out = []T{}
	}
	return out, err
}

func required(name, value string, limit int) error {
	if strings.TrimSpace(value) == "" {
		return invalid("%s is required", name)
	}
	if len(value) > limit {
		return invalid("%s is too long", name)
	}
	return nil
}
