package connector

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// webRunner is for databases that take SQL over HTTP. None of these keep a transaction open between two calls.
type webRunner struct {
	*web
	run func(ctx context.Context, w *web, query string, args []any, visit func([]heading, []any) error) (int, error)
}

func (r *webRunner) each(ctx context.Context, query string, args []any, visit func([]heading, []any) error) error {
	_, err := r.run(ctx, r.web, query, args, visit)
	return err
}

func (r *webRunner) exec(ctx context.Context, query string, args []any) (int, error) {
	return r.run(ctx, r.web, query, args, func([]heading, []any) error { return nil })
}

func (r *webRunner) begin(context.Context) (runner, func(bool) error, error) { return nil, nil, nil }

// overWeb opens a database that takes SQL over HTTP.
func overWeb(d *dialect, sign func(w *web) error, run func(context.Context, *web, string, []any, func([]heading, []any) error) (int, error),
	allowed ...string) func(network, Kind, string) (opener, address, error) {
	return func(n network, k Kind, dsn string) (opener, address, error) {
		a, err := n.readAddress(dsn, k, allowed...)
		if err != nil {
			return nil, a, err
		}
		if err := sign(n.web(a)); err != nil {
			return nil, a, err
		}
		return func(ctx context.Context) (store, error) {
			w := n.web(a)
			if err := sign(w); err != nil {
				return nil, err
			}
			s := &sqlStore{d: d, db: &webRunner{w, run}}
			if _, err := s.one(ctx, "select 1", nil); err != nil {
				s.close()
				return nil, err
			}
			return s, nil
		}, a, nil
	}
}

func textArgs(args []any) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = textOfValue(a)
	}
	return out
}

func equals(x, v string) string { return x + " = " + v }

// ClickHouse changes rows in the background unless it is told to wait. Rows are written again without the person, so
// nothing of them stays in the table's files.
var clickhouseDialect = dialect{
	quote: backticks, arg: func(n int, _ string) string { return "{p" + strconv.Itoa(n) + ":String}" },
	text: func(c string) string { return "ifNull(toString(" + c + "), '')" }, same: equals,
	lower: func(x string) string { return "lowerUTF8(" + x + ")" }, trim: func(x string) string { return "trimBoth(" + x + ")" },
	digits: func(x string) string { return "replaceRegexpAll(" + x + ", '[^0-9+]', '')" },
	random: "lower(hex(generateUUIDv4()))", typed: yesAs("true", "false"), limit: endLimit, uncounted: true,
	blank: func(c Column) string { return "defaultValueOfTypeName(" + backslashLiteral(c.exact) + ")" },
	update: func(t, set, where string) string {
		return "alter table " + t + " update " + set + " where " + where + " settings mutations_sync = 2"
	},
	remove: func(t, where string) string {
		return "alter table " + t + " delete where " + where + " settings mutations_sync = 2"
	},
	columns: `select c.table, c.name, c.type, 0, c.type not like 'Nullable%' and c.type not like 'LowCardinality(Nullable%',
			c.is_in_sorting_key and length(splitByChar(',', t.sorting_key)) = 1, '', c.is_in_sorting_key or c.is_in_partition_key or c.default_kind in ('MATERIALIZED', 'ALIAS')
		from system.columns c join system.tables t on t.database = c.database and t.name = c.table
		where c.database = currentDatabase() and t.engine not like '%View' %s order by c.table, c.position`,
	one:       "and c.table = ?",
	databases: usualDatabases,
	hides:     []string{"system", "information_schema"},
}

func runClickHouse(ctx context.Context, w *web, query string, args []any, visit func([]heading, []any) error) (int, error) {
	q := url.Values{"default_format": {"JSONCompactEachRowWithNamesAndTypes"}, "wait_end_of_query": {"1"}, "date_time_output_format": {"iso"}}
	if w.a.path != "" {
		q.Set("database", w.a.path)
	}
	for i, v := range textArgs(args) {
		q.Set("param_p"+strconv.Itoa(i+1), strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`).Replace(v))
	}
	b, _, err := w.raw(ctx, http.MethodPost, "/?"+q.Encode(), "text/plain", []byte(query))
	if err != nil {
		return 0, err
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	var names, kinds []string
	if d.Decode(&names) != nil || d.Decode(&kinds) != nil {
		return 0, nil // a change answers with nothing
	}
	cols := headings(names, kinds)
	for d.More() {
		var row []any
		if err := d.Decode(&row); err != nil {
			return 0, errors.New("the server did not answer with the JSON that was expected")
		}
		if err := visit(cols, row); err != nil {
			return 0, err
		}
	}
	return 0, nil
}

func headings(names, kinds []string) []heading {
	cols := make([]heading, len(names))
	for i, n := range names {
		cols[i].name = n
		if i < len(kinds) {
			cols[i].kind = kinds[i]
		}
	}
	return cols
}

// The family of SQLite: Turso and libSQL, rqlite, and Cloudflare D1. All three keep yes and no as 1 and 0.
var sqliteDialect = dialect{
	quote: doubled, arg: question, text: func(c string) string { return "cast(" + c + " as text)" }, same: equals,
	random: "lower(hex(randomblob(16)))", join: func(a, b string) string { return a + " || " + b }, typed: yesAs("1", "0"), limit: endLimit,
	columns: `select m.name, p.name, case when p.type = '' then 'text' else lower(p.type) end, 0, p."notnull", p.pk = 1 and (select count(*) from pragma_table_info(m.name) n where n.pk > 0) = 1,
			coalesce((select f."table" || '.' || coalesce(f."to", (select n.name from pragma_table_info(f."table") n where n.pk = 1)) from pragma_foreign_key_list(m.name) f where f."from" = p.name), ''), 0
		from sqlite_master m join pragma_table_info(m.name) p
		where m.type = 'table' and m.name not like 'sqlite_%' and m.name not like '_cf_%' and m.name not like 'libsql_%' %s order by m.name, p.cid`,
	one: "and m.name = ?", try: func(q string) string { return "explain " + q },
}

func runTurso(ctx context.Context, w *web, query string, args []any, visit func([]heading, []any) error) (int, error) {
	type value struct {
		Type   string `json:"type"`
		Value  any    `json:"value,omitempty"`
		Base64 string `json:"base64,omitempty"`
	}
	stmt := map[string]any{"sql": query}
	if len(args) > 0 {
		in := []value{}
		for _, v := range textArgs(args) {
			in = append(in, value{Type: "text", Value: v})
		}
		stmt["args"] = in
	}
	var out struct {
		Results []struct {
			Type  string `json:"type"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			Response struct {
				Result struct {
					Cols []struct {
						Name string `json:"name"`
					} `json:"cols"`
					Rows    [][]value `json:"rows"`
					Changed int       `json:"affected_row_count"`
				} `json:"result"`
			} `json:"response"`
		} `json:"results"`
	}
	if err := w.call(ctx, http.MethodPost, "/v2/pipeline", map[string]any{"requests": []any{
		map[string]any{"type": "execute", "stmt": stmt}, map[string]any{"type": "close"}}}, &out); err != nil {
		return 0, err
	}
	if len(out.Results) == 0 {
		return 0, errors.New("the database gave no answer")
	}
	if out.Results[0].Type == "error" {
		return 0, fmt.Errorf("the database said: %s", out.Results[0].Error.Message)
	}
	r := out.Results[0].Response.Result
	var names []string
	for _, c := range r.Cols {
		names = append(names, c.Name)
	}
	for _, in := range r.Rows {
		row := make([]any, len(in))
		for i, v := range in {
			row[i] = v.Value
			if s, ok := v.Value.(string); ok && v.Type == "integer" {
				row[i] = json.Number(s)
			}
			if v.Type == "blob" {
				row[i], _ = base64.RawStdEncoding.DecodeString(strings.TrimRight(v.Base64, "="))
			}
		}
		if err := visit(headings(names, nil), row); err != nil {
			return 0, err
		}
	}
	return r.Changed, nil
}

func runRqlite(ctx context.Context, w *web, query string, args []any, visit func([]heading, []any) error) (int, error) {
	// A strong read asks the whole cluster, so a check after a deletion never sees an old copy.
	path := "/db/query?level=strong"
	if !strings.HasPrefix(query, "select") && !strings.HasPrefix(query, "explain") {
		path = "/db/execute"
	}
	var out struct {
		Results []struct {
			Columns []string `json:"columns"`
			Types   []string `json:"types"`
			Values  [][]any  `json:"values"`
			Changed int      `json:"rows_affected"`
			Error   string   `json:"error"`
		} `json:"results"`
	}
	if err := w.call(ctx, http.MethodPost, path, [][]any{append([]any{query}, args...)}, &out); err != nil {
		return 0, err
	}
	if len(out.Results) == 0 {
		return 0, errors.New("the database gave no answer")
	}
	r := out.Results[0]
	if r.Error != "" {
		return 0, fmt.Errorf("the database said: %s", r.Error)
	}
	for _, row := range r.Values {
		if err := visit(headings(r.Columns, r.Types), row); err != nil {
			return 0, err
		}
	}
	return r.Changed, nil
}

func runD1(ctx context.Context, w *web, query string, args []any, visit func([]heading, []any) error) (int, error) {
	var out struct {
		Result []struct {
			Results struct {
				Columns []string `json:"columns"`
				Rows    [][]any  `json:"rows"`
			} `json:"results"`
			Meta struct {
				Changes int `json:"changes"`
			} `json:"meta"`
		} `json:"result"`
	}
	if err := w.call(ctx, http.MethodPost, "/client/v4/accounts/"+url.PathEscape(w.a.user)+"/d1/database/"+url.PathEscape(w.a.path)+"/raw",
		map[string]any{"sql": query, "params": textArgs(args)}, &out); err != nil {
		return 0, err
	}
	if len(out.Result) == 0 {
		return 0, errors.New("the database gave no answer")
	}
	for _, row := range out.Result[0].Results.Rows {
		if err := visit(headings(out.Result[0].Results.Columns, nil), row); err != nil {
			return 0, err
		}
	}
	return out.Result[0].Meta.Changes, nil
}

// ansiColumns works wherever a database has the usual information_schema, keeps no keys in it, and has one schema per
// address. here is the piece that names the schema.
func ansiColumns(here string) string {
	return `select c.table_name, c.column_name, lower(c.data_type), 0, case when c.is_nullable = 'NO' then 1 else 0 end, 0, '', 0
		from information_schema.columns c where c.table_schema = ` + here + ` %s order by c.table_name, c.ordinal_position`
}

// Trino reaches many other databases. Whether rows can change depends on the one behind the catalog.
func trinoDialect(schema string) *dialect {
	return &dialect{
		quote: doubled, literal: quoteLiteral, text: func(c string) string { return "cast(" + c + " as varchar)" }, same: equals,
		digits: func(x string) string { return "regexp_replace(" + x + ", '[^0-9+]', '')" },
		random: "replace(cast(uuid() as varchar), '-', '')", typed: yesAs("true", "false"), limit: endLimit, uncounted: true,
		columns: ansiColumns(quoteLiteral(schema)), one: "and c.table_name = ?", databases: "show schemas", hides: []string{"information_schema"},
		try: func(q string) string { return "explain (type validate) " + q },
	}
}

func openTrino(n network, k Kind, dsn string) (opener, address, error) {
	a, err := n.readAddress(dsn, k)
	if err != nil {
		return nil, a, err
	}
	catalog, schema, _ := strings.Cut(a.path, "/")
	if catalog == "" || a.user == "" {
		return nil, a, fmt.Errorf("write the address like this: %s", k.Address)
	}
	prefix := "X-Trino-"
	if k.ID == "prestodb" {
		prefix = "X-Presto-"
	}
	return func(ctx context.Context) (store, error) {
		w := n.web(a)
		if a.password != "" {
			w.basic()
		}
		w.headers[prefix+"User"], w.headers[prefix+"Catalog"], w.headers[prefix+"Source"] = a.user, catalog, "vowtro"
		if schema != "" {
			w.headers[prefix+"Schema"] = schema
		}
		s := &sqlStore{d: trinoDialect(schema), db: &webRunner{w, runTrino}}
		if _, err := s.one(ctx, "select 1", nil); err != nil {
			s.close()
			return nil, err
		}
		return s, nil
	}, a, nil
}

func runTrino(ctx context.Context, w *web, query string, _ []any, visit func([]heading, []any) error) (int, error) {
	type answer struct {
		Next    string `json:"nextUri"`
		Columns []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"columns"`
		Data    [][]any `json:"data"`
		Changed int     `json:"updateCount"`
		Error   *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	b, _, err := w.raw(ctx, http.MethodPost, "/v1/statement", "text/plain", []byte(query))
	for {
		if err != nil {
			return 0, err
		}
		var out answer
		if err := readJSON(b, &out); err != nil {
			return 0, err
		}
		if out.Error != nil {
			return 0, fmt.Errorf("the database said: %s", out.Error.Message)
		}
		var names, kinds []string
		for _, c := range out.Columns {
			names, kinds = append(names, c.Name), append(kinds, c.Type)
		}
		for _, row := range out.Data {
			if err := visit(headings(names, kinds), row); err != nil {
				return 0, err
			}
		}
		if out.Next == "" {
			return out.Changed, nil
		}
		// Only the path is used, so an answer cannot send the sign-in to another server.
		next, err2 := url.Parse(out.Next)
		if err2 != nil {
			return 0, errors.New("the server gave an unusable answer")
		}
		// The server itself waits until there is something to say.
		b, _, err = w.raw(ctx, http.MethodGet, next.EscapedPath(), "", nil)
	}
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// usualDatabases leaves out the database that every server starts with, as long as nothing is in it.
const usualDatabases = "select name from system.databases where name <> 'default' or name in (select database from system.tables) order by name"

var databendDialect = dialect{
	quote: backticks, literal: backslashLiteral, text: func(c string) string { return "cast(" + c + " as string)" }, same: equals,
	digits: func(x string) string { return "regexp_replace(" + x + ", '[^0-9+]', '')" },
	random: "replace(cast(gen_random_uuid() as string), '-', '')", typed: yesAs("true", "false"), limit: endLimit, uncounted: true,
	columns: ansiColumns("currentDatabase()"), one: "and c.table_name = ?", databases: usualDatabases,
	hides: []string{"system", "information_schema"}, try: func(q string) string { return "explain " + q },
}

func runDatabend(ctx context.Context, w *web, query string, _ []any, visit func([]heading, []any) error) (int, error) {
	type answer struct {
		Schema []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"schema"`
		Data  [][]any `json:"data"`
		Next  string  `json:"next_uri"`
		Error *struct {
			Message string `json:"message"`
			Detail  string `json:"detail"`
		} `json:"error"`
	}
	var out answer
	err := w.call(ctx, http.MethodPost, "/v1/query/", map[string]any{"sql": query, "session": map[string]any{"database": w.a.path},
		"pagination": map[string]any{"wait_time_secs": 10}}, &out)
	for {
		if err != nil {
			return 0, err
		}
		if out.Error != nil {
			return 0, fmt.Errorf("the database said: %s", out.Error.Message)
		}
		var names, kinds []string
		for _, c := range out.Schema {
			names, kinds = append(names, c.Name), append(kinds, c.Type)
		}
		for _, row := range out.Data {
			if err := visit(headings(names, kinds), row); err != nil {
				return 0, err
			}
		}
		if out.Next == "" || !strings.HasPrefix(out.Next, "/") {
			return 0, nil
		}
		next := out.Next
		out = answer{}
		err = w.call(ctx, http.MethodGet, next, nil, &out)
	}
}
