package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// googleSign asks for a token with the service account's key, the way Google's own libraries do.
func googleSign(w *web, scope string) error {
	if w.a.password == "" {
		return nil // an emulator
	}
	token, err := googleToken(w, scope)
	if err != nil {
		return err
	}
	w.token = token
	return nil
}

func snowflakeDialect(schema string) *dialect {
	return &dialect{
		quote: doubled, arg: question, text: func(c string) string { return "cast(" + c + " as varchar)" }, same: equals,
		digits: func(x string) string { return "regexp_replace(" + x + ", '[^0-9+]', '')" },
		random: "replace(uuid_string(), '-', '')", typed: yesAs("true", "false"), limit: endLimit, uncounted: true,
		columns: `select c.table_name, c.column_name, c.data_type, coalesce(c.character_maximum_length, 0), iff(c.is_nullable = 'NO', 1, 0), 0, '', 0
			from information_schema.columns c join information_schema.tables t on t.table_schema = c.table_schema and t.table_name = c.table_name
			where c.table_schema = ` + quoteLiteral(schema) + ` and t.table_type = 'BASE TABLE' %s order by c.table_name, c.ordinal_position`,
		one: "and c.table_name = ?", try: func(q string) string { return "explain using text " + q },
	}
}

func openSnowflake(n network, k Kind, dsn string) (opener, address, error) {
	a, err := n.readAddress(dsn, k, "warehouse", "role")
	if err != nil {
		return nil, a, err
	}
	database, schema, ok := strings.Cut(a.path, "/")
	if !ok || a.password == "" || a.options["warehouse"] == "" {
		return nil, a, fmt.Errorf("write the address like this: %s", k.Address)
	}
	return func(ctx context.Context) (store, error) {
		w := n.web(a).bearer()
		w.headers["X-Snowflake-Authorization-Token-Type"] = "PROGRAMMATIC_ACCESS_TOKEN"
		run := func(ctx context.Context, w *web, query string, args []any, visit func([]heading, []any) error) (int, error) {
			return runSnowflake(ctx, w, database, schema, query, args, visit)
		}
		s := &sqlStore{d: snowflakeDialect(schema), db: &webRunner{w, run}}
		if _, err := s.one(ctx, "select 1", nil); err != nil {
			s.close()
			return nil, err
		}
		return s, nil
	}, a, nil
}

func runSnowflake(ctx context.Context, w *web, database, schema, query string, args []any, visit func([]heading, []any) error) (int, error) {
	in := map[string]any{"statement": query, "timeout": 60, "database": database, "schema": schema, "warehouse": w.a.options["warehouse"]}
	if role := w.a.options["role"]; role != "" {
		in["role"] = role
	}
	bindings := map[string]any{}
	for i, v := range textArgs(args) {
		bindings[strconv.Itoa(i+1)] = map[string]string{"type": "TEXT", "value": v}
	}
	in["bindings"] = bindings
	type answer struct {
		Handle string `json:"statementHandle"`
		Meta   *struct {
			Row []struct {
				Name string `json:"name"`
				Type string `json:"type"`
			} `json:"rowType"`
			Parts []any `json:"partitionInfo"`
		} `json:"resultSetMetaData"`
		Data [][]any `json:"data"`
	}
	var out answer
	if err := w.call(ctx, http.MethodPost, "/api/v2/statements", in, &out); err != nil {
		return 0, err
	}
	path := "/api/v2/statements/" + url.PathEscape(out.Handle)
	for wait := 200 * time.Millisecond; out.Meta == nil; wait = min(wait*2, 2*time.Second) {
		if err := pause(ctx, wait); err != nil {
			return 0, err
		}
		if err := w.call(ctx, http.MethodGet, path, nil, &out); err != nil {
			return 0, err
		}
	}
	var names, kinds []string
	for _, c := range out.Meta.Row {
		names, kinds = append(names, c.Name), append(kinds, c.Type)
	}
	parts := len(out.Meta.Parts)
	for i := 0; ; {
		for _, row := range out.Data {
			if err := visit(headings(names, kinds), row); err != nil {
				return 0, err
			}
		}
		if i++; i >= parts {
			return 0, nil
		}
		out = answer{}
		if err := w.call(ctx, http.MethodGet, path+"?partition="+strconv.Itoa(i), nil, &out); err != nil {
			return 0, err
		}
	}
}

func databricksDialect(schema string) *dialect {
	return &dialect{
		quote: backticks, arg: func(n int, _ string) string { return ":p" + strconv.Itoa(n) },
		text: func(c string) string { return "cast(" + c + " as string)" }, same: equals,
		digits: func(x string) string { return "regexp_replace(" + x + ", '[^0-9+]', '')" },
		random: "replace(uuid(), '-', '')", typed: yesAs("true", "false"), limit: endLimit, uncounted: true,
		columns: ansiColumns(backslashLiteral(schema)), one: "and c.table_name = ?", try: func(q string) string { return "explain " + q },
	}
}

func openDatabricks(n network, k Kind, dsn string) (opener, address, error) {
	a, err := n.readAddress(dsn, k, "warehouse")
	if err != nil {
		return nil, a, err
	}
	catalog, schema, ok := strings.Cut(a.path, "/")
	if !ok || a.password == "" || a.options["warehouse"] == "" {
		return nil, a, fmt.Errorf("write the address like this: %s", k.Address)
	}
	return func(ctx context.Context) (store, error) {
		run := func(ctx context.Context, w *web, query string, args []any, visit func([]heading, []any) error) (int, error) {
			return runDatabricks(ctx, w, catalog, schema, query, args, visit)
		}
		s := &sqlStore{d: databricksDialect(schema), db: &webRunner{n.web(a).bearer(), run}}
		if _, err := s.one(ctx, "select 1", nil); err != nil {
			s.close()
			return nil, err
		}
		return s, nil
	}, a, nil
}

func runDatabricks(ctx context.Context, w *web, catalog, schema, query string, args []any, visit func([]heading, []any) error) (int, error) {
	params := []any{}
	for i, v := range textArgs(args) {
		params = append(params, map[string]string{"name": "p" + strconv.Itoa(i+1), "value": v, "type": "STRING"})
	}
	type result struct {
		Next string  `json:"next_chunk_internal_link"`
		Data [][]any `json:"data_array"`
	}
	type answer struct {
		ID     string `json:"statement_id"`
		Status struct {
			State string `json:"state"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"status"`
		Manifest struct {
			Schema struct {
				Columns []struct {
					Name string `json:"name"`
					Type string `json:"type_name"`
				} `json:"columns"`
			} `json:"schema"`
		} `json:"manifest"`
		Result result `json:"result"`
	}
	var out answer
	if err := w.call(ctx, http.MethodPost, "/api/2.0/sql/statements/", map[string]any{"warehouse_id": w.a.options["warehouse"], "catalog": catalog,
		"schema": schema, "statement": query, "parameters": params, "wait_timeout": "25s", "on_wait_timeout": "CONTINUE"}, &out); err != nil {
		return 0, err
	}
	for out.Status.State == "PENDING" || out.Status.State == "RUNNING" {
		if err := pause(ctx, time.Second); err != nil {
			return 0, err
		}
		if err := w.call(ctx, http.MethodGet, "/api/2.0/sql/statements/"+url.PathEscape(out.ID), nil, &out); err != nil {
			return 0, err
		}
	}
	if out.Status.State != "SUCCEEDED" {
		return 0, fmt.Errorf("the database said: %s", out.Status.Error.Message)
	}
	var names, kinds []string
	for _, c := range out.Manifest.Schema.Columns {
		names, kinds = append(names, c.Name), append(kinds, c.Type)
	}
	for page := out.Result; ; {
		for _, row := range page.Data {
			if err := visit(headings(names, kinds), row); err != nil {
				return 0, err
			}
		}
		if !strings.HasPrefix(page.Next, "/api/") {
			return 0, nil
		}
		var next struct {
			Chunks []result `json:"external_links"`
			result
		}
		if err := w.call(ctx, http.MethodGet, page.Next, nil, &next); err != nil {
			return 0, err
		}
		page = next.result
	}
}

// BigQuery. The project stands where the server's name usually is, and the dataset is the database.
func bigqueryDialect(dataset string) *dialect {
	set := backticks(dataset)
	return &dialect{
		quote: func(s string) string { return "`" + strings.NewReplacer(`\`, `\\`, "`", "\\`").Replace(s) + "`" }, arg: question,
		text: func(c string) string { return "cast(" + c + " as string)" }, same: equals,
		digits: func(x string) string { return "regexp_replace(" + x + ", r'[^0-9+]', '')" },
		random: "replace(generate_uuid(), '-', '')", typed: yesAs("true", "false"), limit: endLimit, uncounted: true,
		columns: `select c.table_name, c.column_name, lower(c.data_type), 0, if(c.is_nullable = 'NO', 1, 0), 0, '', 0
			from ` + set + `.INFORMATION_SCHEMA.COLUMNS c where true %s order by c.table_name, c.ordinal_position`,
		one: "and c.table_name = ?",
	}
}

func openBigQuery(n network, k Kind, dsn string) (opener, address, error) {
	a, err := n.readAddress(dsn, k, "location", "endpoint")
	if err != nil {
		return nil, a, err
	}
	if a.path == "" {
		return nil, a, fmt.Errorf("write the address like this: %s", k.Address)
	}
	project := a.host
	to := a
	if to.host, to.port, to.tls = "bigquery.googleapis.com", "443", "true"; a.options["endpoint"] != "" {
		e, err := url.Parse(a.options["endpoint"])
		if err != nil || !n.allowPrivate || e.Host == "" {
			return nil, a, errors.New("another endpoint is only for tests, on an instance that may reach private addresses")
		}
		if to.host, to.port, to.tls = e.Hostname(), e.Port(), ""; e.Scheme == "https" {
			to.tls = "true"
		}
	} else if a.password == "" {
		return nil, a, errors.New("add the service account's key")
	}
	return func(ctx context.Context) (store, error) {
		w := n.web(to)
		if err := googleSign(w, "https://www.googleapis.com/auth/bigquery"); err != nil {
			return nil, err
		}
		run := func(ctx context.Context, w *web, query string, args []any, visit func([]heading, []any) error) (int, error) {
			return runBigQuery(ctx, w, project, a.path, query, args, visit)
		}
		s := &sqlStore{d: bigqueryDialect(a.path), db: &webRunner{w, run}}
		if _, err := s.one(ctx, "select 1", nil); err != nil {
			s.close()
			return nil, err
		}
		return s, nil
	}, a, nil
}

func runBigQuery(ctx context.Context, w *web, project, dataset, query string, args []any, visit func([]heading, []any) error) (int, error) {
	params := []any{}
	for _, v := range textArgs(args) {
		params = append(params, map[string]any{"parameterType": map[string]string{"type": "STRING"}, "parameterValue": map[string]string{"value": v}})
	}
	in := map[string]any{"query": query, "useLegacySql": false, "timeoutMs": 25000,
		"defaultDataset": map[string]string{"projectId": project, "datasetId": dataset}}
	if len(params) > 0 {
		in["parameterMode"], in["queryParameters"] = "POSITIONAL", params
	}
	if l := w.a.options["location"]; l != "" {
		in["location"] = l
	}
	type field struct {
		Name string `json:"name"`
		Type string `json:"type"`
		Mode string `json:"mode"`
	}
	type answer struct {
		Complete bool `json:"jobComplete"`
		Job      struct {
			ID       string `json:"jobId"`
			Location string `json:"location"`
		} `json:"jobReference"`
		Schema struct {
			Fields []field `json:"fields"`
		} `json:"schema"`
		Rows []struct {
			F []struct {
				V any `json:"v"`
			} `json:"f"`
		} `json:"rows"`
		Page    string      `json:"pageToken"`
		Changed json.Number `json:"numDmlAffectedRows"`
		Errors  []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	var out answer
	base := "/bigquery/v2/projects/" + url.PathEscape(project) + "/queries"
	if err := w.call(ctx, http.MethodPost, base, in, &out); err != nil {
		return 0, err
	}
	again := func(page string) error {
		q := url.Values{"timeoutMs": {"25000"}}
		if page != "" {
			q.Set("pageToken", page)
		}
		if out.Job.Location != "" {
			q.Set("location", out.Job.Location)
		}
		path := base + "/" + url.PathEscape(out.Job.ID) + "?" + q.Encode()
		out = answer{Job: out.Job}
		return w.call(ctx, http.MethodGet, path, nil, &out)
	}
	for !out.Complete {
		if err := again(""); err != nil {
			return 0, err
		}
	}
	for {
		if len(out.Errors) > 0 {
			return 0, fmt.Errorf("the database said: %s", out.Errors[0].Message)
		}
		var names, kinds []string
		for _, f := range out.Schema.Fields {
			names, kinds = append(names, f.Name), append(kinds, f.Type)
		}
		for _, r := range out.Rows {
			row := make([]any, len(r.F))
			for i, f := range r.F {
				row[i] = f.V
			}
			if err := visit(headings(names, kinds), row); err != nil {
				return 0, err
			}
		}
		if out.Page == "" {
			n, _ := out.Changed.Int64()
			return int(n), nil
		}
		if err := again(out.Page); err != nil {
			return 0, err
		}
	}
}

// Spanner. The address names the project, the instance and the database.
var spannerDialect = dialect{
	quote: backticks, arg: func(n int, _ string) string { return "@p" + strconv.Itoa(n) },
	text: func(c string) string { return "cast(" + c + " as string)" }, same: equals,
	digits: func(x string) string { return "regexp_replace(" + x + ", r'[^0-9+]', '')" },
	random: "replace(generate_uuid(), '-', '')", typed: yesAs("true", "false"), limit: endLimit,
	columns: `select c.table_name, c.column_name, lower(regexp_replace(c.spanner_type, r'\(.*\)', '')), coalesce(safe_cast(regexp_extract(c.spanner_type, r'STRING\((\d+)\)') as int64), 0),
			if(c.is_nullable = 'NO', 1, 0), if((select count(*) from information_schema.index_columns i where i.table_schema = '' and i.table_name = c.table_name and i.index_type = 'PRIMARY_KEY') = 1
				and exists (select 1 from information_schema.index_columns i where i.table_schema = '' and i.table_name = c.table_name and i.index_type = 'PRIMARY_KEY' and i.column_name = c.column_name), 1, 0),
			coalesce((select min(concat(u.table_name, '.', u.column_name)) from information_schema.key_column_usage k
				join information_schema.referential_constraints r on r.constraint_name = k.constraint_name
				join information_schema.key_column_usage u on u.constraint_name = r.unique_constraint_name and u.ordinal_position = k.position_in_unique_constraint
				where k.table_schema = '' and k.table_name = c.table_name and k.column_name = c.column_name), ''),
			if(exists (select 1 from information_schema.index_columns i where i.table_schema = '' and i.table_name = c.table_name and i.index_type = 'PRIMARY_KEY' and i.column_name = c.column_name), 1, 0)
		from information_schema.columns c where c.table_schema = '' %s order by c.table_name, c.ordinal_position`,
	one: "and c.table_name = ?",
}

type spannerRunner struct {
	*web
	session, tx string
	seq         int
}

func openSpanner(n network, k Kind, dsn string) (opener, address, error) {
	a, err := n.readAddress(dsn, k, "endpoint")
	if err != nil {
		return nil, a, err
	}
	instance, database, ok := strings.Cut(a.path, "/")
	if !ok {
		return nil, a, fmt.Errorf("write the address like this: %s", k.Address)
	}
	to := a
	if to.host, to.port, to.tls = "spanner.googleapis.com", "443", "true"; a.options["endpoint"] != "" {
		e, err := url.Parse(a.options["endpoint"])
		if err != nil || !n.allowPrivate || e.Host == "" {
			return nil, a, errors.New("another endpoint is only for tests, on an instance that may reach private addresses")
		}
		to.host, to.port, to.tls = e.Hostname(), e.Port(), ""
	} else if a.password == "" {
		return nil, a, errors.New("add the service account's key")
	}
	return func(ctx context.Context) (store, error) {
		w := n.web(to)
		if err := googleSign(w, "https://www.googleapis.com/auth/spanner.data"); err != nil {
			return nil, err
		}
		var s struct {
			Name string `json:"name"`
		}
		path := "/v1/projects/" + url.PathEscape(a.host) + "/instances/" + url.PathEscape(instance) + "/databases/" + url.PathEscape(database) + "/sessions"
		if err := w.call(ctx, http.MethodPost, path, map[string]any{}, &s); err != nil {
			w.close()
			return nil, err
		}
		return &sqlStore{d: &spannerDialect, db: &spannerRunner{web: w, session: "/v1/" + s.Name}}, nil
	}, a, nil
}

func (r *spannerRunner) close() {
	if r.tx == "" {
		ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_ = r.call(ctx, http.MethodDelete, r.session, nil, nil)
		r.web.close()
	}
}

func (r *spannerRunner) run(ctx context.Context, query string, args []any, visit func([]heading, []any) error) (int, error) {
	params, kinds := map[string]string{}, map[string]any{}
	for i, v := range textArgs(args) {
		p := "p" + strconv.Itoa(i+1)
		params[p], kinds[p] = v, map[string]string{"code": "STRING"}
	}
	in := map[string]any{"sql": query, "params": params, "paramTypes": kinds}
	if r.tx != "" {
		r.seq++
		in["transaction"], in["seqno"] = map[string]string{"id": r.tx}, strconv.Itoa(r.seq)
	}
	var out struct {
		Meta struct {
			Row struct {
				Fields []struct {
					Name string `json:"name"`
					Type struct {
						Code string `json:"code"`
					} `json:"type"`
				} `json:"fields"`
			} `json:"rowType"`
		} `json:"metadata"`
		Rows  [][]any `json:"rows"`
		Stats struct {
			Changed json.Number `json:"rowCountExact"`
		} `json:"stats"`
	}
	if err := r.call(ctx, http.MethodPost, r.session+":executeSql", in, &out); err != nil {
		return 0, err
	}
	var names, types []string
	for _, f := range out.Meta.Row.Fields {
		names, types = append(names, f.Name), append(types, f.Type.Code)
	}
	for _, row := range out.Rows {
		if err := visit(headings(names, types), row); err != nil {
			return 0, err
		}
	}
	n, _ := out.Stats.Changed.Int64()
	return int(n), nil
}

func (r *spannerRunner) each(ctx context.Context, query string, args []any, visit func([]heading, []any) error) error {
	_, err := r.run(ctx, query, args, visit)
	return err
}

func (r *spannerRunner) exec(ctx context.Context, query string, args []any) (n int, err error) {
	if r.tx != "" {
		return r.run(ctx, query, args, func([]heading, []any) error { return nil })
	}
	inside, end, err := r.begin(ctx)
	if err != nil {
		return 0, err
	}
	n, err = inside.exec(ctx, query, args)
	return n, errors.Join(err, end(err == nil))
}

func (r *spannerRunner) begin(ctx context.Context) (runner, func(bool) error, error) {
	var tx struct {
		ID string `json:"id"`
	}
	if err := r.call(ctx, http.MethodPost, r.session+":beginTransaction", map[string]any{"options": map[string]any{"readWrite": map[string]any{}}}, &tx); err != nil {
		return nil, nil, err
	}
	return &spannerRunner{web: r.web, session: r.session, tx: tx.ID}, func(commit bool) error {
		what := ":rollback"
		if commit {
			what = ":commit"
		}
		return r.call(ctx, http.MethodPost, r.session+what, map[string]string{"transactionId": tx.ID}, nil)
	}, nil
}
