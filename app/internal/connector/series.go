package connector

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// seriesConfig is for measurements over time, which are found by a label such as customer_id.
type seriesConfig struct {
	DSN    string   `json:"dsn"`
	Series []series `json:"series"`
}

type series struct {
	// Name is the measurement, the metric or the table.
	Name  string `json:"name"`
	Label string `json:"label"`
	// Value is what the label holds for one person, such as {id} or customer-{id}.
	Value string `json:"value"`
}

// ledger is one open store of measurements. The value in a series is the person's own here.
type ledger interface {
	close()
	// count says how many series or rows there are. It also fails when the name or the label is wrong, if the store can tell.
	count(ctx context.Context, s series) (int, error)
	remove(ctx context.Context, s series) error
	// labels visits every value of a label.
	labels(ctx context.Context, s series, visit func(string)) error
	rows(ctx context.Context, s series, limit int) ([]json.RawMessage, error)
}

type timeline struct {
	cfg      seriesConfig
	identity string
	open     func(ctx context.Context) (ledger, error)
}

// makeSeries finishes a kind whose store speaks HTTP and opens like this.
func makeSeries(as func(w *web) (ledger, error), allowed ...string) func(json.RawMessage, Options, Kind) (Connector, error) {
	return func(raw json.RawMessage, opts Options, k Kind) (Connector, error) {
		t := &timeline{identity: opts.Identity}
		if err := decode(raw, &t.cfg); err != nil {
			return nil, err
		}
		if t.cfg.DSN == "" || len(t.cfg.Series) == 0 {
			return nil, errors.New("the connection address and at least one series are required")
		}
		for _, s := range t.cfg.Series {
			if (k.ID == "prometheus" || k.ID == "victoriametrics") && !labelName.MatchString(s.Label) {
				return nil, fmt.Errorf("%q cannot be a label; they have letters, numbers and _", s.Label)
			}
			if s.Name == "" || s.Label == "" || strings.ContainsFunc(s.Name+s.Label, unicode.IsControl) {
				return nil, errors.New("each series needs its name and the label that says who it is about")
			}
			if err := checkStandIn(s.Value, opts.Identity); err != nil {
				return nil, err
			}
			if strings.Contains(s.Value, "*") {
				return nil, errors.New("write the label's value in full, without *")
			}
		}
		n := network{allowPrivate: opts.AllowPrivateNetworks}
		a, err := n.readAddress(t.cfg.DSN, k, allowed...)
		if err != nil {
			return nil, err
		}
		if _, err := as(n.web(a)); err != nil {
			return nil, err
		}
		t.open = func(context.Context) (ledger, error) { return as(n.web(a)) }
		return t, nil
	}
}

// each opens the store and visits what it holds of one person.
func (t *timeline) each(ctx context.Context, c Call, do func(l ledger, s series) error) error {
	value := c.Subject.Get(t.identity)
	if value == "" || strings.ContainsFunc(value, unicode.IsControl) {
		return errors.New("this value cannot be a label")
	}
	l, err := t.open(ctx)
	if err != nil {
		return err
	}
	defer l.close()
	for _, s := range t.cfg.Series {
		s.Value = standIn.ReplaceAllLiteralString(s.Value, value)
		if err := do(l, s); err != nil {
			return err
		}
	}
	return nil
}

func (t *timeline) Test(ctx context.Context) error {
	_, err := t.Find(ctx, Call{Subject: SubjectFrom(t.identity, anew())})
	return err
}

func (t *timeline) Find(ctx context.Context, c Call) (total int, err error) {
	err = t.each(ctx, c, func(l ledger, s series) error {
		n, err := l.count(ctx, s)
		total += n
		return err
	})
	return total, err
}

func (*timeline) Stop(context.Context, Call) error { return ErrUnsupported }

func (*timeline) Start(context.Context, Call) error { return ErrUnsupported }

func (*timeline) InUse(context.Context, Call) (int, error) { return 0, ErrUnsupported }

func (t *timeline) Delete(ctx context.Context, c Call) (total int, err error) {
	err = t.each(ctx, c, func(l ledger, s series) error {
		n, err := l.count(ctx, s)
		if err != nil || n == 0 {
			return err
		}
		if err := l.remove(ctx, s); err != nil {
			return err
		}
		total += n
		return nil
	})
	return total, err
}

func (t *timeline) Match(ctx context.Context, key []byte, hashes [][]byte) (found []Subject, err error) {
	l, err := t.open(ctx)
	if err != nil {
		return nil, err
	}
	defer l.close()
	seen := map[string]bool{}
	for _, s := range t.cfg.Series {
		all := shapeOfAll(s.Value)
		if err := l.labels(ctx, s, func(v string) {
			m := all.match.FindStringSubmatch(v)
			if m == nil || !contains(hashes, MatchHash(key, t.identity, m[1])) {
				return
			}
			if x := SubjectFrom(t.identity, m[1]); !seen[x.Get(t.identity)] {
				seen[x.Get(t.identity)], found = true, append(found, x)
			}
		}); err != nil {
			return nil, err
		}
	}
	return found, nil
}

func (t *timeline) Read(ctx context.Context, c Call) ([]Records, error) {
	var all copied
	err := t.each(ctx, c, func(l ledger, s series) error {
		rows, err := l.rows(ctx, s, maxRecords+1)
		if err != nil {
			return err
		}
		return all.add(s.Name, rows)
	})
	return all, err
}

// influx is version 2 of InfluxDB, which is asked in Flux and answers in CSV.
type influx struct {
	*web
	bucket, org string
}

func openInflux(w *web) (ledger, error) {
	if w.a.path == "" || w.a.options["org"] == "" {
		return nil, errors.New("the address needs a bucket and an organisation, such as influxdb://:token@host:8086/bucket?org=name")
	}
	w.headers["Authorization"] = "Token " + w.a.password
	return &influx{w, w.a.path, w.a.options["org"]}, nil
}

// flux writes text for a query. Without the last change, ${ would start an expression.
func flux(v string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `${`, `\${`).Replace(v) + `"`
}

func (d *influx) ask(ctx context.Context, query string, visit func(row map[string]string) error) error {
	body, err := json.Marshal(map[string]any{"query": query, "type": "flux", "dialect": map[string]any{"header": true, "annotations": []string{}}})
	if err != nil {
		return err
	}
	b, _, err := d.raw(ctx, http.MethodPost, "/api/v2/query?org="+url.QueryEscape(d.org), "application/json", body)
	if err != nil {
		return err
	}
	// Several tables come one after another, each with names of its own behind an empty line.
	for _, part := range bytes.Split(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), []byte("\n\n")) {
		if len(bytes.TrimSpace(part)) == 0 {
			continue
		}
		lines, err := csv.NewReader(bytes.NewReader(part)).ReadAll()
		if err != nil {
			return errors.New("the server did not answer with the table that was expected")
		}
		for _, line := range lines[1:] {
			row := map[string]string{}
			for i, name := range lines[0] {
				if name != "" && name != "result" && name != "table" {
					row[name] = line[i]
				}
			}
			if row["error"] != "" && lines[0][0] == "error" {
				return errors.New("the server said: " + row["error"])
			}
			if err := visit(row); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *influx) from(s series) string {
	return "from(bucket: " + flux(d.bucket) + ") |> range(start: 1700-01-01T00:00:00Z, stop: 2262-01-01T00:00:00Z) |> filter(fn: (r) => r._measurement == " +
		flux(s.Name) + " and r[" + flux(s.Label) + "] == " + flux(s.Value) + ")"
}

func (d *influx) count(ctx context.Context, s series) (n int, err error) {
	err = d.ask(ctx, d.from(s)+` |> first() |> keep(columns: ["_time"])`, func(map[string]string) error { n++; return nil })
	return n, err
}

func (d *influx) remove(ctx context.Context, s series) error {
	quote := func(v string) string { return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"` }
	return d.call(ctx, http.MethodPost, "/api/v2/delete?"+url.Values{"org": {d.org}, "bucket": {d.bucket}}.Encode(), map[string]string{
		"start": "1700-01-01T00:00:00Z", "stop": "2262-01-01T00:00:00Z", "predicate": "_measurement=" + quote(s.Name) + " AND " + quote(s.Label) + "=" + quote(s.Value)}, nil)
}

func (d *influx) labels(ctx context.Context, s series, visit func(string)) error {
	return d.ask(ctx, "import \"influxdata/influxdb/schema\"\nschema.measurementTagValues(bucket: "+flux(d.bucket)+", measurement: "+flux(s.Name)+", tag: "+flux(s.Label)+
		", start: 1700-01-01T00:00:00Z, stop: 2262-01-01T00:00:00Z)", func(row map[string]string) error { visit(row["_value"]); return nil })
}

func (d *influx) rows(ctx context.Context, s series, limit int) (out []json.RawMessage, err error) {
	err = d.ask(ctx, d.from(s)+` |> drop(columns: ["_start", "_stop"]) |> limit(n: `+strconv.Itoa(limit)+")", func(row map[string]string) error {
		b, err := json.Marshal(row)
		out = append(out, b)
		return err
	})
	return out, err
}

// metrics is for VictoriaMetrics and Prometheus, which share their HTTP interface.
type metrics struct {
	*web
	// clean is for Prometheus, which has to be asked to take what was deleted off the disk as well.
	clean bool
}

// labelName is all that a label may be, because it is written into queries as it is.
var labelName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func openMetrics(clean bool) func(w *web) (ledger, error) {
	return func(w *web) (ledger, error) {
		if w.a.user == "" {
			w.bearer()
		} else {
			w.basic()
		}
		return &metrics{w, clean}, nil
	}
}

func (*metrics) selector(s series, all bool) string {
	name := `{__name__=` + strconv.Quote(s.Name)
	if all {
		return name + "}"
	}
	return name + "," + s.Label + "=" + strconv.Quote(s.Value) + "}"
}

func (d *metrics) ask(ctx context.Context, path string, form url.Values, out any) error {
	var answer struct {
		Status string          `json:"status"`
		Error  string          `json:"error"`
		Data   json.RawMessage `json:"data"`
	}
	if d.a.path != "" {
		path = "/" + d.a.path + path
	}
	if err := d.call(ctx, http.MethodGet, path+"?"+form.Encode(), nil, &answer); err != nil {
		return err
	}
	if answer.Status != "success" {
		return errors.New("the server said: " + answer.Error)
	}
	return readJSON(answer.Data, out)
}

// held lists the sets of labels that still have measurements. Prometheus names a series for some hours after it is empty.
func (d *metrics) held(ctx context.Context, by, selector string) ([]map[string]string, error) {
	var out struct {
		Result []struct {
			Metric map[string]string `json:"metric"`
		} `json:"result"`
	}
	err := d.ask(ctx, "/api/v1/query", url.Values{"query": {by + "(last_over_time(" + selector + "[50y]))"}}, &out)
	var sets []map[string]string
	for _, r := range out.Result {
		sets = append(sets, r.Metric)
	}
	return sets, err
}

func (d *metrics) count(ctx context.Context, s series) (int, error) {
	if d.clean {
		sets, err := d.held(ctx, "", d.selector(s, false))
		return len(sets), err
	}
	var out []json.RawMessage
	err := d.ask(ctx, "/api/v1/series", url.Values{"match[]": {d.selector(s, false)}, "start": {"1"}, "end": {"9000000000"}}, &out)
	return len(out), err
}

func (d *metrics) remove(ctx context.Context, s series) error {
	path := ""
	if d.a.path != "" {
		path = "/" + d.a.path
	}
	if _, _, err := d.raw(ctx, http.MethodPost, path+"/api/v1/admin/tsdb/delete_series?"+url.Values{"match[]": {d.selector(s, false)}}.Encode(), "", nil); err != nil || !d.clean {
		return err
	}
	_, _, err := d.raw(ctx, http.MethodPost, path+"/api/v1/admin/tsdb/clean_tombstones", "", nil)
	return err
}

func (d *metrics) labels(ctx context.Context, s series, visit func(string)) error {
	if d.clean {
		sets, err := d.held(ctx, "group by ("+s.Label+") ", d.selector(s, true))
		for _, x := range sets {
			visit(x[s.Label])
		}
		return err
	}
	var out []string
	err := d.ask(ctx, "/api/v1/label/"+url.PathEscape(s.Label)+"/values", url.Values{"match[]": {d.selector(s, true)}, "start": {"1"}, "end": {"9000000000"}}, &out)
	for _, v := range out {
		visit(v)
	}
	return err
}

// samples is one series with its measurements. VictoriaMetrics keeps the times apart, in milliseconds.
type samples struct {
	Metric     map[string]string `json:"metric"`
	Values     []json.RawMessage `json:"values"`
	Timestamps []int64           `json:"timestamps"`
}

func (d *metrics) rows(ctx context.Context, s series, limit int) ([]json.RawMessage, error) {
	var held []json.RawMessage
	if d.clean {
		var out struct {
			Result []json.RawMessage `json:"result"`
		}
		if err := d.ask(ctx, "/api/v1/query", url.Values{"query": {d.selector(s, false) + "[50y]"}}, &out); err != nil {
			return nil, err
		}
		held = out.Result
	} else {
		// Queries leave out the newest half minute in VictoriaMetrics. Its export has everything, one series in a line.
		path := "/api/v1/export?"
		if d.a.path != "" {
			path = "/" + d.a.path + path
		}
		b, _, err := d.raw(ctx, http.MethodGet, path+url.Values{"match[]": {d.selector(s, false)}, "start": {"1"}}.Encode(), "", nil)
		if err != nil {
			return nil, err
		}
		for line := range bytes.Lines(b) {
			if line = bytes.TrimSpace(line); len(line) > 0 {
				held = append(held, line)
			}
		}
	}
	var out []json.RawMessage
	for _, raw := range held {
		rows, err := measurements(raw)
		if err != nil {
			return nil, err
		}
		// Years of measurements stay together, one series in a row, or the copy would have too many rows.
		if out = append(out, rows...); len(rows) == 0 || len(out) >= limit {
			return held, nil
		}
	}
	return out, nil
}

// measurements makes one row of each measurement: its labels, the time and the value.
func measurements(raw json.RawMessage) ([]json.RawMessage, error) {
	var s samples
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	delete(s.Metric, "__name__")
	out := make([]json.RawMessage, len(s.Values))
	for i, v := range s.Values {
		row := map[string]any{"value": v}
		if len(s.Timestamps) == len(s.Values) {
			row["at"] = time.UnixMilli(s.Timestamps[i]).UTC()
		} else {
			var pair [2]json.RawMessage
			var at float64
			if err := errors.Join(json.Unmarshal(v, &pair), json.Unmarshal(pair[0], &at)); err != nil {
				return nil, err
			}
			row["at"], row["value"] = time.UnixMilli(int64(at*1000)).UTC(), pair[1]
		}
		for k, v := range s.Metric {
			row[k] = v
		}
		b, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		out[i] = b
	}
	return out, nil
}

// sqlLedger is for stores of measurements that take SQL.
type sqlLedger struct {
	*web
	// ask runs a statement and returns its rows, each with the names of the columns.
	ask    func(ctx context.Context, w *web, query string) ([]map[string]any, error)
	name   func(string) string
	value  func(string) string
	delete func(ctx context.Context, d *sqlLedger, s series) error
	// one counts what belongs to a person.
	one string
}

func (d *sqlLedger) from(s series) string {
	return " from " + d.name(s.Name) + " where " + d.name(s.Label) + " = " + d.value(s.Value)
}

func (d *sqlLedger) count(ctx context.Context, s series) (int, error) {
	rows, err := d.ask(ctx, d.web, fmt.Sprintf(d.one, d.from(s)))
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	return strconv.Atoi(textOfValue(rows[0]["n"]))
}

func (d *sqlLedger) remove(ctx context.Context, s series) error { return d.delete(ctx, d, s) }

func (d *sqlLedger) labels(ctx context.Context, s series, visit func(string)) error {
	rows, err := d.ask(ctx, d.web, "select distinct "+d.name(s.Label)+" as v from "+d.name(s.Name))
	for _, r := range rows {
		if r["v"] != nil {
			visit(textOfValue(r["v"]))
		}
	}
	return err
}

func (d *sqlLedger) rows(ctx context.Context, s series, limit int) ([]json.RawMessage, error) {
	found, err := d.ask(ctx, d.web, "select *"+d.from(s)+" limit "+strconv.Itoa(limit))
	if err != nil {
		return nil, err
	}
	var out []json.RawMessage
	for _, r := range found {
		b, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

const countRows = "select count(*) as n%s"

func singleQuotes(v string) string { return "'" + strings.ReplaceAll(v, "'", "''") + "'" }

func openInflux3(w *web) (ledger, error) {
	if w.a.path == "" {
		return nil, errors.New("name the database in the address, such as influxdb3://:token@host:8181/shop")
	}
	return &sqlLedger{web: w.bearer(), name: doubled, value: singleQuotes, one: countRows,
		ask: func(ctx context.Context, w *web, query string) (out []map[string]any, err error) {
			return out, w.call(ctx, http.MethodPost, "/api/v3/query_sql", map[string]string{"db": w.a.path, "q": query, "format": "json"}, &out)
		},
		delete: func(context.Context, *sqlLedger, series) error { return ErrUnsupported }}, nil
}

func openCnos(w *web) (ledger, error) {
	if w.a.path == "" {
		return nil, errors.New("name the database in the address, such as cnosdb://user:password@host:8902/shop")
	}
	return &sqlLedger{web: w.basic(), name: doubled, value: singleQuotes, one: countRows,
		ask: func(ctx context.Context, w *web, query string) (out []map[string]any, err error) {
			b, _, err := w.raw(ctx, http.MethodPost, "/api/v1/sql?"+url.Values{"db": {w.a.path}, "tenant": {"cnosdb"}}.Encode(), "text/plain", []byte(query))
			if err != nil {
				return nil, err
			}
			return out, readJSON(b, &out)
		},
		delete: func(ctx context.Context, d *sqlLedger, s series) error {
			_, err := d.ask(ctx, d.web, "delete"+d.from(s))
			return err
		}}, nil
}

func askTDengine(ctx context.Context, w *web, query string) ([]map[string]any, error) {
	b, _, err := w.raw(ctx, http.MethodPost, "/rest/sql/"+url.PathEscape(w.a.path), "text/plain", []byte(query))
	if err != nil {
		return nil, err
	}
	var out struct {
		Code    int     `json:"code"`
		Desc    string  `json:"desc"`
		Columns [][]any `json:"column_meta"`
		Data    [][]any `json:"data"`
	}
	if err := readJSON(b, &out); err != nil {
		return nil, err
	}
	if out.Code != 0 {
		return nil, errors.New("the server said: " + out.Desc)
	}
	var rows []map[string]any
	for _, line := range out.Data {
		row := map[string]any{}
		for i, v := range line {
			row[textOfValue(out.Columns[i][0])] = v
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// openTDengine takes a supertable. Under it, every set of labels has a table of its own, so a person's tables go as a whole.
func openTDengine(w *web) (ledger, error) {
	if w.a.path == "" {
		return nil, errors.New("name the database in the address, such as tdengine://user:password@host:6041/shop")
	}
	return &sqlLedger{web: w.basic(), name: backticks, one: "select count(*) as n from (select distinct tbname%s)", ask: askTDengine,
		value: func(v string) string { return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(v) + "'" },
		delete: func(ctx context.Context, d *sqlLedger, s series) error {
			tables, err := d.ask(ctx, d.web, "select distinct tbname as v"+d.from(s))
			for _, t := range tables {
				if err != nil {
					break
				}
				_, err = d.ask(ctx, d.web, "drop table if exists "+backticks(textOfValue(t["v"])))
			}
			return err
		}}, nil
}
