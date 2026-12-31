package connector

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	mssql "github.com/microsoft/go-mssqldb"
	"github.com/microsoft/go-mssqldb/msdsn"
	oracle "github.com/sijms/go-ora/v2"
	oranet "github.com/sijms/go-ora/v2/network"
)

// SQL Server and Azure SQL. The usual comparison there ignores case, so a binary one is used.
var sqlServerDialect = dialect{
	quote: brackets, arg: func(n int, _ string) string { return "@p" + strconv.Itoa(n) },
	text:   func(c string) string { return "convert(nvarchar(max), " + c + ") collate Latin1_General_100_BIN2" },
	same:   func(x, v string) string { return x + " = " + v },
	trim:   func(x string) string { return "ltrim(rtrim(" + x + "))" },
	random: "lower(replace(convert(nvarchar(36), newid()), '-', ''))", cut: "substring", typed: yesAs("1", "0"),
	limit: func(q string, n int) string { return fmt.Sprintf("select top (%d) * from (%s) q", n, q) },
	columns: `select * from (select case when t.schema_id = schema_id() then t.name else schema_name(t.schema_id) + '.' + t.name end as table_name, c.name as column_name,
			y.name as kind, case when y.name in ('nchar', 'nvarchar') and c.max_length > 0 then c.max_length / 2 when c.max_length < 0 then 0 else c.max_length end as length,
			case when c.is_nullable = 0 then 1 else 0 end as required,
			case when exists (select 1 from sys.indexes i join sys.index_columns ic on ic.object_id = i.object_id and ic.index_id = i.index_id
				where i.object_id = t.object_id and i.is_primary_key = 1 and ic.column_id = c.column_id
				and (select count(*) from sys.index_columns n where n.object_id = i.object_id and n.index_id = i.index_id and n.is_included_column = 0) = 1) then 1 else 0 end as is_key,
			coalesce((select min(case when r.schema_id = schema_id() then r.name else schema_name(r.schema_id) + '.' + r.name end + '.' + rc.name)
				from sys.foreign_key_columns f join sys.tables r on r.object_id = f.referenced_object_id
				join sys.columns rc on rc.object_id = r.object_id and rc.column_id = f.referenced_column_id
				where f.parent_object_id = t.object_id and f.parent_column_id = c.column_id), '') as points_to,
			case when c.is_identity = 1 or c.is_computed = 1 then 1 else 0 end as fixed, c.column_id as position
		from sys.tables t join sys.columns c on c.object_id = t.object_id join sys.types y on y.user_type_id = c.user_type_id
		where t.is_ms_shipped = 0) x where 1 = 1 %s order by table_name, position`,
	one:       "and table_name = ?",
	databases: "select name from sys.databases where has_dbaccess(name) = 1 order by name",
	hides:     []string{"master", "model", "msdb", "tempdb"},
	try:       func(q string) string { return q },
}

func openSQLServer(n network, k Kind, dsn string) (opener, address, error) {
	a, err := n.readAddress(dsn, k)
	if err != nil {
		return nil, a, err
	}
	port, err := strconv.ParseUint(a.port, 10, 16)
	if err != nil {
		return nil, a, fmt.Errorf("write the address like this: %s", k.Address)
	}
	cfg := msdsn.Config{Host: a.host, Port: port, User: a.user, Password: a.password, Database: a.path, AppName: "Vowtro (VTO-02)",
		Encryption: msdsn.EncryptionDisabled, DialTimeout: 10 * time.Second, Protocols: []string{"tcp"}, NoTraceID: true}
	if a.tls != "" {
		cfg.Encryption, cfg.TLSConfig, cfg.TrustServerCertificate = msdsn.EncryptionRequired, a.tlsConfig(), a.tls == "skip-verify"
	}
	return func(ctx context.Context) (store, error) {
		c := mssql.NewConnectorConfig(cfg)
		c.Dialer = dialer(n.dial)
		db, err := openDriver(ctx, sql.OpenDB(c), func(err error) error {
			if e, ok := errors.AsType[mssql.Error](err); ok {
				if e.Number == 18456 {
					return fmt.Errorf("the database refused the user %q; check the name and the password", a.user)
				}
				return fmt.Errorf("the database said: %s", e.Message)
			}
			return a.plain(err)
		})
		if err != nil {
			return nil, err
		}
		return &sqlStore{d: &sqlServerDialect, db: db}, nil
	}, a, nil
}

// Oracle writes names in capitals unless they were quoted when the table was made. An empty text is null there.
var oracleDialect = dialect{
	quote: doubled, arg: func(n int, _ string) string { return ":" + strconv.Itoa(n) },
	text:   func(c string) string { return "to_char(" + c + ")" },
	same:   func(x, v string) string { return x + " = " + v },
	digits: func(x string) string { return "regexp_replace(" + x + ", '[^0-9+]', '')" },
	random: "lower(rawtohex(sys_guid()))", typed: func(c Column, v string) (string, bool) {
		if strings.Contains(c.Type, "bool") {
			return yesAs("true", "false")(c, v)
		}
		return yesAs("1", "0")(c, v)
	},
	limit: func(q string, n int) string { return fmt.Sprintf("select * from (%s) where rownum <= %d", q, n) },
	columns: `select * from (select case when c.owner = user then c.table_name else c.owner || '.' || c.table_name end as table_name, c.column_name,
			c.data_type, c.char_length, case when c.nullable = 'N' then 1 else 0 end as required,
			case when exists (select 1 from all_constraints k join all_cons_columns kc on kc.owner = k.owner and kc.constraint_name = k.constraint_name
				where k.constraint_type = 'P' and k.owner = c.owner and k.table_name = c.table_name and kc.column_name = c.column_name
				and (select count(*) from all_cons_columns n where n.owner = k.owner and n.constraint_name = k.constraint_name) = 1) then 1 else 0 end as is_key,
			(select min(case when r.owner = user then '' else r.owner || '.' end || r.table_name || '.' || r.column_name)
				from all_constraints k join all_cons_columns kc on kc.owner = k.owner and kc.constraint_name = k.constraint_name
				join all_cons_columns r on r.owner = k.r_owner and r.constraint_name = k.r_constraint_name and r.position = kc.position
				where k.constraint_type = 'R' and k.owner = c.owner and k.table_name = c.table_name and kc.column_name = c.column_name) as points_to,
			0 as fixed, c.column_id as position
		from all_tab_columns c join all_tables t on t.owner = c.owner and t.table_name = c.table_name join all_users u on u.username = c.owner
		where u.oracle_maintained = 'N' and t.nested = 'NO' and c.table_name not like 'BIN$%') x where 1 = 1 %s order by table_name, position`,
	one: "and table_name = ?",
	try: func(q string) string { return q },
}

func openOracle(n network, k Kind, dsn string) (opener, address, error) {
	a, err := n.readAddress(dsn, k)
	if err != nil {
		return nil, a, err
	}
	port, err := strconv.Atoi(a.port)
	if err != nil || a.path == "" {
		return nil, a, fmt.Errorf("write the address like this: %s", k.Address)
	}
	options := map[string]string{"TIMEOUT": "30", "CONNECT TIMEOUT": "10", "PROGRAM": "vowtro"}
	if a.tls != "" {
		options["SSL"], options["SSL VERIFY"] = "enable", strconv.FormatBool(a.tls == "true")
	}
	return func(ctx context.Context) (store, error) {
		c := oracle.NewConnector(oracle.BuildUrl(a.host, port, a.path, a.user, a.password, options)).(*oracle.OracleConnector)
		c.Dialer(dialer(n.dial))
		if t := a.tlsConfig(); t != nil {
			c.WithTLSConfig(t)
		}
		db, err := openDriver(ctx, sql.OpenDB(c), func(err error) error {
			if e, ok := errors.AsType[*oranet.OracleError](err); ok {
				switch e.ErrCode {
				case 1017:
					return fmt.Errorf("the database refused the user %q; check the name and the password", a.user)
				case 12514, 12505:
					return fmt.Errorf("the server has no service called %q", a.path)
				}
				message, _, _ := strings.Cut(e.Error(), "\n")
				return fmt.Errorf("the database said: %s", message)
			}
			return a.plain(err)
		})
		if err != nil {
			return nil, err
		}
		return &sqlStore{d: &oracleDialect, db: db}, nil
	}, a, nil
}
