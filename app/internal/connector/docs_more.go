package connector

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	gocql "github.com/apache/cassandra-gocql-driver/v2"
	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

// dynamo reads whole tables to find a person, unless they are found by the table's own key.
type dynamo struct {
	*web
	oneDatabase
	known map[string][]string
}

// amazon signs every request with the access key in the address.
func amazon(w *web, service string) error {
	region := w.a.options["region"]
	if region == "" {
		if parts := strings.Split(w.a.host, "."); len(parts) > 3 && parts[0] == service {
			region = parts[1]
		}
	}
	if region == "" || w.a.user == "" || w.a.password == "" {
		return errors.New("the address needs an access key, its secret and a region")
	}
	signer := v4.NewSigner()
	key := aws.Credentials{AccessKeyID: w.a.user, SecretAccessKey: w.a.password}
	w.sign = func(r *http.Request, body []byte) {
		sum := sha256.Sum256(body)
		// It only fails without a key, and there is one.
		_ = signer.SignHTTP(r.Context(), key, r, hex.EncodeToString(sum[:]), service, region, time.Now())
	}
	return nil
}

func openDynamo(ctx context.Context, w *web) (shelf, error) {
	if err := amazon(w, "dynamodb"); err != nil {
		return nil, err
	}
	s := &dynamo{web: w, known: map[string][]string{}}
	_, err := s.tables(ctx)
	return s, err
}

func (s *dynamo) do(ctx context.Context, action string, in map[string]any, out any) error {
	return amazonCall(ctx, s.web, "DynamoDB_20120810."+action, "1.0", in, out)
}

// amazonCall is how most of Amazon's services take JSON. version is that of the format, not of the service.
func amazonCall(ctx context.Context, w *web, target, version string, in map[string]any, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	to := *w
	to.headers = map[string]string{"X-Amz-Target": target}
	b, _, err := to.raw(ctx, http.MethodPost, "/", "application/x-amz-json-"+version, body)
	if err != nil {
		return err
	}
	return readJSON(b, out)
}

func (s *dynamo) tables(ctx context.Context) ([]string, error) {
	var names []string
	in := map[string]any{}
	for {
		var out struct {
			Names []string `json:"TableNames"`
			Last  string   `json:"LastEvaluatedTableName"`
		}
		if err := s.do(ctx, "ListTables", in, &out); err != nil {
			return nil, err
		}
		names = append(names, out.Names...)
		if out.Last == "" {
			return names, nil
		}
		in["ExclusiveStartTableName"] = out.Last
	}
}

func (s *dynamo) keys(ctx context.Context, table string) ([]string, error) {
	if s.known[table] == nil {
		var out struct {
			Table struct {
				Keys []struct {
					Name string `json:"AttributeName"`
				} `json:"KeySchema"`
			} `json:"Table"`
		}
		if err := s.do(ctx, "DescribeTable", map[string]any{"TableName": table}, &out); err != nil {
			return nil, err
		}
		for _, k := range out.Table.Keys {
			s.known[table] = append(s.known[table], k.Name)
		}
	}
	return s.known[table], nil
}

// Every value here comes in a box that names its type, such as {"S": "text"}.
type attribute = map[string]any

func unbox(v any) any {
	box, ok := v.(attribute)
	if !ok {
		return nil
	}
	for kind, x := range box {
		switch kind {
		case "N":
			return json.Number(textOfValue(x))
		case "NULL":
			return nil
		case "L":
			list, _ := x.([]any)
			out := make([]any, len(list))
			for i, e := range list {
				out[i] = unbox(e)
			}
			return out
		case "M":
			m, _ := x.(map[string]any)
			out := map[string]any{}
			for name, e := range m {
				out[name] = unbox(e)
			}
			return out
		}
		return x // S, BOOL, B and sets
	}
	return nil
}

// box puts a changed value back in the type it had before.
func box(v, was any) attribute {
	old, _ := was.(attribute)
	switch x := v.(type) {
	case nil:
		return attribute{"NULL": true}
	case bool:
		return attribute{"BOOL": x}
	case json.Number:
		return attribute{"N": x.String()}
	case []any:
		for _, set := range []string{"SS", "NS", "BS"} {
			if _, ok := old[set]; ok {
				return attribute{set: x}
			}
		}
		list, _ := old["L"].([]any)
		out := make([]any, len(x))
		for i, e := range x {
			var before any
			if i < len(list) {
				before = list[i]
			}
			out[i] = box(e, before)
		}
		return attribute{"L": out}
	case map[string]any:
		m, _ := old["M"].(map[string]any)
		out := map[string]any{}
		for name, e := range x {
			out[name] = box(e, m[name])
		}
		return attribute{"M": out}
	}
	if _, ok := old["B"]; ok {
		return attribute{"B": v}
	}
	return attribute{"S": textOfValue(v)}
}

func (s *dynamo) read(ctx context.Context, action, table string, in map[string]any, visit func(document) error) error {
	keys, err := s.keys(ctx, table)
	if err != nil {
		return err
	}
	in["TableName"], in["ConsistentRead"] = table, true
	for {
		var out struct {
			Items []map[string]any `json:"Items"`
			Last  map[string]any   `json:"LastEvaluatedKey"`
		}
		if err := s.do(ctx, action, in, &out); err != nil {
			return err
		}
		for _, item := range out.Items {
			body := map[string]any{}
			for name, v := range item {
				body[name] = unbox(v)
			}
			id := ""
			for _, k := range keys {
				id += textOfValue(body[k]) + "\x00"
			}
			if err := visit(document{id: id, body: body, place: item}); err != nil {
				return err
			}
		}
		if len(out.Last) == 0 {
			return nil
		}
		in["ExclusiveStartKey"] = out.Last
	}
}

func (s *dynamo) all(ctx context.Context, table string, visit func(document) error) error {
	return s.read(ctx, "Scan", table, map[string]any{}, visit)
}

func (s *dynamo) find(ctx context.Context, table string, w where, visit func(document) error) error {
	return s.all(ctx, table, visit)
}

func (s *dynamo) key(table string, d document) map[string]any {
	key := map[string]any{}
	for _, k := range s.known[table] {
		key[k] = d.place.(map[string]any)[k]
	}
	return key
}

func (s *dynamo) save(ctx context.Context, table string, d document, changed []string) error {
	names, values := map[string]string{}, map[string]any{}
	var set, drop []string
	for i, name := range changed {
		n := strconv.Itoa(i)
		names["#n"+n] = name
		if v, ok := d.body[name]; ok {
			values[":v"+n] = box(v, d.place.(map[string]any)[name])
			set = append(set, "#n"+n+" = :v"+n)
		} else {
			drop = append(drop, "#n"+n)
		}
	}
	names["#k"] = s.known[table][0]
	do := ""
	if len(set) > 0 {
		do = "SET " + strings.Join(set, ", ")
	}
	if len(drop) > 0 {
		do += " REMOVE " + strings.Join(drop, ", ")
	}
	in := map[string]any{"TableName": table, "Key": s.key(table, d), "UpdateExpression": strings.TrimSpace(do), "ExpressionAttributeNames": names,
		// Without this, a record that was deleted just now would come back with only the changed fields.
		"ConditionExpression": "attribute_exists(#k)"}
	if len(values) > 0 {
		in["ExpressionAttributeValues"] = values
	}
	return s.do(ctx, "UpdateItem", in, nil)
}

func (s *dynamo) remove(ctx context.Context, table string, d document) error {
	return s.do(ctx, "DeleteItem", map[string]any{"TableName": table, "Key": s.key(table, d)}, nil)
}

// neo4j treats a label as a table and its nodes as rows. Relationships go with a node that is deleted.
type neo4j struct {
	*web
	database string
}

const neo4jID = "elementId"

func openNeo4j(ctx context.Context, w *web) (shelf, error) {
	w.basic()
	s := &neo4j{web: w, database: w.a.path}
	if s.database == "" {
		s.database = "neo4j"
	}
	return s, s.run(ctx, "RETURN 1", nil, nil)
}

func (s *neo4j) run(ctx context.Context, query string, params map[string]any, visit func(row []any) error) error {
	var out struct {
		Data struct {
			Values [][]any `json:"values"`
		} `json:"data"`
	}
	if params == nil {
		params = map[string]any{}
	}
	if err := s.call(ctx, http.MethodPost, "/db/"+url.PathEscape(s.database)+"/query/v2", map[string]any{"statement": query, "parameters": params}, &out); err != nil {
		return err
	}
	for _, row := range out.Data.Values {
		if visit != nil {
			if err := visit(row); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *neo4j) names(ctx context.Context, query string) ([]string, error) {
	var out []string
	err := s.run(ctx, query, nil, func(row []any) error {
		out = append(out, textOfValue(row[0]))
		return nil
	})
	return out, err
}

func (s *neo4j) tables(ctx context.Context) ([]string, error) {
	return s.names(ctx, "CALL db.labels()")
}

func (s *neo4j) databases(ctx context.Context) ([]string, error) {
	names, err := s.names(ctx, "SHOW DATABASES YIELD name RETURN name")
	return slices.DeleteFunc(names, func(n string) bool { return n == "system" }), err
}

func (s *neo4j) nodes(ctx context.Context, table, where string, params map[string]any, visit func(document) error) error {
	params["last"], params["page"] = "", page
	for {
		n := 0
		err := s.run(ctx, "MATCH (n:"+backticks(table)+") WHERE elementId(n) > $last AND ("+where+") RETURN elementId(n), properties(n) ORDER BY elementId(n) LIMIT $page", params, func(row []any) error {
			body, _ := row[1].(map[string]any)
			id := textOfValue(row[0])
			n++
			params["last"] = id
			return visit(document{id: id, body: body})
		})
		if err != nil || n < page {
			return err
		}
	}
}

func (s *neo4j) all(ctx context.Context, table string, visit func(document) error) error {
	return s.nodes(ctx, table, "true", map[string]any{}, visit)
}

func (s *neo4j) find(ctx context.Context, table string, w where, visit func(document) error) error {
	if w.column == neo4jID {
		return s.nodes(ctx, table, "elementId(n) IN $values", map[string]any{"values": w.values}, visit)
	}
	return s.nodes(ctx, table, "any(x IN CASE WHEN n[$field] IS :: LIST<ANY> THEN n[$field] ELSE [n[$field]] END WHERE toStringOrNull(x) =~ $pattern)",
		map[string]any{"field": w.column, "pattern": loosely(w)}, visit)
}

func (s *neo4j) save(ctx context.Context, _ string, d document, changed []string) error {
	next := map[string]any{}
	for _, name := range changed {
		next[name] = d.body[name] // null takes a property away
	}
	return s.run(ctx, "MATCH (n) WHERE elementId(n) = $id SET n += $next", map[string]any{"id": d.id, "next": next}, nil)
}

func (s *neo4j) remove(ctx context.Context, _ string, d document) error {
	return s.run(ctx, "MATCH (n) WHERE elementId(n) = $id DETACH DELETE n", map[string]any{"id": d.id}, nil)
}

// cassandra works with Apache Cassandra and ScyllaDB. A column can only be searched quickly when it is part of the key,
// so Vowtro reads the whole table.
type cassandra struct {
	s     *gocql.Session
	space string
	known map[string][]string
}

func openCassandra(n network, k Kind, dsn string) (opener, address, error) {
	a, err := n.readAddress(dsn, k)
	if err != nil {
		return nil, a, err
	}
	port, err := strconv.Atoi(a.port)
	if err != nil || a.path == "" {
		return nil, a, fmt.Errorf("write the address like this: %s", k.Address)
	}
	return func(ctx context.Context) (store, error) {
		c := gocql.NewCluster(a.host)
		c.Port, c.Keyspace, c.Consistency, c.PageSize, c.NumConns = port, a.path, gocql.Quorum, page, 1
		c.ConnectTimeout, c.Timeout, c.WriteTimeout = 10*time.Second, 30*time.Second, 30*time.Second
		c.Dialer, c.Logger = dialer(n.dial), gocql.NewLogger(gocql.LogLevelNone)
		if a.user != "" {
			c.Authenticator = gocql.PasswordAuthenticator{Username: a.user, Password: a.password}
		}
		if t := a.tlsConfig(); t != nil {
			c.SslOpts = &gocql.SslOptions{Config: t, EnableHostVerification: a.tls == "true"}
		}
		s, err := c.CreateSession()
		if err != nil {
			return nil, a.plain(err)
		}
		return &documents{shelf: &cassandra{s: s, space: a.path, known: map[string][]string{}}}, nil
	}, a, nil
}

func (s *cassandra) close() { s.s.Close() }

func (s *cassandra) texts(ctx context.Context, query string, args ...any) ([]string, error) {
	iter := s.s.Query(query, args...).IterContext(ctx)
	var out []string
	var v string
	for iter.Scan(&v) {
		out = append(out, v)
	}
	return out, iter.Close()
}

func (s *cassandra) tables(ctx context.Context) ([]string, error) {
	return s.texts(ctx, "select table_name from system_schema.tables where keyspace_name = ?", s.space)
}

func (s *cassandra) databases(ctx context.Context) ([]string, error) {
	names, err := s.texts(ctx, "select keyspace_name from system_schema.keyspaces")
	return slices.DeleteFunc(names, func(n string) bool { return strings.HasPrefix(n, "system") }), err
}

func (s *cassandra) keys(ctx context.Context, table string) ([]string, error) {
	if s.known[table] == nil {
		iter := s.s.Query("select column_name, kind from system_schema.columns where keyspace_name = ? and table_name = ?", s.space, table).IterContext(ctx)
		var name, kind string
		for iter.Scan(&name, &kind) {
			if kind == "partition_key" || kind == "clustering" {
				s.known[table] = append(s.known[table], name)
			}
		}
		if err := iter.Close(); err != nil {
			return nil, err
		}
	}
	return s.known[table], nil
}

func (s *cassandra) all(ctx context.Context, table string, visit func(document) error) error {
	keys, err := s.keys(ctx, table)
	if err != nil || len(keys) == 0 {
		return err
	}
	iter := s.s.Query("select json * from " + doubled(table)).IterContext(ctx)
	defer iter.Close()
	var row string
	for iter.Scan(&row) {
		var in map[string]any
		if err := readJSON([]byte(row), &in); err != nil {
			return err
		}
		body, id := map[string]any{}, ""
		for name, v := range in {
			// A name with capitals comes in quotes of its own.
			body[strings.ReplaceAll(strings.Trim(name, `"`), `""`, `"`)] = v
		}
		for _, k := range keys {
			id += textOfValue(body[k]) + "\x00"
		}
		if err := visit(document{id: id, body: body}); err != nil {
			return err
		}
	}
	return iter.Close()
}

func (s *cassandra) find(ctx context.Context, table string, _ where, visit func(document) error) error {
	return s.all(ctx, table, visit)
}

func (s *cassandra) by(table string, d document) (string, []any, error) {
	var parts []string
	var args []any
	for _, k := range s.known[table] {
		v, err := json.Marshal(d.body[k])
		if err != nil {
			return "", nil, err
		}
		parts, args = append(parts, doubled(k)+" = fromJson(?)"), append(args, string(v))
	}
	return strings.Join(parts, " and "), args, nil
}

func (s *cassandra) save(ctx context.Context, table string, d document, changed []string) error {
	var set []string
	var args []any
	for _, name := range changed {
		v, err := json.Marshal(d.body[name])
		if err != nil {
			return err
		}
		set, args = append(set, doubled(name)+" = fromJson(?)"), append(args, string(v))
	}
	where, keys, err := s.by(table, d)
	if err != nil {
		return err
	}
	return s.s.Query("update "+doubled(table)+" set "+strings.Join(set, ", ")+" where "+where, append(args, keys...)...).ExecContext(ctx)
}

func (s *cassandra) remove(ctx context.Context, table string, d document) error {
	where, keys, err := s.by(table, d)
	if err != nil {
		return err
	}
	return s.s.Query("delete from "+doubled(table)+" where "+where, keys...).ExecContext(ctx)
}

// hbase goes through HBase's own REST server. A field is written as family:name.
type hbase struct {
	*web
	oneDatabase
}

func openHBase(ctx context.Context, w *web) (shelf, error) {
	w.basic()
	s := &hbase{web: w}
	_, err := s.tables(ctx)
	return s, err
}

func (s *hbase) tables(ctx context.Context) ([]string, error) {
	var out struct {
		Table []struct {
			Name string `json:"name"`
		} `json:"table"`
	}
	err := s.call(ctx, http.MethodGet, "/", nil, &out)
	var names []string
	for _, t := range out.Table {
		names = append(names, t.Name)
	}
	return names, err
}

type hbaseCell struct {
	Column string `json:"column"`
	Value  string `json:"$"`
}

type hbaseRow struct {
	Key  string      `json:"key"`
	Cell []hbaseCell `json:"Cell"`
}

func (s *hbase) all(ctx context.Context, table string, visit func(document) error) error {
	_, h, err := s.raw(ctx, http.MethodPut, "/"+url.PathEscape(table)+"/scanner", "text/xml", fmt.Appendf(nil, `<Scanner batch="%d"/>`, page*20))
	if err != nil {
		return gone(err)
	}
	// Only the path counts, so an answer cannot send the sign-in to another server.
	at, err := url.Parse(h.Get("Location"))
	if err != nil || at.Path == "" {
		return errors.New("the server gave an unusable answer")
	}
	defer func() { _ = s.call(context.WithoutCancel(ctx), http.MethodDelete, at.EscapedPath(), nil, nil) }()
	open := document{}
	for {
		b, _, err := s.raw(ctx, http.MethodGet, at.EscapedPath(), "", nil)
		if err != nil {
			return err
		}
		var out struct {
			Row []hbaseRow `json:"Row"`
		}
		if err := readJSON(b, &out); err != nil {
			return err
		}
		if len(out.Row) == 0 {
			if open.body != nil {
				return visit(open)
			}
			return nil
		}
		for _, r := range out.Row {
			key, err := base64.StdEncoding.DecodeString(r.Key)
			if err != nil {
				return err
			}
			// A wide row can be spread over two answers.
			if open.body != nil && open.id != string(key) {
				if err := visit(open); err != nil {
					return err
				}
				open = document{}
			}
			if open.body == nil {
				open = document{id: string(key), body: map[string]any{}}
			}
			for _, c := range r.Cell {
				name, err1 := base64.StdEncoding.DecodeString(c.Column)
				value, err2 := base64.StdEncoding.DecodeString(c.Value)
				if err := errors.Join(err1, err2); err != nil {
					return err
				}
				open.body[string(name)] = string(value)
			}
		}
	}
}

func (s *hbase) find(ctx context.Context, table string, _ where, visit func(document) error) error {
	return s.all(ctx, table, visit)
}

func (s *hbase) save(ctx context.Context, table string, d document, changed []string) error {
	row := hbaseRow{Key: base64.StdEncoding.EncodeToString([]byte(d.id))}
	at := "/" + url.PathEscape(table) + "/" + url.PathEscape(d.id)
	for _, name := range changed {
		v, ok := d.body[name]
		if !ok {
			if err := gone(s.call(ctx, http.MethodDelete, at+"/"+url.PathEscape(name), nil, nil)); err != nil {
				return err
			}
			continue
		}
		row.Cell = append(row.Cell, hbaseCell{base64.StdEncoding.EncodeToString([]byte(name)), base64.StdEncoding.EncodeToString([]byte(textOfValue(v)))})
	}
	if len(row.Cell) == 0 {
		return nil
	}
	return s.call(ctx, http.MethodPut, at, map[string]any{"Row": []hbaseRow{row}}, nil)
}

func (s *hbase) remove(ctx context.Context, table string, d document) error {
	return gone(s.call(ctx, http.MethodDelete, "/"+url.PathEscape(table)+"/"+url.PathEscape(d.id), nil, nil))
}
