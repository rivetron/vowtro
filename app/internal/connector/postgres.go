package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type postgres struct {
	cfg      databaseConfig
	identity string
	net      network
	lookOnly bool
}

func newPostgres(raw json.RawMessage, opts Options, _ Kind) (Connector, error) {
	net := network{allowPrivate: opts.AllowPrivateNetworks}
	cfg, err := readDatabaseConfig(raw)
	if err != nil {
		return nil, err
	}
	if _, err := net.parse(cfg.DSN); err != nil {
		return nil, err
	}
	return &postgres{cfg: cfg, identity: opts.Identity, net: net, lookOnly: opts.LookOnly}, nil
}

func table(name string) string  { return pgx.Identifier(strings.Split(name, ".")).Sanitize() }
func column(name string) string { return pgx.Identifier{name}.Sanitize() }

func (p *postgres) connect(ctx context.Context) (*pgx.Conn, error) {
	return p.net.postgres(ctx, p.cfg.DSN)
}

// serverFile matches options that read a file on Vowtro's own server.
var serverFile = regexp.MustCompile(`(?i)\b(passfile|servicefile|service|sslcert|sslkey|sslrootcert)\s*=`)

var errAddress = errors.New("write the address of a Postgres database, such as postgres://user:password@host:5432/shop")

// asPostgres lets an address start with the name of a product that speaks the same language, such as cockroachdb://.
func asPostgres(dsn string) string {
	if k, ok := kindAt(dsn); ok && k.postgres() {
		_, rest, _ := strings.Cut(dsn, "://")
		return "postgres://" + rest
	}
	return dsn
}

// parse reads a connection address. Like CheckTarget, it insists on encryption where private networks are
// not allowed.
func (n network) parse(dsn string) (*pgx.ConnConfig, error) {
	if !n.allowPrivate && serverFile.MatchString(dsn) {
		return nil, errors.New("the connection address must not name files on this server")
	}
	cfg, err := pgx.ParseConfig(asPostgres(dsn))
	if err != nil {
		return nil, errAddress
	}
	plain := cfg.TLSConfig == nil || slices.ContainsFunc(cfg.Fallbacks, func(f *pgconn.FallbackConfig) bool { return f.TLSConfig == nil })
	if !n.allowPrivate && plain {
		return nil, errors.New("add sslmode=verify-full to the connection address, or sslmode=require, so that it is encrypted")
	}
	return cfg, nil
}

// plainly says in a sentence why a database could not be opened. The library lists every way it tried.
func plainly(err error, cfg *pgx.ConnConfig) error {
	if err == nil {
		return nil
	}
	if e, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch e.Code {
		case "28P01", "28000":
			return fmt.Errorf("the database refused the user %q; check the name, the password and where it may connect from", cfg.User)
		case "3D000":
			return fmt.Errorf("the server has no database called %q", cfg.Database)
		case "42501":
			return fmt.Errorf("the user %q may not open the database %q", cfg.User, cfg.Database)
		}
		return fmt.Errorf("the database said: %s", e.Message)
	}
	if e := unreachable(err, cfg.Host, strconv.Itoa(int(cfg.Port))); e != nil {
		return e
	}
	return err
}

func (n network) postgres(ctx context.Context, dsn string) (*pgx.Conn, error) {
	cfg, err := n.parse(dsn)
	if err != nil {
		return nil, err
	}
	cfg.ConnectTimeout = 10 * time.Second
	cfg.DialFunc = n.dial
	cfg.RuntimeParams["application_name"] = "vowtro VTO-02"
	cfg.RuntimeParams["client_encoding"] = "UTF8"
	cfg.RuntimeParams["statement_timeout"] = "30000"
	conn, err := pgx.ConnectConfig(ctx, cfg)
	return conn, plainly(err, cfg)
}

// condition is a where clause with one value, $1.
type condition struct {
	sql   string
	value any
	// index is what an index has to be on, to find the rows without reading the whole table.
	index string
}

// among finds the rows whose column holds one of the keys. In the column's own type the comparison can use an index;
// as text it cannot. The rows are the same either way: a key that such a column could not hold is left out.
func among(ctx context.Context, db querier, r rule, name string, keys []string) (condition, error) {
	rows, err := db.Query(ctx, `select t.typname::text from pg_attribute a join pg_type t on t.oid = a.atttypid
		where a.attrelid = $1::text::regclass and a.attname = $2 and not a.attisdropped`, table(r.Table), name)
	if err != nil {
		return condition{}, err
	}
	kinds, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return condition{}, err
	}
	if len(kinds) == 0 {
		return condition{}, fmt.Errorf("%s has no column %s", r.Table, name)
	}
	col := column(name)
	switch kinds[0] {
	case "int2", "int4", "int8":
		return condition{col + " = any($1::bigint[])", wholeNumbers(keys), col}, nil
	case "uuid":
		same := slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return !plainUUID.MatchString(k) })
		return condition{col + " = any($1::uuid[])", same, col}, nil
	case "text", "varchar":
		return condition{col + " = any($1::text[])", keys, col}, nil
	}
	return condition{col + "::text = any($1::text[])", keys, "(" + col + "::text)"}, nil
}

var plainUUID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// wholeNumbers keeps the keys that are written the way a database writes a whole number.
func wholeNumbers(keys []string) []int64 {
	out := []int64{}
	for _, k := range keys {
		if n, err := strconv.ParseInt(k, 10, 64); err == nil && strconv.FormatInt(n, 10) == k {
			out = append(out, n)
		}
	}
	return out
}

// who matches the way identifiers are normalized. Phone formats vary, so only digits are compared.
func (p *postgres) who(ctx context.Context, db querier, value string) (condition, error) {
	tidy := "trim(" + column(p.cfg.MatchColumn) + "::text)"
	switch p.identity {
	case "email":
		tidy = "lower(" + tidy + ")"
	case "phone":
		tidy = "regexp_replace(" + column(p.cfg.MatchColumn) + "::text, '[^0-9+]', '', 'g')"
	default:
		// A number or a UUID has no spaces around it.
		c, err := among(ctx, db, p.cfg.rule, p.cfg.MatchColumn, []string{value})
		if _, text := c.value.([]string); err != nil || !text || strings.Contains(c.sql, "uuid") {
			return c, err
		}
	}
	return condition{tidy + " = $1", value, tidy}, nil
}

func (p *postgres) Test(ctx context.Context) error {
	conn, err := p.connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	// Explaining a statement runs nothing, but proves that every table and column exists and may be used.
	cols := []string{p.cfg.MatchColumn, p.cfg.KeyColumn}
	for _, c := range []string{p.cfg.StopColumn, p.cfg.IDColumn} {
		if c != "" {
			cols = append(cols, c)
		}
	}
	if err := p.explain(ctx, conn, p.cfg.rule, cols); err != nil {
		return err
	}
	for _, r := range p.cfg.Related {
		if err := p.explain(ctx, conn, r.rule, []string{r.Column}); err != nil {
			return err
		}
		if r.Via != "" {
			if err := p.explain(ctx, conn, rule{Table: r.Via, Action: actionKeep}, []string{r.Key}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *postgres) explain(ctx context.Context, conn *pgx.Conn, r rule, cols []string) error {
	for i, c := range cols {
		cols[i] = column(c)
	}
	if _, err := conn.Exec(ctx, fmt.Sprintf("explain select %s from %s", strings.Join(cols, ", "), table(r.Table))); err != nil || p.lookOnly || r.Action == actionKeep {
		return err
	}
	sql, err := change(ctx, conn, r)
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, "explain "+sql+" where false")
	return err
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// change writes the statement that applies a rule, up to its where clause.
func change(ctx context.Context, db querier, r rule) (string, error) {
	if r.Action == "delete" {
		return "delete from " + table(r.Table), nil
	}
	type info struct {
		Type     string `db:"type"`
		Text     bool   `db:"text"`
		Required bool   `db:"required"`
	}
	var sets []string
	for _, c := range slices.Concat(r.ClearColumns, r.MaskColumns) {
		rows, err := db.Query(ctx, `select format_type(a.atttypid, a.atttypmod) as type, t.typcategory = 'S' as text,
			a.attnotnull or t.typnotnull as required from pg_attribute a join pg_type t on t.oid = a.atttypid
			where a.attrelid = $1::text::regclass and a.attname = $2 and not a.attisdropped`, table(r.Table), c)
		if err != nil {
			return "", err
		}
		col, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[info])
		if errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("%s has no column %s", r.Table, c)
		}
		if err != nil {
			return "", err
		}
		value := "null"
		if r.handles(c) == HandleMask {
			if !col.Text {
				return "", fmt.Errorf("%s.%s is not text, so it cannot be masked; empty it instead", r.Table, c)
			}
			// Random, so it says nothing about the person and still fits a column that must be unique.
			// The cast cuts it to the column's length.
			// Products built on an older Postgres have no function for a new UUID.
			value = "('masked-' || md5(random()::text || clock_timestamp()::text))::" + col.Type
		} else if col.Required {
			return "", fmt.Errorf("%s.%s must always have a value, so it cannot be emptied; mask it instead", r.Table, c)
		}
		sets = append(sets, column(c)+" = "+value)
	}
	return fmt.Sprintf("update %s set %s", table(r.Table), strings.Join(sets, ", ")), nil
}

// manyRows is when reading a whole table starts to take long enough to matter.
const manyRows = 10000

// Advice asks Postgres how it would look a person up, and names an index wherever it could only read the whole table.
func (p *postgres) Advice(ctx context.Context) ([]string, error) {
	conn, err := p.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)
	var out []string
	// Nothing is changed, and the setting below ends with the transaction.
	err = pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "set local enable_seqscan = off"); err != nil {
			return err
		}
		look := func(r rule, find func() (condition, error)) error {
			var rows float64
			if err := tx.QueryRow(ctx, "select reltuples::float8 from pg_class where oid = $1::text::regclass", table(r.Table)).Scan(&rows); err != nil || rows < manyRows {
				return err
			}
			c, err := find()
			if err != nil {
				return err
			}
			plan, err := tx.Query(ctx, fmt.Sprintf("explain select 1 from %s where %s", table(r.Table), c.sql), c.value)
			if err != nil {
				return err
			}
			steps, err := pgx.CollectRows(plan, pgx.RowTo[string])
			if err != nil {
				return err
			}
			if strings.Contains(strings.ToLower(strings.Join(steps, "\n")), "seq scan") {
				out = append(out, fmt.Sprintf("create index concurrently on %s (%s);", table(r.Table), c.index))
			}
			return nil
		}
		if err := look(p.cfg.rule, func() (condition, error) { return p.who(ctx, tx, "0") }); err != nil {
			return err
		}
		for _, r := range p.cfg.Related {
			if err := look(r.rule, func() (condition, error) { return among(ctx, tx, r.rule, r.Column, []string{"0"}) }); err != nil {
				return err
			}
		}
		return nil
	})
	return slices.Compact(slices.Sorted(slices.Values(out))), err
}

func (p *postgres) Find(ctx context.Context, c Call) (int, error) {
	conn, err := p.connect(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close(ctx)
	return p.count(ctx, conn, c, "")
}

func (p *postgres) count(ctx context.Context, conn *pgx.Conn, c Call, and string) (int, error) {
	who, err := p.who(ctx, conn, c.Subject.Get(p.identity))
	if err != nil {
		return 0, err
	}
	var n int
	err = conn.QueryRow(ctx, fmt.Sprintf("select count(*) from %s where %s%s", table(p.cfg.Table), who.sql, and), who.value).Scan(&n)
	return n, err
}

// literal lets Postgres convert a value to the column's own type.
func literal(conn *pgx.Conn, value string) (string, error) {
	text, err := conn.PgConn().EscapeString(value)
	return "'" + text + "'", err
}

func (p *postgres) Stop(ctx context.Context, c Call) error {
	if p.cfg.StopColumn == "" {
		return ErrUnsupported
	}
	_, err := p.setUse(ctx, c, p.cfg.StopValue)
	return err
}

func (p *postgres) Start(ctx context.Context, c Call) error {
	if p.cfg.StopColumn == "" || p.cfg.StartValue == "" {
		return ErrUnsupported
	}
	n, err := p.setUse(ctx, c, p.cfg.StartValue)
	if err == nil && n == 0 {
		return ErrUnknown
	}
	return err
}

func (p *postgres) setUse(ctx context.Context, c Call, to string) (int64, error) {
	conn, err := p.connect(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close(ctx)
	value, err := literal(conn, to)
	if err != nil {
		return 0, err
	}
	who, err := p.who(ctx, conn, c.Subject.Get(p.identity))
	if err != nil {
		return 0, err
	}
	tag, err := conn.Exec(ctx, fmt.Sprintf("update %s set %s = %s where %s",
		table(p.cfg.Table), column(p.cfg.StopColumn), value, who.sql), who.value)
	return tag.RowsAffected(), err
}

func (p *postgres) InUse(ctx context.Context, c Call) (int, error) {
	if p.cfg.StopColumn == "" {
		return 0, ErrUnsupported
	}
	conn, err := p.connect(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close(ctx)
	value, err := literal(conn, p.cfg.StopValue)
	if err != nil {
		return 0, err
	}
	return p.count(ctx, conn, c, fmt.Sprintf(" and %s is distinct from %s", column(p.cfg.StopColumn), value))
}

// reader is a connection or a transaction.
type reader interface {
	querier
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// keys returns the key of each person who matches. Locking keeps them as they are until the transaction ends.
func (p *postgres) keys(ctx context.Context, db reader, c Call, done string, lock bool) ([]string, error) {
	who, err := p.who(ctx, db, c.Subject.Get(p.identity))
	if err != nil {
		return nil, err
	}
	sql := "select distinct %s::text from %s where %s limit " + strconv.Itoa(maxPeople+1)
	if lock {
		sql = "select %s::text from %s where %s for update"
	}
	rows, err := db.Query(ctx, fmt.Sprintf(sql, column(p.cfg.KeyColumn), table(p.cfg.Table), who.sql), who.value)
	if err != nil {
		return nil, err
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	// A table keyed by the person's ID, such as payments, has many rows for one person.
	slices.Sort(keys)
	if keys = slices.Compact(keys); len(keys) > maxPeople {
		return nil, tooMany(len(keys), done)
	}
	return keys, nil
}

func (p *postgres) steps(ctx context.Context, db reader, person []string) ([]step, error) {
	return p.cfg.steps(person, func(from step, name string) ([]string, error) {
		theirs, err := among(ctx, db, from.rule, from.Column, from.keys)
		if err != nil {
			return nil, err
		}
		col := column(name)
		rows, err := db.Query(ctx, fmt.Sprintf("select distinct %s::text from %s where %s and %s is not null limit %d",
			col, table(from.Table), theirs.sql, col, maxRecords+1), theirs.value)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[string])
	})
}

func (p *postgres) counter(ctx context.Context, db reader) func(step) (int, error) {
	return func(s step) (n int, err error) {
		theirs, err := among(ctx, db, s.rule, s.Column, s.keys)
		if err != nil {
			return 0, err
		}
		return n, db.QueryRow(ctx, fmt.Sprintf("select count(*) from %s where %s", table(s.Table), theirs.sql), theirs.value).Scan(&n)
	}
}

// sameMoment makes every table look as it did when the transaction began.
var sameMoment = pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}

func (p *postgres) Plan(ctx context.Context, c Call) (out []Part, err error) {
	conn, err := p.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)
	err = pgx.BeginTxFunc(ctx, conn, sameMoment, func(tx pgx.Tx) error {
		keys, err := p.keys(ctx, tx, c, "deleted", false)
		if err != nil {
			return err
		}
		steps, err := p.steps(ctx, tx, keys)
		if err == nil {
			out, err = p.cfg.parts(steps, p.counter(ctx, tx))
		}
		return err
	})
	return out, err
}

func (p *postgres) Delete(ctx context.Context, c Call) (int, error) {
	conn, err := p.connect(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close(ctx)

	total := 0
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		keys, err := p.keys(ctx, tx, c, "deleted", true)
		if err != nil || len(keys) == 0 {
			return err
		}
		steps, err := p.steps(ctx, tx, keys)
		if err != nil {
			return err
		}
		if err := p.cfg.guard(c, steps, p.counter(ctx, tx)); err != nil {
			return err
		}
		for _, s := range steps {
			if s.Action == actionKeep || len(s.keys) == 0 {
				continue
			}
			sql, err := change(ctx, tx, s.rule)
			if err != nil {
				return err
			}
			theirs, err := among(ctx, tx, s.rule, s.Column, s.keys)
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, sql+" where "+theirs.sql, theirs.value)
			if err != nil {
				return err
			}
			total += int(tag.RowsAffected())
		}
		return nil
	})
	return total, err
}

func (p *postgres) Match(ctx context.Context, key []byte, hashes [][]byte) ([]Subject, error) {
	conn, err := p.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)
	col := column(p.cfg.MatchColumn)
	rows, err := conn.Query(ctx, fmt.Sprintf("select %s::text from %s where %s is not null", col, table(p.cfg.Table), col))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []Subject
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		if contains(hashes, MatchHash(key, p.identity, value)) {
			found = append(found, SubjectFrom(p.identity, value))
		}
	}
	return found, rows.Err()
}

// OwnIDs returns the IDs the company's other systems know this person by.
func (p *postgres) OwnIDs(ctx context.Context, c Call) ([]string, error) {
	if p.cfg.IDColumn == "" || c.Subject.Get(p.identity) == "" {
		return nil, ErrUnsupported
	}
	conn, err := p.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)
	who, err := p.who(ctx, conn, c.Subject.Get(p.identity))
	if err != nil {
		return nil, err
	}
	col := column(p.cfg.IDColumn)
	rows, err := conn.Query(ctx, fmt.Sprintf("select distinct %s::text from %s where %s and %s is not null limit %d",
		col, table(p.cfg.Table), who.sql, col, maxPeople), who.value)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (p *postgres) Read(ctx context.Context, c Call) ([]Records, error) {
	conn, err := p.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)
	var out copied
	// One transaction, so that all tables are from the same moment.
	err = pgx.BeginTxFunc(ctx, conn, sameMoment, func(tx pgx.Tx) error {
		keys, err := p.keys(ctx, tx, c, "copied", false)
		if err != nil || len(keys) == 0 {
			return err
		}
		steps, err := p.steps(ctx, tx, keys)
		if err != nil {
			return err
		}
		for _, r := range slices.Backward(steps) {
			if len(r.keys) == 0 {
				continue
			}
			theirs, err := among(ctx, tx, r.rule, r.Column, r.keys)
			if err != nil {
				return err
			}
			rows, err := tx.Query(ctx, fmt.Sprintf("select row_to_json(t)::text from %s t where %s limit %d", table(r.Table), theirs.sql, maxRecords+1), theirs.value)
			if err != nil {
				return err
			}
			found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (json.RawMessage, error) {
				var text string
				err := row.Scan(&text)
				return json.RawMessage(text), err
			})
			if err != nil {
				return err
			}
			if err := out.add(r.Table, found); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// Fields reads Postgres's own catalog, which also lists tables this user cannot open. Those are the
// ones most easily missed.
func (p *postgres) Fields(ctx context.Context) ([]Field, error) {
	conn, err := p.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)
	// Tables that live in another database count here too.
	columns, err := columnsOf(ctx, conn, "'r', 'p', 'f'")
	if err != nil {
		return nil, err
	}
	var usual string
	if err := conn.QueryRow(ctx, "select coalesce(current_schema()::text, 'public')").Scan(&usual); err != nil {
		return nil, err
	}
	full := func(name string) string {
		if usual != "public" && !strings.Contains(name, ".") {
			return usual + "." + name
		}
		return strings.TrimPrefix(name, "public.")
	}
	cfg := p.cfg
	cfg.Table, cfg.Related = full(cfg.Table), slices.Clone(cfg.Related)
	for i, r := range cfg.Related {
		cfg.Related[i].Table = full(r.Table)
		if r.Via != "" {
			cfg.Related[i].Via = full(r.Via)
		}
	}
	return fieldsOf(columns, cfg), nil
}
