package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Stores for vectors keep a few fields next to each vector. A vector that was made from somebody's words can give them
// away again, so deleting the record is better than emptying its fields.

type qdrant struct {
	*web
	oneDatabase
}

func openQdrant(ctx context.Context, w *web) (shelf, error) {
	if w.a.password != "" {
		w.headers["api-key"] = w.a.password
	}
	s := &qdrant{web: w}
	_, err := s.tables(ctx)
	return s, err
}

func (s *qdrant) tables(ctx context.Context) ([]string, error) {
	var out struct {
		Result struct {
			Collections []struct {
				Name string `json:"name"`
			} `json:"collections"`
		} `json:"result"`
	}
	err := s.call(ctx, http.MethodGet, "/collections", nil, &out)
	var names []string
	for _, c := range out.Result.Collections {
		names = append(names, c.Name)
	}
	return names, err
}

func (s *qdrant) points(table string) string {
	return "/collections/" + url.PathEscape(table) + "/points"
}

func (s *qdrant) all(ctx context.Context, table string, visit func(document) error) error {
	var from any
	for {
		var out struct {
			Result struct {
				Points []struct {
					ID      any            `json:"id"`
					Payload map[string]any `json:"payload"`
				} `json:"points"`
				Next any `json:"next_page_offset"`
			} `json:"result"`
		}
		in := map[string]any{"limit": page, "with_payload": true, "with_vector": false}
		if from != nil {
			in["offset"] = from
		}
		if err := s.call(ctx, http.MethodPost, s.points(table)+"/scroll", in, &out); err != nil {
			return gone(err)
		}
		for _, p := range out.Result.Points {
			if p.Payload == nil {
				p.Payload = map[string]any{}
			}
			if err := visit(document{id: textOfValue(p.ID), body: p.Payload, place: p.ID}); err != nil {
				return err
			}
		}
		if from = out.Result.Next; from == nil {
			return nil
		}
	}
}

func (s *qdrant) find(ctx context.Context, table string, _ where, visit func(document) error) error {
	return s.all(ctx, table, visit)
}

func (s *qdrant) save(ctx context.Context, table string, d document, _ []string) error {
	return s.call(ctx, http.MethodPut, s.points(table)+"/payload?wait=true", map[string]any{"payload": d.body, "points": []any{d.place}}, nil)
}

func (s *qdrant) remove(ctx context.Context, table string, d document) error {
	return s.call(ctx, http.MethodPost, s.points(table)+"/delete?wait=true", map[string]any{"points": []any{d.place}}, nil)
}

type weaviate struct {
	*web
	oneDatabase
}

func openWeaviate(ctx context.Context, w *web) (shelf, error) {
	w.bearer()
	s := &weaviate{web: w}
	_, err := s.tables(ctx)
	return s, err
}

func (s *weaviate) tables(ctx context.Context) ([]string, error) {
	var out struct {
		Classes []struct {
			Name string `json:"class"`
		} `json:"classes"`
	}
	err := s.call(ctx, http.MethodGet, "/v1/schema", nil, &out)
	var names []string
	for _, c := range out.Classes {
		names = append(names, c.Name)
	}
	return names, err
}

func (s *weaviate) all(ctx context.Context, table string, visit func(document) error) error {
	names, err := s.tables(ctx)
	if err != nil || !slices.Contains(names, table) {
		return err
	}
	after := ""
	for {
		var out struct {
			Objects []struct {
				ID         string         `json:"id"`
				Properties map[string]any `json:"properties"`
			} `json:"objects"`
		}
		q := url.Values{"class": {table}, "limit": {"100"}, "after": {after}}
		if err := s.call(ctx, http.MethodGet, "/v1/objects?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		for _, o := range out.Objects {
			if o.Properties == nil {
				o.Properties = map[string]any{}
			}
			if err := visit(document{id: o.ID, body: o.Properties}); err != nil {
				return err
			}
			after = o.ID
		}
		if len(out.Objects) < 100 {
			return nil
		}
	}
}

func (s *weaviate) find(ctx context.Context, table string, _ where, visit func(document) error) error {
	return s.all(ctx, table, visit)
}

func (s *weaviate) object(table string, d document) string {
	return "/v1/objects/" + url.PathEscape(table) + "/" + url.PathEscape(d.id)
}

func (s *weaviate) save(ctx context.Context, table string, d document, changed []string) error {
	next := map[string]any{}
	for _, name := range changed {
		next[name] = d.body[name] // null takes the field out
	}
	return s.call(ctx, http.MethodPatch, s.object(table, d), map[string]any{"class": table, "id": d.id, "properties": next}, nil)
}

func (s *weaviate) remove(ctx context.Context, table string, d document) error {
	return gone(s.call(ctx, http.MethodDelete, s.object(table, d), nil, nil))
}

type chroma struct {
	*web
	oneDatabase
	base string
	ids  map[string]string
}

func openChroma(ctx context.Context, w *web) (shelf, error) {
	w.bearer()
	if w.a.password != "" {
		w.headers["X-Chroma-Token"] = w.a.password
	}
	tenant, database, ok := strings.Cut(w.a.path, "/")
	if !ok {
		tenant, database = "default_tenant", "default_database"
	}
	s := &chroma{web: w, base: "/api/v2/tenants/" + url.PathEscape(tenant) + "/databases/" + url.PathEscape(database) + "/collections"}
	_, err := s.tables(ctx)
	return s, err
}

func (s *chroma) tables(ctx context.Context) ([]string, error) {
	var out []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	err := s.call(ctx, http.MethodGet, s.base+"?limit=1000", nil, &out)
	var names []string
	s.ids = map[string]string{}
	for _, c := range out {
		names = append(names, c.Name)
		s.ids[c.Name] = c.ID
	}
	return names, err
}

// chromaText is where a record keeps the words its vector was made from.
const chromaText = "document"

func (s *chroma) all(ctx context.Context, table string, visit func(document) error) error {
	if s.ids[table] == "" {
		return nil
	}
	for from := 0; ; from += page {
		var out struct {
			IDs       []string         `json:"ids"`
			Metadatas []map[string]any `json:"metadatas"`
			Documents []any            `json:"documents"`
		}
		if err := s.call(ctx, http.MethodPost, s.base+"/"+s.ids[table]+"/get", map[string]any{"limit": page, "offset": from,
			"include": []string{"metadatas", "documents"}}, &out); err != nil {
			return err
		}
		for i, id := range out.IDs {
			body := map[string]any{}
			if i < len(out.Metadatas) && out.Metadatas[i] != nil {
				body = out.Metadatas[i]
			}
			if i < len(out.Documents) && out.Documents[i] != nil {
				body[chromaText] = out.Documents[i]
			}
			if err := visit(document{id: id, body: body}); err != nil {
				return err
			}
		}
		if len(out.IDs) < page {
			return nil
		}
	}
}

func (s *chroma) find(ctx context.Context, table string, _ where, visit func(document) error) error {
	return s.all(ctx, table, visit)
}

func (s *chroma) save(ctx context.Context, table string, d document, changed []string) error {
	meta := map[string]any{}
	in := map[string]any{"ids": []string{d.id}}
	for _, name := range changed {
		if name != chromaText {
			meta[name] = d.body[name]
		} else if text, ok := d.body[name].(string); ok {
			in["documents"] = []string{text}
		} else {
			in["documents"] = []string{""}
		}
	}
	if len(meta) > 0 {
		in["metadatas"] = []any{meta}
	}
	return s.call(ctx, http.MethodPost, s.base+"/"+s.ids[table]+"/update", in, nil)
}

func (s *chroma) remove(ctx context.Context, table string, d document) error {
	return s.call(ctx, http.MethodPost, s.base+"/"+s.ids[table]+"/delete", map[string]any{"ids": []string{d.id}}, nil)
}

type milvus struct {
	*web
	database string
	ids      map[string]milvusKey
}

type milvusKey struct {
	name string
	text bool
}

func openMilvus(ctx context.Context, w *web) (shelf, error) {
	if w.a.user != "" {
		w.headers["Authorization"] = "Bearer " + w.a.user + ":" + w.a.password
	} else {
		w.bearer()
	}
	s := &milvus{web: w, database: w.a.path, ids: map[string]milvusKey{}}
	if s.database == "" {
		s.database = "default"
	}
	_, err := s.tables(ctx)
	return s, err
}

// do unpacks the answer, because this server reports a mistake with a status of 200.
func (s *milvus) do(ctx context.Context, path string, in map[string]any, out any) error {
	in["dbName"] = s.database
	var answer struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := s.call(ctx, http.MethodPost, "/v2/vectordb/"+path, in, &answer); err != nil {
		return err
	}
	if answer.Code != 0 && answer.Code != 200 {
		return fmt.Errorf("the server said: %s", answer.Message)
	}
	return readJSON(answer.Data, out)
}

func (s *milvus) tables(ctx context.Context) ([]string, error) {
	var names []string
	return names, s.do(ctx, "collections/list", map[string]any{}, &names)
}

func (s *milvus) databases(ctx context.Context) ([]string, error) {
	var names []string
	err := s.do(ctx, "databases/list", map[string]any{}, &names)
	return names, err
}

func (s *milvus) keys(ctx context.Context, table string) ([]string, error) {
	if s.ids[table].name == "" {
		var out struct {
			Fields []struct {
				Name string `json:"name"`
				Type string `json:"type"`
				Key  bool   `json:"primaryKey"`
			} `json:"fields"`
		}
		if err := s.do(ctx, "collections/describe", map[string]any{"collectionName": table}, &out); err != nil {
			return nil, err
		}
		for _, f := range out.Fields {
			if f.Key {
				s.ids[table] = milvusKey{f.Name, strings.EqualFold(f.Type, "VarChar")}
			}
		}
	}
	return []string{s.ids[table].name}, nil
}

func (k milvusKey) write(v any) string {
	if k.text {
		b, _ := json.Marshal(textOfValue(v))
		return string(b)
	}
	return textOfValue(v)
}

func (s *milvus) all(ctx context.Context, table string, visit func(document) error) error {
	names, err := s.tables(ctx)
	if err != nil || !slices.Contains(names, table) {
		return err
	}
	if _, err := s.keys(ctx, table); err != nil {
		return err
	}
	key := s.ids[table]
	filter := ""
	for {
		var rows []map[string]any
		in := map[string]any{"collectionName": table, "outputFields": []string{"*"}, "limit": page, "consistencyLevel": "Strong", "filter": filter}
		if filter == "" {
			in["filter"] = key.name + " >= -9223372036854775808"
			if key.text {
				in["filter"] = key.name + ` >= ""`
			}
		}
		if err := s.do(ctx, "entities/query", in, &rows); err != nil {
			return err
		}
		slices.SortFunc(rows, func(a, b map[string]any) int {
			if key.text {
				return strings.Compare(textOfValue(a[key.name]), textOfValue(b[key.name]))
			}
			x, _ := json.Number(textOfValue(a[key.name])).Int64()
			y, _ := json.Number(textOfValue(b[key.name])).Int64()
			return int(min(max(x-y, -1), 1))
		})
		for _, r := range rows {
			if err := visit(document{id: textOfValue(r[key.name]), body: r}); err != nil {
				return err
			}
		}
		if len(rows) < page {
			return nil
		}
		filter = key.name + " > " + key.write(rows[len(rows)-1][key.name])
	}
}

func (s *milvus) find(ctx context.Context, table string, _ where, visit func(document) error) error {
	return s.all(ctx, table, visit)
}

func (s *milvus) save(ctx context.Context, table string, d document, _ []string) error {
	return s.do(ctx, "entities/upsert", map[string]any{"collectionName": table, "data": []any{d.body}}, nil)
}

func (s *milvus) remove(ctx context.Context, table string, d document) error {
	key := s.ids[table]
	return s.do(ctx, "entities/delete", map[string]any{"collectionName": table, "filter": key.name + " in [" + key.write(d.id) + "]"}, nil)
}
