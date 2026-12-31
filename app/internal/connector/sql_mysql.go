package connector

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	driver "github.com/go-sql-driver/mysql"
)

func backticks(name string) string { return "`" + strings.ReplaceAll(name, "`", "``") + "`" }
func doubled(name string) string   { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
func brackets(name string) string  { return "[" + strings.ReplaceAll(name, "]", "]]") + "]" }

func question(int, string) string { return "?" }

func endLimit(query string, n int) string { return query + " limit " + strconv.Itoa(n) }

// yesAs writes yes and no the way a database keeps them, and leaves numbers without quotes.
func yesAs(yes, no string) func(Column, string) (string, bool) {
	return func(c Column, v string) (string, bool) {
		if !c.Bool && !numberType(c.Type) {
			return "", false
		}
		switch strings.ToLower(v) {
		case "true":
			return yes, true
		case "false":
			return no, true
		}
		if _, err := strconv.ParseFloat(v, 64); err != nil {
			return "", false
		}
		return v, true
	}
}

const mysqlColumns = `
	select c.table_name, c.column_name, case when lower(c.column_type) in ('tinyint(1)', 'bit(1)') then lower(c.column_type) else lower(c.data_type) end,
		coalesce(c.character_maximum_length, 0), c.is_nullable = 'NO',
		exists (select 1 from information_schema.key_column_usage k where k.table_schema = c.table_schema and k.table_name = c.table_name
			and k.constraint_name = 'PRIMARY' and k.column_name = c.column_name)
			and (select count(*) from information_schema.key_column_usage k where k.table_schema = c.table_schema
				and k.table_name = c.table_name and k.constraint_name = 'PRIMARY') = 1,
		coalesce((select min(concat(k.referenced_table_name, '.', k.referenced_column_name)) from information_schema.key_column_usage k
			where k.table_schema = c.table_schema and k.table_name = c.table_name and k.column_name = c.column_name
				and k.referenced_table_schema = c.table_schema), ''), 0
	from information_schema.columns c join information_schema.tables t on t.table_schema = c.table_schema and t.table_name = c.table_name
	where c.table_schema = database() and t.table_type = 'BASE TABLE' %s order by c.table_name, c.ordinal_position`

// mysqlDialect works with MySQL 8, MariaDB and TiDB. The usual comparison in MySQL ignores accents, so it would take
// josé@ for jose@; comparing bytes does not.
var mysqlDialect = dialect{
	quote: backticks, whole: true, arg: question,
	text: func(c string) string { return "convert(" + c + " using utf8mb4)" },
	key:  func(c string) string { return "hex(cast(" + c + " as binary))" }, // a key can be a packed UUID
	unkey: func(k string) string {
		b, _ := hex.DecodeString(k)
		return string(b)
	},
	digits: func(x string) string { return "regexp_replace(" + x + ", '[^0-9+]', '')" },
	same:   func(x, v string) string { return "cast(" + x + " as binary) = cast(" + v + " as binary)" },
	random: "md5(concat(rand(), uuid()))", typed: yesAs("1", "0"), limit: endLimit,
	columns: mysqlColumns, one: "and c.table_name = ?",
	// Some servers start with an empty one called test.
	databases: "select schema_name from information_schema.schemata where schema_name <> 'test' or schema_name in (select table_schema from information_schema.tables) order by schema_name",
	hides:     []string{"information_schema", "mysql", "performance_schema", "sys", "metrics_schema", "__internal_schema", "_statistics_", "oceanbase"},
	effects:   mysqlEffects,
	try:       func(q string) string { return "explain " + q },
	value:     mysqlValue,
}

// dorisDialect is for the warehouses that speak MySQL's protocol. They compare bytes already and have no binary type.
var dorisDialect = func() dialect {
	d := mysqlDialect
	d.text = func(c string) string { return "cast(" + c + " as string)" }
	d.key, d.unkey, d.same = nil, nil, func(x, v string) string { return x + " = " + v }
	d.effects, d.uncounted, d.try = "", true, func(q string) string { return "explain " + q }
	d.columns = `select c.table_name, c.column_name, lower(c.data_type), coalesce(c.character_maximum_length, 0), c.is_nullable = 'NO',
		c.column_key in ('PRI', 'UNI'), '', c.column_key in ('PRI', 'UNI')
		from information_schema.columns c where c.table_schema = database() %s order by c.table_name, c.ordinal_position`
	return d
}()

func openMySQL(n network, k Kind, dsn string) (opener, address, error) {
	a, err := n.readAddress(dsn, k)
	if err != nil {
		return nil, a, err
	}
	cfg := driver.NewConfig()
	cfg.User, cfg.Passwd, cfg.Net, cfg.Addr, cfg.DBName = a.user, a.password, "tcp", a.hostPort(), a.path
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 10*time.Second, 30*time.Second, 30*time.Second
	cfg.DialFunc = n.dial
	cfg.Logger = &driver.NopLogger{}
	if cfg.TLS = a.tlsConfig(); cfg.TLS == nil {
		cfg.TLSConfig = "preferred"
	}
	// Matching rows count, even when they already hold the value.
	cfg.ClientFoundRows = true
	d := &mysqlDialect
	if k.ID == "doris" || k.ID == "starrocks" {
		d = &dorisDialect
		cfg.InterpolateParams = true
	} else {
		// Without strict mode the server would cut or guess a value that does not fit, and say nothing.
		cfg.Params = map[string]string{"sql_mode": "'STRICT_ALL_TABLES,NO_ENGINE_SUBSTITUTION'", "innodb_lock_wait_timeout": "20"}
	}
	return func(ctx context.Context) (store, error) {
		if a.path == "" {
			return nil, fmt.Errorf("name the database in the address, such as %s", k.Address)
		}
		c, err := driver.NewConnector(cfg)
		if err != nil {
			return nil, err
		}
		db, err := openDriver(ctx, sql.OpenDB(c), func(err error) error { return plainlyMySQL(err, a) })
		if err != nil {
			return nil, err
		}
		return &sqlStore{d: d, db: db}, nil
	}, a, nil
}

func plainlyMySQL(err error, a address) error {
	if e, ok := errors.AsType[*driver.MySQLError](err); ok {
		switch e.Number {
		case 1045, 1698:
			return fmt.Errorf("the database refused the user %q; check the name, the password and where it may connect from", a.user)
		case 1049:
			return fmt.Errorf("the server has no database called %q", a.path)
		case 1044:
			return fmt.Errorf("the user %q may not open the database %q", a.user, a.path)
		}
		return fmt.Errorf("the database said: %s", e.Message)
	}
	if errors.Is(err, driver.ErrNoTLS) {
		return errors.New("the database does not offer an encrypted connection")
	}
	return a.plain(err)
}

func mysqlValue(kind string, value any) json.RawMessage {
	v, ok := value.([]byte)
	switch {
	case !ok || v == nil:
		return nil
	case kind == "BIT" && len(v) <= 8:
		var n uint64
		for _, b := range v {
			n = n<<8 | uint64(b)
		}
		return strconv.AppendUint(nil, n, 10)
	case (strings.HasSuffix(kind, "INT") || kind == "FLOAT" || kind == "DOUBLE" || kind == "JSON") && json.Valid(v):
		return bytes.Clone(v)
	}
	return nil
}
