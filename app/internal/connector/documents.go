package connector

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
)

// document is one record of a store that keeps JSON. place is what the store needs to write it back.
type document struct {
	id    string
	body  map[string]any
	place any
}

// shelf is a store of documents. It may return more than was asked for, because Vowtro compares every value itself:
// search engines cut words up and ignore capitals.
type shelf interface {
	close()
	// tables lists the collections, indexes or labels.
	tables(ctx context.Context) ([]string, error)
	// find visits the documents in which the wanted column could hold one of the values. A store that cannot look past
	// capitals and spaces visits all of them.
	find(ctx context.Context, table string, w where, visit func(document) error) error
	// all visits every document. A visit can stop it with errEnough.
	all(ctx context.Context, table string, visit func(document) error) error
	// save writes a document back. changed names the fields at the top that differ.
	save(ctx context.Context, table string, d document, changed []string) error
	remove(ctx context.Context, table string, d document) error
	databases(ctx context.Context) ([]string, error)
}

// keyed is a shelf whose tables each have key fields of their own, which can never change.
type keyed interface {
	keys(ctx context.Context, table string) ([]string, error)
}

var errEnough = errors.New("enough")

const (
	// sampled is how many documents are read to learn the names of the fields.
	sampled = 200
	// deepest is how far fields inside fields are named.
	deepest = 3
)

// documents makes a store out of a shelf. A field inside another is written as contact.email.
type documents struct {
	shelf
	// key is the field that a document is known by, if the store has one that is not in the document itself.
	key string
	// fixed names fields that a store cannot change.
	fixed []string
}

func (s *documents) atomically(_ context.Context, steps func(store) error) error { return steps(s) }

// valuesAt returns what is at a path, going into lists on the way.
func valuesAt(v any, path []string) []any {
	if list, ok := v.([]any); ok {
		var out []any
		for _, x := range list {
			out = append(out, valuesAt(x, path)...)
		}
		return out
	}
	if len(path) == 0 {
		return []any{v}
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	// A name can itself have a dot in it.
	for i := len(path); i > 0; i-- {
		if x, ok := m[strings.Join(path[:i], ".")]; ok {
			return valuesAt(x, path[i:])
		}
	}
	return nil
}

// changeAt replaces what is at a path. Without a value, the field is taken out.
func changeAt(v any, path []string, to func(old any) (any, bool)) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			changeAt(e, path, to)
		}
	case map[string]any:
		for i := len(path); i > 0; i-- {
			name := strings.Join(path[:i], ".")
			old, ok := x[name]
			if !ok {
				continue
			}
			if i < len(path) {
				changeAt(old, path[i:], to)
				return
			}
			if next, keep := to(old); keep {
				x[name] = next
			} else {
				delete(x, name)
			}
			return
		}
	}
}

func (s *documents) at(d document, field string) []string {
	if field == s.key {
		return []string{d.id}
	}
	var out []string
	for _, v := range valuesAt(d.body, strings.Split(field, ".")) {
		if v != nil {
			out = append(out, textOfValue(v))
		}
	}
	return out
}

func (s *documents) fits(d document, w where) bool {
	hit := slices.ContainsFunc(s.at(d, w.column), func(v string) bool {
		if w.identity != "" {
			v = SubjectFrom(w.identity, v).Get(w.identity)
		}
		return v != "" && slices.Contains(w.values, v)
	})
	if hit && w.except != nil {
		return !slices.Contains(s.at(d, w.except.column.Name), w.except.value)
	}
	return hit
}

// matching finds the documents that really fit, each of them once.
func (s *documents) matching(ctx context.Context, table string, w where, limit int) ([]document, error) {
	var out []document
	seen := map[string]bool{}
	err := s.find(ctx, table, w, func(d document) error {
		if !seen[d.id] && s.fits(d, w) {
			seen[d.id] = true
			if out = append(out, d); limit > 0 && len(out) >= limit {
				return errEnough
			}
		}
		return nil
	})
	if err == errEnough {
		err = nil
	}
	return out, err
}

func (s *documents) count(ctx context.Context, table string, w where) (int, error) {
	found, err := s.matching(ctx, table, w, 0)
	return len(found), err
}

func (s *documents) distinct(ctx context.Context, table, column string, _ bool, w where, limit int) ([]string, error) {
	found, err := s.matching(ctx, table, w, 0)
	var out []string
	for _, d := range found {
		for _, v := range s.at(d, column) {
			if v != "" && !slices.Contains(out, v) && len(out) < limit {
				out = append(out, v)
			}
		}
	}
	return out, err
}

func (s *documents) rows(ctx context.Context, table string, w where, limit int) ([]json.RawMessage, error) {
	found, err := s.matching(ctx, table, w, limit)
	if err != nil {
		return nil, err
	}
	var out []json.RawMessage
	for _, d := range found {
		body := maps.Clone(d.body)
		if s.key != "" && body[s.key] == nil {
			body[s.key] = d.id
		}
		row, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

// anew is random text, so it says nothing about the person.
func anew() string {
	b := make([]byte, 16)
	rand.Read(b)
	return "masked-" + hex.EncodeToString(b)
}

// like gives a new value the type that the field already has.
func like(old any, value string) any {
	switch old.(type) {
	case bool:
		if strings.EqualFold(value, "true") || strings.EqualFold(value, "false") {
			return strings.EqualFold(value, "true")
		}
	case json.Number, float64, int64, int:
		if n := json.Number(value); json.Valid([]byte(n)) {
			return n
		}
	case nil:
		var v any
		if json.Unmarshal([]byte(value), &v) == nil {
			if _, yes := v.(bool); yes {
				return v
			}
		}
	}
	return value
}

func (s *documents) change(ctx context.Context, table string, set []setting, w where) (int, error) {
	found, err := s.matching(ctx, table, w, 0)
	if err != nil {
		return 0, err
	}
	for i, d := range found {
		var changed []string
		for _, x := range set {
			path := strings.Split(x.column.Name, ".")
			changeAt(d.body, path, func(old any) (any, bool) {
				switch x.handling {
				case HandleEmpty:
					return nil, false
				case HandleMask:
					// Something that is not text could still name the person, so it goes.
					_, text := old.(string)
					return anew(), text
				}
				return like(old, x.value), true
			})
			if x.handling == "" && len(valuesAt(d.body, path)) == 0 && len(path) == 1 {
				d.body[path[0]] = like(nil, x.value)
			}
			if !slices.Contains(changed, path[0]) {
				changed = append(changed, path[0])
			}
		}
		if err := s.save(ctx, table, d, changed); err != nil {
			return i, err
		}
	}
	return len(found), nil
}

func (s *documents) remove(ctx context.Context, table string, w where) (int, error) {
	found, err := s.matching(ctx, table, w, 0)
	if err != nil {
		return 0, err
	}
	for i, d := range found {
		if err := s.shelf.remove(ctx, table, d); err != nil {
			return i, err
		}
	}
	return len(found), nil
}

func (s *documents) each(ctx context.Context, table, column string, visit func(string)) error {
	return s.all(ctx, table, func(d document) error {
		for _, v := range s.at(d, column) {
			visit(v)
		}
		return nil
	})
}

func (s *documents) probe(context.Context, rule) error { return nil }

// describe learns the fields from some of the documents. Only names and types are kept.
func (s *documents) describe(ctx context.Context, table string) ([]Column, error) {
	names := []string{table}
	if table == "" {
		var err error
		if names, err = s.tables(ctx); err != nil {
			return nil, err
		}
		slices.Sort(names)
		names = names[:min(len(names), maxCollections)]
	}
	var out []Column
	for _, name := range names {
		key, fixed := s.key, s.fixed
		if k, ok := s.shelf.(keyed); ok {
			own, err := k.keys(ctx, name)
			if err != nil {
				return nil, err
			}
			if fixed = own; len(own) == 1 {
				key = own[0]
			}
		}
		found := map[string]*Column{}
		var order []string
		n := 0
		err := s.all(ctx, name, func(d document) error {
			namesOf(d.body, "", 1, func(field string, v any) {
				c := found[field]
				if c == nil {
					c = &Column{Table: name, Name: field, fixed: slices.Contains(fixed, field)}
					found[field], order = c, append(order, field)
				}
				switch v.(type) {
				case string:
					c.Text, c.Type = true, "text"
				case bool:
					c.Bool, c.Type = true, "bool"
				}
			})
			if n++; n >= sampled {
				return errEnough
			}
			return nil
		})
		if err != nil && err != errEnough {
			return nil, err
		}
		if key != "" && found[key] == nil && n > 0 {
			out = append(out, Column{Table: name, Name: key, Key: true, Required: true, fixed: true})
		}
		slices.Sort(order)
		for _, field := range order {
			c := *found[field]
			if c.Name == key {
				c.Key, c.Required = true, true
			}
			out = append(out, c)
		}
	}
	return out, nil
}

func namesOf(v any, before string, depth int, visit func(field string, v any)) {
	switch x := v.(type) {
	case []any:
		for _, e := range x[:min(len(x), 3)] {
			namesOf(e, before, depth, visit)
		}
		if len(x) == 0 && before != "" {
			visit(strings.TrimSuffix(before, "."), nil)
		}
	case map[string]any:
		// An object with more names than this is a list in disguise, such as prices by product.
		if before != "" && (depth > deepest || len(x) > maxNames || len(x) == 0) {
			visit(strings.TrimSuffix(before, "."), nil)
			return
		}
		for name, e := range x {
			namesOf(e, before+name+".", depth+1, visit)
		}
	default:
		if before != "" {
			visit(strings.TrimSuffix(before, "."), v)
		}
	}
}

// onShelf opens a store of documents that speaks HTTP.
func onShelf(key string, fixed []string, make func(ctx context.Context, w *web) (shelf, error), allowed ...string) func(network, Kind, string) (opener, address, error) {
	return func(n network, k Kind, dsn string) (opener, address, error) {
		a, err := n.readAddress(dsn, k, allowed...)
		if err != nil {
			return nil, a, err
		}
		return func(ctx context.Context) (store, error) {
			w := n.web(a)
			s, err := make(ctx, w)
			if err != nil {
				w.close()
				return nil, err
			}
			return &documents{shelf: s, key: key, fixed: fixed}, nil
		}, a, nil
	}
}

// loosely is a pattern for a value however it was typed, for stores that can search by one. It ignores capitals in an
// email address and everything between the digits of a phone number.
func loosely(w where) string {
	parts := make([]string, len(w.values))
	for i, v := range w.values {
		var b strings.Builder
		for _, r := range v {
			lower, upper := strings.ToLower(string(r)), strings.ToUpper(string(r))
			switch {
			case w.identity == "email" && lower != upper:
				// Not a class of characters, because some stores compare byte by byte and é is two of them.
				b.WriteString("(" + lower + "|" + upper + ")")
			case strings.ContainsRune(`.+*?()|[]{}^$\/"#@&<>~-`, r):
				b.WriteString(`\` + string(r))
			default:
				b.WriteRune(r)
			}
			if w.identity == "phone" {
				b.WriteString("[^0-9+]*")
			}
		}
		parts[i] = b.String()
	}
	pattern := "(" + strings.Join(parts, "|") + ")"
	if w.identity != "" {
		return "[^0-9a-zA-Z+]*" + pattern + "[^0-9a-zA-Z]*"
	}
	return pattern
}

// oneDatabase is for stores without more than one database on a server.
type oneDatabase struct{}

func (oneDatabase) databases(context.Context) ([]string, error) { return nil, errOneDatabase }
