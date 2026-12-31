package connector

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// dialect is what differs between SQL databases. Every function takes and returns pieces of SQL.
type dialect struct {
	quote func(name string) string
	// whole keeps a table name with a dot in one piece, for databases without schemas.
	whole bool
	// arg writes the nth value, counted from one. Without it, values are written into the statement by literal.
	arg     func(n int, kind string) string
	literal func(s string) string
	// text reads a column as text. key does the same for comparing keys, where it can differ from text.
	text, key func(col string) string
	// unkey turns what key gives back into the text it came from. Without it, they are the same.
	unkey func(key string) string
	// digits keeps only the digits and + of a phone number.
	digits func(expr string) string
	// same compares two pieces of text exactly, whatever the usual comparison of the database is.
	same func(expr, value string) string
	// lower and trim are only set where the usual functions are missing or ignore letters outside English.
	lower, trim func(expr string) string
	// random is new text for each row, 32 characters long. join puts two pieces of text together, and cut is the name of
	// the function that takes a part of one.
	random string
	join   func(a, b string) string
	cut    string
	// columns lists table, column, type, length, required, key, the table.column it points at, and whether it can never
	// change. It has a %s where one adds a condition for a single table.
	columns   string
	one       string
	databases string
	// effects lists what the server does by itself when rows go: the table, the one that follows, how, and any trigger.
	effects string
	// hides are databases that come with the server.
	hides []string
	// typed marks a value for a column that is not text. Without it, the value goes in as text.
	typed func(c Column, value string) (string, bool)
	// blank empties a column that cannot hold null. It is empty where that is impossible.
	blank  func(c Column) string
	limit  func(query string, n int) string
	update func(table, set, where string) string
	remove func(table, where string) string
	// uncounted databases do not say how many rows changed, so Vowtro counts them first.
	uncounted bool
	noDelete  bool
	// try proves a right without changing anything. It gets a statement that would change no rows.
	try func(statement string) string
	// value reads a value the driver returns in a form of its own. It returns nil to leave it to jsonValue.
	value func(kind string, v any) json.RawMessage
}

// runner sends statements. Drivers and HTTP services differ only here.
type runner interface {
	each(ctx context.Context, query string, args []any, visit func(cols []heading, row []any) error) error
	exec(ctx context.Context, query string, args []any) (int, error)
	// begin returns nil when there are no transactions.
	begin(ctx context.Context) (runner, func(commit bool) error, error)
	close()
}

// heading is a column of a result.
type heading struct{ name, kind string }

type sqlStore struct {
	d  *dialect
	db runner
}

func (s *sqlStore) close() { s.db.close() }

func (s *sqlStore) table(name string) string {
	if s.d.whole {
		return s.d.quote(name)
	}
	parts := strings.Split(name, ".")
	for i := range parts {
		parts[i] = s.d.quote(parts[i])
	}
	return strings.Join(parts, ".")
}

// statement collects values next to the SQL that uses them.
type statement struct {
	d    *dialect
	args []any
}

func (q *statement) arg(value string) string { return q.typed(value, "") }

func (q *statement) typed(value, kind string) string {
	if q.d.arg == nil {
		return q.d.literal(value)
	}
	q.args = append(q.args, value)
	return q.d.arg(len(q.args), kind)
}

func quoteLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// backslashLiteral is for databases where a backslash inside quotes also means something.
func backslashLiteral(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(s) + "'"
}

// plainDigits drops what people type between the digits of a phone number, for databases without regular expressions.
func plainDigits(expr string) string {
	for _, c := range []string{" ", "-", "(", ")", ".", "/"} {
		expr = "replace(" + expr + ", '" + c + "', '')"
	}
	return expr
}

func (s *sqlStore) tidy(identity, col string) string {
	call := func(f func(string) string, name, x string) string {
		if f != nil {
			return f(x)
		}
		return name + "(" + x + ")"
	}
	col = s.d.text(col)
	switch identity {
	case "email":
		return call(s.d.lower, "lower", call(s.d.trim, "trim", col))
	case "phone":
		if s.d.digits != nil {
			return s.d.digits(col)
		}
		return plainDigits(col)
	}
	return call(s.d.trim, "trim", col)
}

func (s *sqlStore) key(col string) string {
	if s.d.key != nil {
		return s.d.key(col)
	}
	return s.d.text(col)
}

// part is the first n characters of new random text.
func (s *sqlStore) part(n int) string {
	if n == 32 {
		return s.d.random
	}
	cut := s.d.cut
	if cut == "" {
		cut = "substr"
	}
	return fmt.Sprintf("%s(%s, 1, %d)", cut, s.d.random, n)
}

// value writes a setting's new value for its column.
func (s *sqlStore) value(q *statement, x setting) string {
	switch x.handling {
	case HandleMask:
		// Random, so it says nothing about the person and still fits a column that must be unique.
		room := 32
		if n := x.column.Length; n > 0 && n < len("masked-")+32 {
			if room = n - len("masked-"); room < 8 {
				return s.part(min(n, 32))
			}
		}
		if s.d.join != nil {
			return s.d.join("'masked-'", s.part(room))
		}
		return "concat('masked-', " + s.part(room) + ")"
	case HandleEmpty:
		if s.d.blank != nil && x.column.required {
			return s.d.blank(x.column)
		}
		return "null"
	}
	if s.d.typed != nil {
		if v, ok := s.d.typed(x.column, x.value); ok {
			return v
		}
	}
	return q.typed(x.value, x.column.Type)
}

func (s *sqlStore) where(q *statement, w where) string {
	col := s.d.quote(w.column)
	var out string
	if w.identity != "" {
		out = s.d.same(s.tidy(w.identity, col), q.arg(w.values[0]))
	} else {
		out = s.among(q, col, w)
	}
	if w.except != nil {
		c := s.d.quote(w.except.column.Name)
		out += " and (" + c + " is null or " + c + " <> " + s.value(q, *w.except) + ")"
	}
	return out
}

var (
	exactNumber = regexp.MustCompile(`^(nullable\()?(tiny|small|medium|big|u)?(int|integer|number|numeric|decimal)`)
	shortNumber = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})$`)
	plainText   = regexp.MustCompile(`^[ -~]+$`)
)

// among compares a column with keys. An index only helps where the column is compared as it is, and not after it was
// turned into text.
func (s *sqlStore) among(q *statement, col string, w where) string {
	in := func(col string, values []string) string {
		parts := make([]string, len(values))
		for i, v := range values {
			parts[i] = q.arg(v)
		}
		return col + " in (" + strings.Join(parts, ", ") + ")"
	}
	plain := slices.Clone(w.values)
	if s.d.unkey != nil {
		for i, v := range plain {
			plain[i] = s.d.unkey(v)
		}
	}
	all := func(like *regexp.Regexp) bool {
		return !slices.ContainsFunc(plain, func(v string) bool { return !like.MatchString(v) })
	}
	switch {
	case exactNumber.MatchString(w.kind) && all(shortNumber):
		// Only digits, so they can be written into the statement as numbers.
		return col + " in (" + strings.Join(plain, ", ") + ")"
	case (strings.Contains(w.kind, "char") || strings.Contains(w.kind, "string")) && all(plainText):
		// The database may take "a" and "A" for the same text, so the exact comparison decides.
		return in(col, plain) + " and " + in(s.key(col), w.values)
	}
	return in(s.key(col), w.values)
}

func (s *sqlStore) each(ctx context.Context, table, name string, visit func(string)) error {
	col := s.d.quote(name)
	return s.db.each(ctx, "select "+s.d.text(col)+" from "+s.table(table)+" where "+col+" is not null", nil,
		func(_ []heading, row []any) error {
			visit(textOfValue(row[0]))
			return nil
		})
}

func (s *sqlStore) one(ctx context.Context, query string, args []any) (string, error) {
	out := ""
	err := s.db.each(ctx, query, args, func(_ []heading, row []any) error {
		out = textOfValue(row[0])
		return nil
	})
	return out, err
}

func (s *sqlStore) count(ctx context.Context, table string, w where) (int, error) {
	q := statement{d: s.d}
	n, err := s.one(ctx, "select count(*) from "+s.table(table)+" where "+s.where(&q, w), q.args)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(n)
}

func (s *sqlStore) distinct(ctx context.Context, table, name string, exact bool, w where, limit int) ([]string, error) {
	q := statement{d: s.d}
	col := s.d.quote(name)
	expr := s.d.text(col)
	if exact {
		expr = s.key(col)
	}
	query := "select distinct " + expr + " as v from " + s.table(table) + " where " + s.where(&q, w) + " and " + col + " is not null"
	var out []string
	err := s.db.each(ctx, s.d.limit(query, limit), q.args, func(_ []heading, row []any) error {
		if v := textOfValue(row[0]); v != "" {
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

func (s *sqlStore) rows(ctx context.Context, table string, w where, limit int) ([]json.RawMessage, error) {
	q := statement{d: s.d}
	var out []json.RawMessage
	err := s.db.each(ctx, s.d.limit("select * from "+s.table(table)+" where "+s.where(&q, w), limit), q.args,
		func(cols []heading, row []any) error {
			var b bytes.Buffer
			b.WriteByte('{')
			for i, c := range cols {
				if i > 0 {
					b.WriteByte(',')
				}
				name, err := json.Marshal(c.name)
				if err != nil {
					return err
				}
				b.Write(name)
				b.WriteByte(':')
				if s.d.value != nil {
					if v := s.d.value(c.kind, row[i]); v != nil {
						b.Write(v)
						continue
					}
				}
				value, err := jsonValue(row[i])
				if err != nil {
					return err
				}
				b.Write(value)
			}
			b.WriteByte('}')
			out = append(out, b.Bytes())
			return nil
		})
	return out, err
}

// jsonValue writes what a driver returned the way a person would.
func jsonValue(v any) ([]byte, error) {
	switch x := v.(type) {
	case []byte:
		if x == nil {
			return []byte("null"), nil
		}
		if !utf8.Valid(x) {
			if len(x) > 32 {
				return json.Marshal(fmt.Sprintf("(%d bytes that are not text)", len(x)))
			}
			return json.Marshal(hex.EncodeToString(x))
		}
		return json.Marshal(string(x))
	case float64:
		b, err := json.Marshal(x)
		if err != nil {
			return json.Marshal(fmt.Sprint(x))
		}
		return b, nil
	case time.Time:
		if h, m, s := x.Clock(); h+m+s+x.Nanosecond() == 0 {
			return json.Marshal(x.Format(time.DateOnly))
		}
		return json.Marshal(x)
	case fmt.Stringer:
		if _, own := v.(json.Marshaler); !own {
			return json.Marshal(x.String())
		}
	}
	return json.Marshal(v)
}

func textOfValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	}
	return fmt.Sprint(v)
}

func (s *sqlStore) apply(ctx context.Context, table string, w where, write func(q *statement) string) (int, error) {
	q := statement{d: s.d}
	query := write(&q)
	if !s.d.uncounted {
		return s.db.exec(ctx, query, q.args)
	}
	n, err := s.count(ctx, table, w)
	if err != nil || n == 0 {
		return 0, err
	}
	_, err = s.db.exec(ctx, query, q.args)
	return n, err
}

func (s *sqlStore) updating(q *statement, table string, set []setting, where func() string) string {
	parts := make([]string, len(set))
	for i, x := range set {
		parts[i] = s.d.quote(x.column.Name) + " = " + s.value(q, x)
	}
	if s.d.update != nil {
		return s.d.update(s.table(table), strings.Join(parts, ", "), where())
	}
	return "update " + s.table(table) + " set " + strings.Join(parts, ", ") + " where " + where()
}

func (s *sqlStore) removing(table, where string) string {
	if s.d.remove != nil {
		return s.d.remove(s.table(table), where)
	}
	return "delete from " + s.table(table) + " where " + where
}

func (s *sqlStore) change(ctx context.Context, table string, set []setting, w where) (int, error) {
	return s.apply(ctx, table, w, func(q *statement) string {
		return s.updating(q, table, set, func() string { return s.where(q, w) })
	})
}

func (s *sqlStore) remove(ctx context.Context, table string, w where) (int, error) {
	if s.d.noDelete {
		return 0, ErrUnsupported
	}
	return s.apply(ctx, table, w, func(q *statement) string { return s.removing(table, s.where(q, w)) })
}

func (s *sqlStore) probe(ctx context.Context, r rule) error {
	if r.Action == "delete" && s.d.noDelete {
		return errNoDelete
	}
	if s.d.try == nil {
		return nil
	}
	q := statement{d: s.d}
	query := s.removing(r.Table, "1 = 0")
	if r.Action != "delete" {
		columns, err := s.describe(ctx, r.Table)
		if err != nil {
			return err
		}
		set, err := settings(columns, r)
		if err != nil {
			return err
		}
		query = s.updating(&q, r.Table, set, func() string { return "1 = 0" })
	}
	inside, end, err := s.db.begin(ctx)
	if err != nil {
		return err
	}
	if inside == nil {
		_, err = s.db.exec(ctx, s.d.try(query), q.args)
		return err
	}
	// Taken back whatever happens, because a trigger can fire even when no row changes.
	_, err = inside.exec(ctx, s.d.try(query), q.args)
	return errors.Join(err, end(false))
}

func (s *sqlStore) describe(ctx context.Context, table string) ([]Column, error) {
	q := statement{d: s.d}
	only := ""
	if table != "" {
		only = strings.ReplaceAll(s.d.one, "?", q.arg(table))
	}
	var out []Column
	err := s.db.each(ctx, strings.Replace(s.d.columns, "%s", only, 1), q.args, func(_ []heading, row []any) error {
		yes := func(i int) bool {
			v := strings.ToLower(textOfValue(row[i]))
			return v == "1" || v == "true" || v == "yes" || v == "t"
		}
		c := Column{Table: textOfValue(row[0]), Name: textOfValue(row[1]), exact: textOfValue(row[2]), Type: strings.ToLower(textOfValue(row[2])),
			required: yes(4), Key: yes(5), To: textOfValue(row[6]), fixed: yes(7)}
		c.Length, _ = strconv.Atoi(textOfValue(row[3]))
		c.Text, c.Bool = textType(c.Type), strings.Contains(c.Type, "bool") || c.Type == "bit" || c.Type == "tinyint(1)" || c.Type == "bit(1)"
		c.Required = c.required && (s.d.blank == nil || s.d.blank(c) == "")
		out = append(out, c)
		return nil
	})
	return out, err
}

func textType(kind string) bool {
	if strings.HasPrefix(kind, "array") || strings.HasPrefix(kind, "map") || strings.HasPrefix(kind, "tuple") || strings.HasPrefix(kind, "struct") {
		return false
	}
	return strings.Contains(kind, "char") || strings.Contains(kind, "text") || strings.Contains(kind, "string") || strings.Contains(kind, "clob")
}

func (s *sqlStore) databases(ctx context.Context) ([]string, error) {
	if s.d.databases == "" {
		return nil, errOneDatabase
	}
	var out []string
	err := s.db.each(ctx, s.d.databases, nil, func(_ []heading, row []any) error {
		name := textOfValue(row[0])
		for _, h := range s.d.hides {
			if strings.EqualFold(h, name) {
				return nil
			}
		}
		out = append(out, name)
		return nil
	})
	return out, err
}

var errOneDatabase = errors.New("this kind of address leads to one database; add it as a system")

func (s *sqlStore) atomically(ctx context.Context, steps func(store) error) error {
	inside, end, err := s.db.begin(ctx)
	if err != nil {
		return err
	}
	if inside == nil {
		return steps(s)
	}
	err = steps(&sqlStore{d: s.d, db: inside})
	return errors.Join(err, end(err == nil))
}

// driverRunner is for databases with a Go driver.
type driverRunner struct {
	db interface {
		QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
		ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	}
	pool *sql.DB
	// plain says in a sentence what a driver's error means.
	plain func(error) error
}

func openDriver(ctx context.Context, pool *sql.DB, plain func(error) error) (*driverRunner, error) {
	pool.SetMaxOpenConns(1)
	if err := pool.PingContext(ctx); err != nil {
		pool.Close()
		return nil, plain(err)
	}
	return &driverRunner{db: pool, pool: pool, plain: plain}, nil
}

func (r *driverRunner) close() { r.pool.Close() }

func (r *driverRunner) each(ctx context.Context, query string, args []any, visit func([]heading, []any) error) error {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return r.plain(err)
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		return r.plain(err)
	}
	cols := make([]heading, len(types))
	for i, t := range types {
		cols[i] = heading{t.Name(), t.DatabaseTypeName()}
	}
	for rows.Next() {
		row, into := make([]any, len(types)), make([]any, len(types))
		for i := range row {
			into[i] = &row[i]
		}
		if err := rows.Scan(into...); err != nil {
			return r.plain(err)
		}
		if err := visit(cols, row); err != nil {
			return err
		}
	}
	return r.plain(rows.Err())
}

func (r *driverRunner) exec(ctx context.Context, query string, args []any) (int, error) {
	done, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, r.plain(err)
	}
	n, err := done.RowsAffected()
	return int(n), err
}

func (r *driverRunner) begin(ctx context.Context) (runner, func(bool) error, error) {
	tx, err := r.pool.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, r.plain(err)
	}
	return &driverRunner{db: tx, pool: r.pool, plain: r.plain}, func(commit bool) error {
		if commit {
			return r.plain(tx.Commit())
		}
		return r.plain(tx.Rollback())
	}, nil
}
