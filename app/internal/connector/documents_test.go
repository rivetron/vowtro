package connector

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	gocql "github.com/apache/cassandra-gocql-driver/v2"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// shelfCase says how a test fills a store. The rest is the same for all of them.
type shelfCase struct {
	// key is the field that people are linked by.
	key string
	// flat stores have no fields inside others.
	flat bool
	// rename changes the names of fields, for stores with rules about names.
	rename func(string) string
	// tables changes the names of tables.
	tables func(string) string
	reset  func(ctx context.Context, s shelf, table string) error
	put    func(ctx context.Context, s shelf, table, id string, body map[string]any) error
}

// mongoShelf lets MongoDB, which has a connector of its own, go through the same life.
type mongoShelf struct {
	shelf
	db *mongo.Database
}

func (s mongoShelf) all(ctx context.Context, table string, visit func(document) error) error {
	cursor, err := s.db.Collection(table).Find(ctx, bson.D{})
	if err != nil {
		return err
	}
	var all []map[string]any
	if err := cursor.All(ctx, &all); err != nil {
		return err
	}
	for _, body := range all {
		if err := visit(document{body: body}); err != nil {
			return err
		}
	}
	return nil
}

func webOf(s shelf) *web {
	switch x := s.(type) {
	case *elastic:
		return x.web
	case *couch:
		return x.web
	case *solr:
		return x.web
	case *meili:
		return x.web
	case *qdrant:
		return x.web
	case *weaviate:
		return x.web
	case *chroma:
		return x.web
	case *hbase:
		return x.web
	}
	return nil
}

func ignoring(err error, statuses ...int) error {
	if slices.Contains(statuses, statusOf(err)) {
		return nil
	}
	return err
}

var elasticCase = shelfCase{key: "_id",
	reset: func(ctx context.Context, s shelf, table string) error {
		return ignoring(webOf(s).call(ctx, http.MethodDelete, "/"+table, nil, nil), 404)
	},
	put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
		return webOf(s).call(ctx, http.MethodPut, "/"+table+"/_doc/"+id+"?refresh=true", body, nil)
	}}

var cassandraCase = shelfCase{key: "id", flat: true,
	reset: func(ctx context.Context, s shelf, table string) error {
		c := s.(*cassandra)
		return errors.Join(c.s.Query("drop table if exists "+table).ExecContext(ctx),
			c.s.Query("create table "+table+" (id text primary key, email text, phone text, name text, marketing boolean, tags list<text>, customer_id text, address text, total int, ip text)").ExecContext(ctx))
	},
	put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		return s.(*cassandra).s.Query("insert into "+table+" json ?", string(b)).ExecContext(ctx)
	}}

var shelfCases = map[string]shelfCase{
	"elasticsearch": elasticCase, "opensearch": elasticCase, "cassandra": cassandraCase, "scylladb": cassandraCase,
	"mongodb": {key: "_id",
		reset: func(ctx context.Context, s shelf, table string) error {
			return s.(mongoShelf).db.Collection(table).Drop(ctx)
		},
		put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
			body["_id"] = id
			_, err := s.(mongoShelf).db.Collection(table).InsertOne(ctx, body)
			return err
		}},
	"couchdb": {key: "_id",
		reset: func(ctx context.Context, s shelf, table string) error {
			return errors.Join(ignoring(webOf(s).call(ctx, http.MethodDelete, "/"+table, nil, nil), 404), webOf(s).call(ctx, http.MethodPut, "/"+table, nil, nil))
		},
		put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
			return webOf(s).call(ctx, http.MethodPut, "/"+table+"/"+id, body, nil)
		}},
	"dynamodb": {key: "id",
		reset: func(ctx context.Context, s shelf, table string) error {
			d := s.(*dynamo)
			return errors.Join(ignoring(d.do(ctx, "DeleteTable", map[string]any{"TableName": table}, nil), 400),
				d.do(ctx, "CreateTable", map[string]any{"TableName": table, "BillingMode": "PAY_PER_REQUEST",
					"AttributeDefinitions": []any{map[string]string{"AttributeName": "id", "AttributeType": "S"}},
					"KeySchema":            []any{map[string]string{"AttributeName": "id", "KeyType": "HASH"}}}, nil))
		},
		put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
			// Through JSON, so that numbers and lists have the types that box expects.
			b, err := json.Marshal(body)
			if err != nil {
				return err
			}
			var plain map[string]any
			if err := readJSON(b, &plain); err != nil {
				return err
			}
			item := map[string]any{}
			for name, v := range plain {
				item[name] = box(v, nil)
			}
			if body["tags"] != nil {
				item["tags"] = attribute{"SS": body["tags"]}
			}
			return s.(*dynamo).do(ctx, "PutItem", map[string]any{"TableName": table, "Item": item}, nil)
		}},
	"neo4j": {key: "id", flat: true,
		reset: func(ctx context.Context, s shelf, table string) error {
			return s.(*neo4j).run(ctx, "MATCH (n:"+table+") DETACH DELETE n", nil, nil)
		},
		put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
			return s.(*neo4j).run(ctx, "CREATE (n:"+table+") SET n = $body", map[string]any{"body": body}, nil)
		}},
	"meilisearch": {key: "id",
		reset: func(ctx context.Context, s shelf, table string) error {
			m := s.(*meili)
			_ = m.wait(ctx, http.MethodDelete, "/indexes/"+table, nil)
			m.ids[table] = "id"
			return m.wait(ctx, http.MethodPost, "/indexes", map[string]string{"uid": table, "primaryKey": "id"})
		},
		put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
			return s.(*meili).wait(ctx, http.MethodPost, "/indexes/"+table+"/documents", []any{body})
		}},
	"solr": {key: "id", flat: true,
		rename: func(s string) string {
			if s == "marketing" {
				return "marketing_b"
			}
			if s == "id" || s == "tags" {
				return s
			}
			return s + "_s"
		},
		reset: func(ctx context.Context, s shelf, table string) error {
			return s.(*solr).update(ctx, table, map[string]any{"delete": map[string]any{"query": "*:*"}})
		},
		put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
			delete(body, "tags")
			return s.(*solr).update(ctx, table, []any{body})
		}},
	"qdrant": {key: "id",
		reset: func(ctx context.Context, s shelf, table string) error {
			return errors.Join(webOf(s).call(ctx, http.MethodDelete, "/collections/"+table, nil, nil),
				webOf(s).call(ctx, http.MethodPut, "/collections/"+table, map[string]any{"vectors": map[string]any{"size": 2, "distance": "Cosine"}}, nil))
		},
		put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
			delete(body, "id")
			return webOf(s).call(ctx, http.MethodPut, "/collections/"+table+"/points?wait=true", map[string]any{"points": []any{
				map[string]any{"id": json.Number(id), "vector": []float64{0.1, 0.2}, "payload": body}}}, nil)
		}},
	"weaviate": {key: "id", flat: true,
		tables: func(s string) string { return strings.ToUpper(s[:1]) + s[1:] },
		reset: func(ctx context.Context, s shelf, table string) error {
			return errors.Join(webOf(s).call(ctx, http.MethodDelete, "/v1/schema/"+table, nil, nil),
				webOf(s).call(ctx, http.MethodPost, "/v1/schema", map[string]any{"class": table, "vectorizer": "none"}, nil))
		},
		put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
			delete(body, "id")
			return webOf(s).call(ctx, http.MethodPost, "/v1/objects", map[string]any{"class": table, "id": uuidFor(id), "properties": body, "vector": []float64{0.1, 0.2}}, nil)
		}},
	"chroma": {key: "id", flat: true,
		reset: func(ctx context.Context, s shelf, table string) error {
			c := s.(*chroma)
			err := errors.Join(ignoring(c.call(ctx, http.MethodDelete, c.base+"/"+table, nil, nil), 404), c.call(ctx, http.MethodPost, c.base, map[string]any{"name": table}, nil))
			_, err2 := c.tables(ctx)
			return errors.Join(err, err2)
		},
		put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
			c := s.(*chroma)
			delete(body, "id")
			delete(body, "tags")
			return c.call(ctx, http.MethodPost, c.base+"/"+c.ids[table]+"/add", map[string]any{"ids": []string{id}, "metadatas": []any{body},
				"embeddings": []any{[]float64{0.1, 0.2}}, "documents": []string{"words"}}, nil)
		}},
	"milvus": {key: "id", flat: true,
		reset: func(ctx context.Context, s shelf, table string) error {
			m := s.(*milvus)
			_ = m.do(ctx, "collections/drop", map[string]any{"collectionName": table}, nil)
			return m.do(ctx, "collections/create", map[string]any{"collectionName": table, "dimension": 2, "idType": "VarChar", "primaryFieldName": "id",
				"params": map[string]any{"max_length": "60"}}, nil)
		},
		put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
			body["vector"] = []float64{0.1, 0.2}
			return s.(*milvus).do(ctx, "entities/insert", map[string]any{"collectionName": table, "data": []any{body}}, nil)
		}},
	"hbase": {key: "row", flat: true,
		rename: func(s string) string {
			if s == "row" {
				return s
			}
			return "d:" + s
		},
		reset: func(ctx context.Context, s shelf, table string) error {
			w := webOf(s)
			_, _, err := w.raw(ctx, http.MethodDelete, "/"+table+"/schema", "", nil)
			_, _, err2 := w.raw(ctx, http.MethodPut, "/"+table+"/schema", "text/xml", []byte(`<TableSchema name="`+table+`"><ColumnSchema name="d"/></TableSchema>`))
			return errors.Join(ignoring(err, 404), err2)
		},
		put: func(ctx context.Context, s shelf, table, id string, body map[string]any) error {
			row := hbaseRow{Key: base64.StdEncoding.EncodeToString([]byte(id))}
			for name, v := range body {
				if name != "row" && name != "d:tags" {
					row.Cell = append(row.Cell, hbaseCell{base64.StdEncoding.EncodeToString([]byte(name)), base64.StdEncoding.EncodeToString([]byte(fmt.Sprint(v)))})
				}
			}
			return webOf(s).call(ctx, http.MethodPut, "/"+table+"/"+id, map[string]any{"Row": []hbaseRow{row}}, nil)
		}},
}

func uuidFor(id string) string { return "00000000-0000-4000-8000-0000000000" + ("0" + id)[len(id)-1:] }

func TestDocumentStores(t *testing.T) {
	for id, c := range shelfCases {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			lifeOnShelf(t, id, testAddress(t, id), c)
		})
	}
}

func lifeOnShelf(t *testing.T, id, dsn string, c shelfCase) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	name := func(s string) string {
		if c.rename != nil {
			return c.rename(s)
		}
		return s
	}
	table := func(s string) string {
		if c.tables != nil {
			return c.tables(s)
		}
		return s
	}
	if id == "cassandra" || id == "scylladb" {
		keyspace(t, dsn)
	}
	k, _ := FindKind(id)
	link := func(id_ string) string {
		if id == "weaviate" {
			return uuidFor(id_)
		}
		return id_
	}
	people, orders, visits := table("vt_customers"), table("vt_orders"), table("vt_visits")
	use := func(do func(s shelf) error) {
		t.Helper()
		if id == "mongodb" {
			client, db, err := network{allowPrivate: true}.mongo(ctx, dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Disconnect(context.WithoutCancel(ctx))
			if err := do(mongoShelf{db: db}); err != nil {
				t.Fatal(err)
			}
			return
		}
		if err := lookAt(ctx, k, dsn, Options{}, func(s store) error { return do(s.(*documents).shelf) }); err != nil {
			t.Fatal(err)
		}
	}
	use(func(s shelf) error {
		for _, name := range []string{people, orders, visits} {
			if err := c.reset(ctx, s, name); err != nil {
				return err
			}
		}
		put := func(table, id string, body map[string]any) error {
			out := map[string]any{}
			for k, v := range body {
				out[name(k)] = v
			}
			if c.key != "_id" {
				out[c.key] = id
			}
			return c.put(ctx, s, table, id, out)
		}
		person := func(email, phone, who string) map[string]any {
			p := map[string]any{"email": email, "phone": phone, "name": who, "marketing": true, "tags": []string{"a", "b"}}
			if !c.flat {
				p["contact"] = map[string]any{"city": "City of " + who, "zip": 7}
			}
			return p
		}
		return errors.Join(
			put(people, "1", person(" Asha@Example.com", "+91 98765-43210", "Asha")),
			put(people, "2", person("jose@example.com", "+34 600", "Jose")),
			put(people, "3", person("josé@example.com", "+34 601", "José")),
			put(people, "4", person("o'brien@example.com", "+44 1", "Miles")),
			put(orders, "10", map[string]any{"customer_id": link("1"), "address": "Pune", "total": 500}),
			put(orders, "11", map[string]any{"customer_id": link("1"), "address": "Mumbai", "total": 700}),
			put(orders, "12", map[string]any{"customer_id": link("2"), "address": "Madrid", "total": 90}),
			put(visits, "20", map[string]any{"customer_id": link("1"), "ip": "10.0.0.1"}),
			put(visits, "21", map[string]any{"customer_id": link("2"), "ip": "10.0.0.2"}))
	})

	opts := Options{Identity: "email", AllowPrivateNetworks: true}
	cfg := map[string]any{"dsn": dsn, "table": people, "match_column": name("email"), "key_column": c.key, "id_column": c.key, "action": "delete",
		"stop_column": name("marketing"), "stop_value": "false", "start_value": "true", "related": []map[string]any{
			{"table": orders, "column": name("customer_id"), "action": "clear", "mask_columns": []string{name("address")}},
			{"table": visits, "column": name("customer_id"), "action": "delete"}}}
	open := func(change map[string]any, o Options) Connector {
		t.Helper()
		merged := maps.Clone(cfg)
		maps.Copy(merged, change)
		raw, err := json.Marshal(merged)
		if err != nil {
			t.Fatal(err)
		}
		conn, err := Open(id, raw, o)
		if err != nil {
			t.Fatal(err)
		}
		return conn
	}
	conn := open(nil, opts)
	who := func(email string) Call { return Call{ID: "1", Subject: Subject{Email: email}} }
	asha := who("asha@example.com")
	found := func(c Call, want int) {
		t.Helper()
		if n, err := conn.Find(ctx, c); err != nil || n != want {
			t.Errorf("found %d of %s, want %d: %v", n, c.Subject.Email, want, err)
		}
	}
	if err := conn.Test(ctx); err != nil {
		t.Fatalf("the test of good settings failed: %v", err)
	}
	for _, bad := range []map[string]any{{"match_column": "nothing"}, {"table": table("vt_nothing")}} {
		if err := open(bad, opts).Test(ctx); err == nil {
			t.Errorf("settings with a mistake passed the test: %v", bad)
		}
	}
	found(asha, 1)
	found(who("jose@example.com"), 1)
	found(who("josé@example.com"), 1)
	found(who("o'brien@example.com"), 1)
	found(who("example.com"), 0)
	found(who(`.*`), 0)
	found(who(`x" OR "1"="1`), 0)
	if n, err := open(map[string]any{"match_column": name("phone")}, Options{Identity: "phone", AllowPrivateNetworks: true}).Find(ctx, Call{Subject: Subject{Phone: "+919876543210"}}); err != nil || n != 1 {
		t.Errorf("found %d by phone: %v", n, err)
	}
	inUse := func(c Call, want int) {
		t.Helper()
		if n, err := conn.InUse(ctx, c); err != nil || n != want {
			t.Errorf("in use %d for %s, want %d: %v", n, c.Subject.Email, want, err)
		}
	}
	inUse(asha, 1)
	if err := conn.Stop(ctx, asha); err != nil {
		t.Fatal(err)
	}
	inUse(asha, 0)
	inUse(who("jose@example.com"), 1)
	if err := conn.Start(ctx, asha); err != nil {
		t.Fatal(err)
	}
	inUse(asha, 1)
	if err := conn.Start(ctx, who("nobody@example.com")); !errors.Is(err, ErrUnknown) {
		t.Errorf("starting for a stranger gave %v", err)
	}
	if ids, err := conn.(Identifier).OwnIDs(ctx, asha); err != nil || !slices.Equal(ids, []string{link("1")}) {
		t.Errorf("own IDs %v: %v", ids, err)
	}
	key := []byte("a key")
	if back, err := conn.(Matcher).Match(ctx, key, [][]byte{MatchHash(key, "email", "asha@example.com")}); err != nil || len(back) != 1 {
		t.Errorf("matched %v: %v", back, err)
	}
	want := orders + "." + name("address")
	if !c.flat {
		want = people + ".contact.city"
	}
	if fields, err := conn.(Describer).Fields(ctx); err != nil || !slices.ContainsFunc(fields, func(f Field) bool { return f.Name == want }) {
		t.Errorf("fields %v miss %s: %v", fields, want, err)
	}
	if columns, err := Columns(ctx, dsn, opts); err != nil || !slices.ContainsFunc(columns, func(x Column) bool { return x.Table == people && x.Name == c.key && x.Key }) {
		t.Errorf("no key among the columns %+v: %v", columns, err)
	}
	copy, err := conn.(Reader).Read(ctx, asha)
	if err != nil || len(copy) != 3 {
		t.Fatalf("copied %+v: %v", copy, err)
	}
	all, _ := json.Marshal(copy)
	for _, want := range []string{"Asha", "Pune", "Mumbai", "10.0.0.1"} {
		if !strings.Contains(string(all), want) {
			t.Errorf("the copy misses %s: %s", want, all)
		}
	}
	if strings.Contains(string(all), "Madrid") {
		t.Errorf("the copy has someone else's rows: %s", all)
	}

	text := func(table string) string {
		out := ""
		use(func(s shelf) error {
			return s.all(ctx, table, func(d document) error {
				b, err := json.Marshal(d.body)
				out += string(b)
				return err
			})
		})
		return out
	}
	if !c.flat {
		keep := open(map[string]any{"action": "clear", "clear_columns": []string{"contact.city", "tags"}, "mask_columns": []string{"email", "phone", "name"}, "related": nil}, opts)
		if n, err := keep.Delete(ctx, who("jose@example.com")); err != nil || n != 1 {
			t.Errorf("cleared %d: %v", n, err)
		}
		left := text(people)
		if strings.Contains(left, "Jose") || strings.Contains(left, "jose@") || !strings.Contains(left, "City of José") || strings.Count(left, `"zip":7`) != 4 {
			t.Errorf("after emptying: %s", left)
		}
	}
	if n, err := conn.Delete(ctx, asha); err != nil || n != 4 {
		t.Fatalf("deleted %d, want 4: %v", n, err)
	}
	found(asha, 0)
	found(who("josé@example.com"), 1)
	if left := text(orders); strings.Contains(left, "Pune") || strings.Contains(left, "Mumbai") || !strings.Contains(left, "Madrid") || strings.Count(left, "masked-") != 2 || !strings.Contains(left, "500") {
		t.Errorf("orders after deleting: %s", left)
	}
	if left := text(visits); strings.Contains(left, "10.0.0.1") || !strings.Contains(left, "10.0.0.2") {
		t.Errorf("visits after deleting: %s", left)
	}
}

func keyspace(t *testing.T, dsn string) {
	t.Helper()
	a, err := network{allowPrivate: true}.readAddress(dsn, Kind{Schemes: []string{"cassandra", "scylladb"}, Port: "9042"})
	if err != nil {
		t.Fatal(err)
	}
	c := gocql.NewCluster(a.hostPort())
	c.Timeout, c.ConnectTimeout = 30*time.Second, 30*time.Second
	s, err := c.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Query("create keyspace if not exists " + a.path + " with replication = {'class': 'NetworkTopologyStrategy', 'replication_factor': 1}").Exec(); err != nil {
		t.Fatal(err)
	}
}
