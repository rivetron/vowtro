package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"syscall"
)

// maxPeople guards against a wrong match column: one identifier should never select many rows.
const maxPeople = 10

// databaseConfig is for all of them. In MongoDB a table is a collection, and a column is a field such as contact.email.
type databaseConfig struct {
	DSN         string `json:"dsn"`
	MatchColumn string `json:"match_column"`
	KeyColumn   string `json:"key_column"`
	rule
	// IDColumn holds the ID the company's other systems know this person by.
	IDColumn   string `json:"id_column,omitempty"`
	StopColumn string `json:"stop_column,omitempty"`
	StopValue  string `json:"stop_value,omitempty"`
	// StartValue goes into the same column once a person has agreed.
	StartValue string    `json:"start_value,omitempty"`
	Related    []related `json:"related,omitempty"`
}

// related is a table that hangs off the person's. Its action can also be "keep": its rows stay as they are, and only
// lead to other tables.
type related struct {
	rule
	Column string `json:"column"`
	// Via and Key say what Column points at, when that is not the person: a table in this list, and a column in it.
	Via string `json:"via,omitempty"`
	Key string `json:"key,omitempty"`
}

const actionKeep = "keep"

func readDatabaseConfig(raw json.RawMessage) (databaseConfig, error) {
	var c databaseConfig
	if err := decode(raw, &c); err != nil {
		return c, err
	}
	if c.DSN == "" || c.Table == "" || c.MatchColumn == "" || c.KeyColumn == "" {
		return c, errors.New("connection address, table, match column and key column are required")
	}
	if err := c.check(); err != nil {
		return c, err
	}
	if c.handles(c.MatchColumn) == "" {
		return c, errors.New("empty or mask the match column too, or the person can still be found")
	}
	return c, c.checkRelated()
}

func tooMany(n int, done string) error { return &PeopleError{n, done} }

// Records are a person's rows in one table, each one an object with its columns in order.
type Records struct {
	Table string            `json:"table"`
	Rows  []json.RawMessage `json:"rows"`
}

// maxRecords keeps one person's copy small enough to read, and catches a link column that fits everybody.
const maxRecords = 5000

// copied gathers a person's rows. The same table can be related to them in more than one way.
type copied []Records

func (c *copied) add(table string, rows []json.RawMessage) error {
	i := slices.IndexFunc(*c, func(r Records) bool { return r.Table == table })
	if i < 0 {
		*c, i = append(*c, Records{Table: table, Rows: []json.RawMessage{}}), len(*c)
	}
	have := map[string]bool{}
	for _, r := range (*c)[i].Rows {
		have[string(r)] = true
	}
	for _, r := range rows {
		if !have[string(r)] {
			(*c)[i].Rows = append((*c)[i].Rows, r)
		}
	}
	if len((*c)[i].Rows) > maxRecords {
		return fmt.Errorf("more than %d rows in %s point at one person; check the column that links it", maxRecords, table)
	}
	return nil
}

// Column describes one column of a database that is not connected yet. No data is read.
type Column struct {
	Table string `db:"table_name"`
	Name  string `db:"name"`
	Text  bool   `db:"is_text"`
	Bool  bool   `db:"is_bool"`
	// Required means that the column cannot be empty.
	Required bool `db:"required"`
	Key      bool `db:"is_key"`
	// To is the table.column that a foreign key points at.
	To string `db:"points_to"`
	// Type and Length are as the database writes them. Postgres works them out on its own.
	Type   string `db:"-"`
	Length int    `db:"-"`
	// exact is Type before it was made lower case, and code is the number that JDBC gives it.
	exact string
	code  int
	// required can be true where Required is not, for columns that have an empty value of their own.
	required bool
	// fixed columns can never change.
	fixed bool
}

// Place returns the server and the database that an address points at.
func Place(dsn string) (server, database string) {
	k, ok := kindAt(dsn)
	switch {
	case !ok:
		return "", ""
	case k.postgres():
		return placePostgres(dsn)
	case k.ID == "mongodb":
		return placeMongo(dsn)
	}
	_, a, err := k.open(network{allowPrivate: true, bridge: Bridge{URL: "http://bridge"}}, k, dsn)
	if err != nil {
		return "", ""
	}
	return a.server(), a.path
}

// Whole stands for the database of a server that has only one, and no name for it.
const Whole = "(all of it)"

// WithDatabase points an address at another database on the same server.
func WithDatabase(dsn, database string) (string, error) {
	kind, err := KindOf(dsn)
	if err != nil {
		return "", err
	}
	k, _ := FindKind(kind)
	switch {
	case database == Whole:
		return dsn, nil
	case k.postgres():
		return postgresWithDatabase(dsn, database)
	case kind == "mongodb":
		return mongoWithDatabase(dsn, database)
	}
	u, err := url.Parse(strings.TrimSpace(dsn))
	if err != nil {
		return "", fmt.Errorf("write the address like this: %s", k.Address)
	}
	u.Path = "/" + database
	return u.String(), nil
}

// look opens a database that is not on the map yet.
func look(ctx context.Context, k Kind, dsn string, opts Options, do func(store) error) error {
	open, _, err := k.open(network{allowPrivate: opts.AllowPrivateNetworks, bridge: opts.Bridge}, k, dsn)
	if err != nil {
		return err
	}
	s, err := open(ctx)
	if err != nil {
		return err
	}
	defer s.close()
	return do(s)
}

// Databases lists the databases on a server. Postgres also names those this user cannot open; the others do not.
func Databases(ctx context.Context, dsn string, opts Options) (names []string, err error) {
	if dsn, err = opts.fill(dsn, true); err != nil {
		return nil, err
	}
	n := network{allowPrivate: opts.AllowPrivateNetworks}
	kind, err := KindOf(dsn)
	k, _ := FindKind(kind)
	switch {
	case err != nil:
		return nil, err
	case k.postgres():
		return n.postgresDatabases(ctx, dsn)
	case kind == "mongodb":
		return n.mongoDatabases(ctx, dsn)
	}
	_, here := Place(dsn)
	err = look(ctx, k, dsn, opts, func(s store) error {
		names, err = s.databases(ctx)
		if errors.Is(err, errOneDatabase) {
			if names, err = []string{here}, nil; here == "" {
				names[0] = Whole
			}
		}
		return err
	})
	return names, err
}

// Columns lists every column in a database.
func Columns(ctx context.Context, dsn string, opts Options) (columns []Column, err error) {
	if dsn, err = opts.fill(dsn, true); err != nil {
		return nil, err
	}
	n := network{allowPrivate: opts.AllowPrivateNetworks}
	kind, err := KindOf(dsn)
	k, _ := FindKind(kind)
	switch {
	case err != nil:
		return nil, err
	case k.postgres():
		return n.postgresColumns(ctx, dsn)
	case kind == "mongodb":
		return n.mongoColumns(ctx, dsn)
	}
	err = look(ctx, k, dsn, opts, func(s store) error {
		columns, err = s.describe(ctx, "")
		return err
	})
	return guessLinks(columns), err
}

// guessLinks fills in what a column such as customer_id points at, for databases that do not keep that themselves.
func guessLinks(columns []Column) []Column {
	keys := map[string]string{}
	var names []string
	for _, c := range columns {
		if c.To != "" {
			return columns
		}
		if !slices.Contains(names, c.Table) {
			names = append(names, c.Table)
		}
		// A company links its records by an ID of its own, where it has one, and not by what the store calls them.
		own := strings.EqualFold(c.Name, "id")
		if now := keys[c.Table]; c.Key && now == "" || own && (now == "" || now == "_id" || now == neo4jID) || strings.EqualFold(c.Name, "_id") && now == "" {
			keys[c.Table] = c.Name
		}
	}
	for i, c := range columns {
		if to := pointsTo(c, names); to != "" && keys[to] != "" {
			columns[i].To = to + "." + keys[to]
		}
		// A person needs a key to be put on the map, and "id" is one everywhere.
		columns[i].Key = c.Name == keys[c.Table]
	}
	return columns
}

// unreachable says in a sentence why nothing answered at an address, or nothing when that is not the reason.
func unreachable(err error, host, port string) error {
	if e, ok := errors.AsType[*net.DNSError](err); ok {
		if host == "" {
			host = e.Name
		}
		return fmt.Errorf("there is no server called %q", host)
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		if port == "" {
			return errors.New("nothing answers at this address")
		}
		return fmt.Errorf("nothing answers at %s", net.JoinHostPort(host, port))
	}
	return nil
}
