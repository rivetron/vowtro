package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const page = 500

// elastic works with Elasticsearch, OpenSearch and Easysearch.
type elastic struct {
	*web
	oneDatabase
}

type elasticHit struct {
	Index   string         `json:"_index"`
	ID      string         `json:"_id"`
	Routing string         `json:"_routing"`
	Seq     json.Number    `json:"_seq_no"`
	Term    json.Number    `json:"_primary_term"`
	Source  map[string]any `json:"_source"`
}

func openElastic(ctx context.Context, w *web) (shelf, error) {
	w.basic()
	if w.a.user == "apikey" {
		w.headers["Authorization"] = "ApiKey " + w.a.password
	}
	return &elastic{web: w}, w.call(ctx, http.MethodGet, "/", nil, nil)
}

func (s *elastic) tables(ctx context.Context) ([]string, error) {
	var rows []struct {
		Index string `json:"index"`
	}
	err := s.call(ctx, http.MethodGet, "/_cat/indices?format=json&h=index", nil, &rows)
	var out []string
	for _, r := range rows {
		if !strings.HasPrefix(r.Index, ".") {
			out = append(out, r.Index)
		}
	}
	return out, err
}

func (s *elastic) search(ctx context.Context, table string, query any, visit func(document) error) error {
	type answer struct {
		Scroll string `json:"_scroll_id"`
		Hits   struct {
			Hits []elasticHit `json:"hits"`
		} `json:"hits"`
	}
	var out answer
	err := s.call(ctx, http.MethodPost, "/"+url.PathEscape(table)+"/_search?scroll=1m",
		map[string]any{"size": page, "query": query, "seq_no_primary_term": true, "sort": []string{"_doc"}}, &out)
	if statusOf(err) == http.StatusNotFound {
		return nil // no such index
	}
	if err != nil {
		return err
	}
	defer func() {
		if out.Scroll != "" {
			_ = s.call(context.WithoutCancel(ctx), http.MethodDelete, "/_search/scroll", map[string]any{"scroll_id": []string{out.Scroll}}, nil)
		}
	}()
	for len(out.Hits.Hits) > 0 {
		for _, h := range out.Hits.Hits {
			if h.Source == nil {
				return fmt.Errorf("%s does not keep its documents, so Vowtro cannot read or change them", table)
			}
			if err := visit(document{id: h.ID, body: h.Source, place: h}); err != nil {
				return err
			}
		}
		scroll := out.Scroll
		out.Hits.Hits = nil
		if err := s.call(ctx, http.MethodPost, "/_search/scroll", map[string]any{"scroll": "1m", "scroll_id": scroll}, &out); err != nil {
			return err
		}
	}
	return nil
}

func (s *elastic) all(ctx context.Context, table string, visit func(document) error) error {
	return s.search(ctx, table, map[string]any{"match_all": map[string]any{}}, visit)
}

func (s *elastic) find(ctx context.Context, table string, w where, visit func(document) error) error {
	if w.column == "_id" {
		return s.search(ctx, table, map[string]any{"ids": map[string]any{"values": w.values}}, visit)
	}
	var any_ []any
	// Texts are kept in words, and often once more in one piece under .keyword.
	for _, f := range []string{w.column, w.column + ".keyword"} {
		any_ = append(any_, map[string]any{"regexp": map[string]any{f: map[string]any{"value": loosely(w)}}})
	}
	for _, v := range w.values {
		any_ = append(any_, map[string]any{"match": map[string]any{w.column: map[string]any{"query": v, "operator": "and", "lenient": true}}})
	}
	err := s.search(ctx, table, map[string]any{"bool": map[string]any{"should": any_}}, visit)
	if statusOf(err) == http.StatusBadRequest {
		// A field of numbers cannot be searched by a pattern.
		err = s.search(ctx, table, map[string]any{"terms": map[string]any{w.column: w.values}}, visit)
	}
	return err
}

// place names one document, and only as Vowtro has read it.
func (h elasticHit) place() string {
	q := url.Values{"refresh": {"true"}, "if_seq_no": {h.Seq.String()}, "if_primary_term": {h.Term.String()}}
	if h.Routing != "" {
		q.Set("routing", h.Routing)
	}
	return "/" + url.PathEscape(h.Index) + "/_doc/" + url.PathEscape(h.ID) + "?" + q.Encode()
}

func (s *elastic) save(ctx context.Context, _ string, d document, _ []string) error {
	return s.call(ctx, http.MethodPut, d.place.(elasticHit).place(), d.body, nil)
}

func (s *elastic) remove(ctx context.Context, _ string, d document) error {
	return gone(s.call(ctx, http.MethodDelete, d.place.(elasticHit).place(), nil, nil))
}

// gone is fine with something that somebody else has deleted already.
func gone(err error) error {
	if statusOf(err) == http.StatusNotFound {
		return nil
	}
	return err
}

type couch struct {
	*web
	oneDatabase
}

func openCouch(ctx context.Context, w *web) (shelf, error) {
	w.basic()
	return &couch{web: w}, w.call(ctx, http.MethodGet, "/_all_dbs?limit=1", nil, nil)
}

func (s *couch) tables(ctx context.Context) ([]string, error) {
	var names []string
	err := s.call(ctx, http.MethodGet, "/_all_dbs", nil, &names)
	return slices.DeleteFunc(names, func(n string) bool { return strings.HasPrefix(n, "_") }), err
}

func couchDocument(body map[string]any) document {
	return document{id: textOfValue(body["_id"]), body: body}
}

func (s *couch) all(ctx context.Context, table string, visit func(document) error) error {
	from := ""
	for {
		q := url.Values{"include_docs": {"true"}, "limit": {strconv.Itoa(page)}}
		if from != "" {
			start, err := json.Marshal(from + "\x00")
			if err != nil {
				return err
			}
			q.Set("startkey", string(start))
		}
		var out struct {
			Rows []struct {
				ID  string         `json:"id"`
				Doc map[string]any `json:"doc"`
			} `json:"rows"`
		}
		err := s.call(ctx, http.MethodGet, "/"+url.PathEscape(table)+"/_all_docs?"+q.Encode(), nil, &out)
		if err != nil {
			return gone(err)
		}
		for _, r := range out.Rows {
			if !strings.HasPrefix(r.ID, "_design/") {
				if err := visit(couchDocument(r.Doc)); err != nil {
					return err
				}
			}
			from = r.ID
		}
		if len(out.Rows) < page {
			return nil
		}
	}
}

func (s *couch) find(ctx context.Context, table string, w where, visit func(document) error) error {
	// A value in a list or a number would be missed by a pattern, so those stores are read as a whole.
	if w.identity == "" {
		return s.all(ctx, table, visit)
	}
	mark := ""
	for {
		in := map[string]any{"limit": page, "selector": map[string]any{w.column: map[string]any{"$regex": loosely(w)}}}
		if mark != "" {
			in["bookmark"] = mark
		}
		var out struct {
			Docs []map[string]any `json:"docs"`
			Mark string           `json:"bookmark"`
		}
		if err := s.call(ctx, http.MethodPost, "/"+url.PathEscape(table)+"/_find", in, &out); err != nil {
			return gone(err)
		}
		for _, d := range out.Docs {
			if err := visit(couchDocument(d)); err != nil {
				return err
			}
		}
		if mark = out.Mark; len(out.Docs) < page {
			return nil
		}
	}
}

func (s *couch) save(ctx context.Context, table string, d document, _ []string) error {
	return s.call(ctx, http.MethodPut, "/"+url.PathEscape(table)+"/"+url.PathEscape(d.id), d.body, nil)
}

func (s *couch) remove(ctx context.Context, table string, d document) error {
	return gone(s.call(ctx, http.MethodDelete, "/"+url.PathEscape(table)+"/"+url.PathEscape(d.id)+"?rev="+url.QueryEscape(textOfValue(d.body["_rev"])), nil, nil))
}

type solr struct {
	*web
	oneDatabase
	ids map[string]string
}

func openSolr(ctx context.Context, w *web) (shelf, error) {
	w.basic()
	s := &solr{web: w, ids: map[string]string{}}
	_, err := s.tables(ctx)
	return s, err
}

func (s *solr) tables(ctx context.Context) ([]string, error) {
	var many struct {
		Collections []string `json:"collections"`
	}
	if s.call(ctx, http.MethodGet, "/solr/admin/collections?action=LIST&wt=json", nil, &many) == nil && many.Collections != nil {
		return many.Collections, nil
	}
	var one struct {
		Status map[string]any `json:"status"`
	}
	err := s.call(ctx, http.MethodGet, "/solr/admin/cores?action=STATUS&indexInfo=false&wt=json", nil, &one)
	var out []string
	for name := range one.Status {
		out = append(out, name)
	}
	return out, err
}

func (s *solr) keys(ctx context.Context, table string) ([]string, error) {
	if s.ids[table] == "" {
		var out struct {
			Key string `json:"uniqueKey"`
		}
		if err := s.call(ctx, http.MethodGet, "/solr/"+url.PathEscape(table)+"/schema/uniquekey?wt=json", nil, &out); err != nil {
			return nil, gone(err)
		}
		s.ids[table] = out.Key
	}
	return []string{s.ids[table]}, nil
}

func (s *solr) search(ctx context.Context, table, query string, visit func(document) error) error {
	keys, err := s.keys(ctx, table)
	if err != nil || len(keys) == 0 {
		return err
	}
	for mark := "*"; ; {
		q := url.Values{"q": {query}, "rows": {strconv.Itoa(page)}, "sort": {keys[0] + " asc"}, "cursorMark": {mark}, "wt": {"json"}, "fl": {"*"}}
		b, _, err := s.raw(ctx, http.MethodPost, "/solr/"+url.PathEscape(table)+"/select", "application/x-www-form-urlencoded", []byte(q.Encode()))
		if err != nil {
			return err
		}
		var out struct {
			Next     string `json:"nextCursorMark"`
			Response struct {
				Docs []map[string]any `json:"docs"`
			} `json:"response"`
		}
		if err := readJSON(b, &out); err != nil {
			return err
		}
		for _, d := range out.Response.Docs {
			if err := visit(document{id: textOfValue(d[keys[0]]), body: d}); err != nil {
				return err
			}
		}
		if out.Next == mark || out.Next == "" {
			return nil
		}
		mark = out.Next
	}
}

func (s *solr) all(ctx context.Context, table string, visit func(document) error) error {
	return s.search(ctx, table, "*:*", visit)
}

var plainName = func(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return r != '_' && r != '-' && r != '.' && (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z')
	})
}

func (s *solr) find(ctx context.Context, table string, w where, visit func(document) error) error {
	if !plainName(w.column) {
		return s.all(ctx, table, visit)
	}
	var any_ []string
	for _, v := range w.values {
		any_ = append(any_, w.column+`:"`+strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v)+`"`)
	}
	pattern := w.column + ":/" + loosely(w) + "/"
	err := s.search(ctx, table, strings.Join(append(any_, pattern), " OR "), visit)
	if statusOf(err) == http.StatusBadRequest {
		return s.all(ctx, table, visit)
	}
	return err
}

func (s *solr) update(ctx context.Context, table string, in any) error {
	return s.call(ctx, http.MethodPost, "/solr/"+url.PathEscape(table)+"/update?commit=true&wt=json", in, nil)
}

func (s *solr) save(ctx context.Context, table string, d document, _ []string) error {
	return s.update(ctx, table, []any{d.body})
}

func (s *solr) remove(ctx context.Context, table string, d document) error {
	return s.update(ctx, table, map[string]any{"delete": map[string]any{"id": d.id}})
}

type meili struct {
	*web
	oneDatabase
	ids map[string]string
}

func openMeili(ctx context.Context, w *web) (shelf, error) {
	w.bearer()
	s := &meili{web: w, ids: map[string]string{}}
	_, err := s.tables(ctx)
	return s, err
}

func (s *meili) tables(ctx context.Context) ([]string, error) {
	var out struct {
		Results []struct {
			ID  string `json:"uid"`
			Key string `json:"primaryKey"`
		} `json:"results"`
	}
	err := s.call(ctx, http.MethodGet, "/indexes?limit=1000", nil, &out)
	var names []string
	for _, r := range out.Results {
		names = append(names, r.ID)
		s.ids[r.ID] = r.Key
	}
	return names, err
}

func (s *meili) keys(_ context.Context, table string) ([]string, error) {
	return []string{s.ids[table]}, nil
}

func (s *meili) all(ctx context.Context, table string, visit func(document) error) error {
	for from := 0; ; from += page {
		var out struct {
			Results []map[string]any `json:"results"`
		}
		if err := s.call(ctx, http.MethodGet, fmt.Sprintf("/indexes/%s/documents?limit=%d&offset=%d", url.PathEscape(table), page, from), nil, &out); err != nil {
			return gone(err)
		}
		for _, d := range out.Results {
			if err := visit(document{id: textOfValue(d[s.ids[table]]), body: d}); err != nil {
				return err
			}
		}
		if len(out.Results) < page {
			return nil
		}
	}
}

func (s *meili) find(ctx context.Context, table string, _ where, visit func(document) error) error {
	return s.all(ctx, table, visit)
}

// wait follows a change, because this store only queues it.
func (s *meili) wait(ctx context.Context, method, path string, in any) error {
	var task struct {
		ID json.Number `json:"taskUid"`
	}
	if err := s.call(ctx, method, path, in, &task); err != nil {
		return err
	}
	for {
		var now struct {
			Status string `json:"status"`
			Error  struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := s.call(ctx, http.MethodGet, "/tasks/"+task.ID.String(), nil, &now); err != nil {
			return err
		}
		switch now.Status {
		case "succeeded":
			return nil
		case "failed", "canceled":
			return errors.New("the server said: " + now.Error.Message)
		}
		if err := pause(ctx, 50*time.Millisecond); err != nil {
			return err
		}
	}
}

func (s *meili) save(ctx context.Context, table string, d document, _ []string) error {
	return s.wait(ctx, http.MethodPost, "/indexes/"+url.PathEscape(table)+"/documents", []any{d.body})
}

func (s *meili) remove(ctx context.Context, table string, d document) error {
	return s.wait(ctx, http.MethodDelete, "/indexes/"+url.PathEscape(table)+"/documents/"+url.PathEscape(d.id), nil)
}
