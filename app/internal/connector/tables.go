package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// store is one open database. It only knows how to find and change rows; tables decides which ones.
type store interface {
	close()
	// describe lists the columns of one table, or of every table when the name is empty.
	describe(ctx context.Context, table string) ([]Column, error)
	databases(ctx context.Context) ([]string, error)
	// probe proves that this user may do what a rule needs. It changes nothing.
	probe(ctx context.Context, r rule) error
	count(ctx context.Context, table string, w where) (int, error)
	// distinct returns the different values of a column as text, without empty ones.
	distinct(ctx context.Context, table, column string, exact bool, w where, limit int) ([]string, error)
	rows(ctx context.Context, table string, w where, limit int) ([]json.RawMessage, error)
	change(ctx context.Context, table string, set []setting, w where) (int, error)
	remove(ctx context.Context, table string, w where) (int, error)
	// each reads one column of a whole table as text.
	each(ctx context.Context, table, column string, visit func(string)) error
	// atomically runs the steps as one where the database can. Where it cannot, a retry finishes the work.
	atomically(ctx context.Context, steps func(store) error) error
}

// where chooses rows. With an identity, the column is tidied the way identifiers are. Without one, it must be one of
// the exact values that distinct returned.
type where struct {
	column, identity string
	values           []string
	// except leaves out rows that already hold a value.
	except *setting
	// kind is the type of the column, when that helps the database to use an index.
	kind string
}

// setting is a new value for a column. Without a handling, it is the value given.
type setting struct {
	column   Column
	handling string
	value    string
}

// tables is the Connector for every store.
type tables struct {
	cfg      databaseConfig
	identity string
	open     func(ctx context.Context) (store, error)
	lookOnly bool
}

func newTables(raw json.RawMessage, opts Options, k Kind) (*tables, error) {
	cfg, err := readDatabaseConfig(raw)
	if err != nil {
		return nil, err
	}
	n := network{allowPrivate: opts.AllowPrivateNetworks, bridge: opts.Bridge}
	open, _, err := k.open(n, k, cfg.DSN)
	if err != nil {
		return nil, err
	}
	return &tables{cfg: cfg, identity: opts.Identity, open: open, lookOnly: opts.LookOnly}, nil
}

func (t *tables) with(ctx context.Context, do func(store) error) error {
	s, err := t.open(ctx)
	if err != nil {
		return err
	}
	defer s.close()
	return do(s)
}

func (t *tables) who(c Call) where {
	return where{column: t.cfg.MatchColumn, identity: t.identity, values: []string{c.Subject.Get(t.identity)}}
}

var numberKind = regexp.MustCompile(`^(nullable\()?(tiny|small|medium|big|u)?(int|integer|serial|number|numeric|decimal|float|double|real|bit)`)

func numberType(kind string) bool { return numberKind.MatchString(kind) }

func pick(columns []Column, table, name string) (Column, error) {
	i := slices.IndexFunc(columns, func(c Column) bool { return c.Name == name })
	if i < 0 {
		if i = slices.IndexFunc(columns, func(c Column) bool { return strings.EqualFold(c.Name, name) }); i >= 0 {
			return Column{}, fmt.Errorf("%s has no column %s; did you mean %s?", table, name, columns[i].Name)
		}
		return Column{}, fmt.Errorf("%s has no column %s", table, name)
	}
	return columns[i], nil
}

// settings turns a rule into changes, and refuses what the columns do not allow.
func settings(columns []Column, r rule) ([]setting, error) {
	var out []setting
	for _, name := range slices.Concat(r.ClearColumns, r.MaskColumns) {
		c, err := pick(columns, r.Table, name)
		if err != nil {
			return nil, err
		}
		switch h := r.handles(name); {
		case h == HandleMask && !c.Text:
			return nil, fmt.Errorf("%s.%s is not text, so it cannot be masked; empty it instead", r.Table, name)
		case h == HandleEmpty && c.Required:
			return nil, fmt.Errorf("%s.%s must always have a value, so it cannot be emptied; mask it instead", r.Table, name)
		default:
			if c.fixed {
				return nil, fmt.Errorf("%s.%s is part of how the table is sorted or stored, so it cannot change; delete the row instead", r.Table, name)
			}
			out = append(out, setting{column: c, handling: h})
		}
	}
	return out, nil
}

func missingTable(ctx context.Context, s store, name string) error {
	columns, err := s.describe(ctx, "")
	if err != nil {
		return err
	}
	for _, c := range columns {
		if strings.EqualFold(c.Table, name) {
			return fmt.Errorf("there is no table %s; did you mean %s?", name, c.Table)
		}
	}
	return fmt.Errorf("there is no table %s, it is empty, or this user may not see it", name)
}

func (t *tables) Test(ctx context.Context) error {
	return t.with(ctx, func(s store) error {
		via := map[string][]string{}
		for _, r := range t.cfg.Related {
			if r.Via != "" {
				via[r.Via] = append(via[r.Via], r.Key)
			}
		}
		for i, r := range append(slices.Clone(t.cfg.Related), related{rule: t.cfg.rule, Column: t.cfg.KeyColumn}) {
			columns, err := s.describe(ctx, r.Table)
			if err != nil {
				return err
			}
			if len(columns) == 0 {
				return missingTable(ctx, s, r.Table)
			}
			names := append([]string{r.Column}, via[r.Table]...)
			if i == len(t.cfg.Related) {
				names = append(names, t.cfg.MatchColumn, t.cfg.StopColumn, t.cfg.IDColumn)
			}
			for _, name := range names {
				if name == "" {
					continue
				}
				if _, err := pick(columns, r.Table, name); err != nil {
					return err
				}
			}
			if t.lookOnly || r.Action == actionKeep {
				continue
			}
			if _, err := settings(columns, r.rule); err != nil {
				return err
			}
			if err := s.probe(ctx, r.rule); err != nil {
				return err
			}
		}
		return nil
	})
}

func (t *tables) Find(ctx context.Context, c Call) (n int, err error) {
	err = t.with(ctx, func(s store) error {
		n, err = s.count(ctx, t.cfg.Table, t.who(c))
		return err
	})
	return n, err
}

func (t *tables) Stop(ctx context.Context, c Call) error {
	if t.cfg.StopColumn == "" {
		return ErrUnsupported
	}
	_, err := t.setUse(ctx, c, t.cfg.StopValue)
	return err
}

func (t *tables) Start(ctx context.Context, c Call) error {
	if t.cfg.StopColumn == "" || t.cfg.StartValue == "" {
		return ErrUnsupported
	}
	n, err := t.setUse(ctx, c, t.cfg.StartValue)
	if err == nil && n == 0 {
		return ErrUnknown
	}
	return err
}

func (t *tables) use(ctx context.Context, s store, value string) (setting, error) {
	columns, err := s.describe(ctx, t.cfg.Table)
	if err != nil {
		return setting{}, err
	}
	c, err := pick(columns, t.cfg.Table, t.cfg.StopColumn)
	if err != nil {
		return setting{}, err
	}
	if _, bad := strconv.ParseFloat(value, 64); bad != nil && numberType(c.Type) && !strings.EqualFold(value, "true") && !strings.EqualFold(value, "false") {
		return setting{}, fmt.Errorf("%s.%s holds numbers, so %q cannot go into it", t.cfg.Table, c.Name, value)
	}
	return setting{column: c, value: value}, nil
}

func (t *tables) setUse(ctx context.Context, c Call, value string) (n int, err error) {
	err = t.with(ctx, func(s store) error {
		to, err := t.use(ctx, s, value)
		if err != nil {
			return err
		}
		n, err = s.change(ctx, t.cfg.Table, []setting{to}, t.who(c))
		return err
	})
	return n, err
}

func (t *tables) InUse(ctx context.Context, c Call) (n int, err error) {
	if t.cfg.StopColumn == "" {
		return 0, ErrUnsupported
	}
	err = t.with(ctx, func(s store) error {
		stopped, err := t.use(ctx, s, t.cfg.StopValue)
		if err != nil {
			return err
		}
		w := t.who(c)
		w.except = &stopped
		n, err = s.count(ctx, t.cfg.Table, w)
		return err
	})
	return n, err
}

// keys returns the key of each person who matches.
func (t *tables) keys(ctx context.Context, s store, c Call, done string) ([]string, error) {
	keys, err := s.distinct(ctx, t.cfg.Table, t.cfg.KeyColumn, true, t.who(c), maxPeople+1)
	if err == nil && len(keys) > maxPeople {
		return nil, tooMany(len(keys), done)
	}
	return keys, err
}

// theirs chooses the rows that a step leads to, in portions that every database takes.
func (t *tables) theirs(ctx context.Context, s store, r step) ([]where, error) {
	kind := ""
	if _, ok := s.(*sqlStore); ok {
		columns, err := s.describe(ctx, r.Table)
		if err != nil {
			return nil, err
		}
		c, err := pick(columns, r.Table, r.Column)
		if err != nil {
			return nil, err
		}
		kind = c.Type
	}
	var out []where
	for keys := range slices.Chunk(r.keys, batch) {
		out = append(out, where{column: r.Column, values: keys, kind: kind})
	}
	return out, nil
}

func (t *tables) steps(ctx context.Context, s store, person []string) ([]step, error) {
	return t.cfg.steps(person, func(from step, column string) ([]string, error) {
		theirs, err := t.theirs(ctx, s, from)
		var out []string
		for _, w := range theirs {
			found, err := s.distinct(ctx, from.Table, column, true, w, maxRecords+1)
			if err != nil {
				return nil, err
			}
			out = append(out, found...)
		}
		return out, err
	})
}

func (t *tables) counter(ctx context.Context, s store) func(step) (int, error) {
	return func(r step) (total int, err error) {
		theirs, err := t.theirs(ctx, s, r)
		for _, w := range theirs {
			n, err := s.count(ctx, r.Table, w)
			if err != nil {
				return 0, err
			}
			total += n
		}
		return total, err
	}
}

func (t *tables) Plan(ctx context.Context, c Call) (out []Part, err error) {
	err = t.with(ctx, func(s store) error {
		keys, err := t.keys(ctx, s, c, "deleted")
		if err != nil {
			return err
		}
		steps, err := t.steps(ctx, s, keys)
		if err == nil {
			out, err = t.cfg.parts(steps, t.counter(ctx, s))
		}
		return err
	})
	return out, err
}

func (t *tables) Delete(ctx context.Context, c Call) (total int, err error) {
	err = t.with(ctx, func(s store) error {
		return s.atomically(ctx, func(s store) error {
			total = 0
			keys, err := t.keys(ctx, s, c, "deleted")
			if err != nil || len(keys) == 0 {
				return err
			}
			steps, err := t.steps(ctx, s, keys)
			if err != nil {
				return err
			}
			if err := t.cfg.guard(c, steps, t.counter(ctx, s)); err != nil {
				return err
			}
			for _, r := range steps {
				if r.Action == actionKeep {
					continue
				}
				theirs, err := t.theirs(ctx, s, r)
				if err != nil {
					return err
				}
				var set []setting
				if r.Action != "delete" {
					columns, err := s.describe(ctx, r.Table)
					if err != nil {
						return err
					}
					if set, err = settings(columns, r.rule); err != nil {
						return err
					}
				}
				for _, w := range theirs {
					var n int
					if r.Action == "delete" {
						n, err = s.remove(ctx, r.Table, w)
					} else {
						n, err = s.change(ctx, r.Table, set, w)
					}
					if err != nil {
						return err
					}
					total += n
				}
			}
			return nil
		})
	})
	return total, err
}

func (t *tables) Match(ctx context.Context, key []byte, hashes [][]byte) (found []Subject, err error) {
	err = t.with(ctx, func(s store) error {
		return s.each(ctx, t.cfg.Table, t.cfg.MatchColumn, func(v string) {
			if v != "" && contains(hashes, MatchHash(key, t.identity, v)) {
				found = append(found, SubjectFrom(t.identity, v))
			}
		})
	})
	return found, err
}

func (t *tables) OwnIDs(ctx context.Context, c Call) (ids []string, err error) {
	if t.cfg.IDColumn == "" || c.Subject.Get(t.identity) == "" {
		return nil, ErrUnsupported
	}
	err = t.with(ctx, func(s store) error {
		ids, err = s.distinct(ctx, t.cfg.Table, t.cfg.IDColumn, false, t.who(c), maxPeople)
		return err
	})
	return ids, err
}

func (t *tables) Fields(ctx context.Context) (out []Field, err error) {
	err = t.with(ctx, func(s store) error {
		columns, err := s.describe(ctx, "")
		out = fieldsOf(columns, t.cfg)
		return err
	})
	return out, err
}

// fieldsOf names every column and, for each table, the column that leads to the person: straight, or through a table
// that does.
func fieldsOf(columns []Column, cfg databaseConfig) []Field {
	type way struct{ link, to string }
	ways, reached := map[string]way{}, []string{}
	reach := func(table string, w way) {
		if _, ok := ways[table]; !ok && !strings.EqualFold(table, cfg.Table) {
			ways[table] = w
			reached = append(reached, table)
		}
	}
	for _, c := range columns {
		if strings.EqualFold(c.To, cfg.Table+"."+cfg.KeyColumn) {
			reach(c.Table, way{link: c.Name})
		}
	}
	for _, r := range cfg.Related {
		w := way{link: r.Column}
		if r.Via != "" {
			w.to = r.Via + "." + r.Key
		}
		reach(r.Table, w)
	}
	// This grows while it goes, until every table that leads here has its way.
	reached = append([]string{cfg.Table}, reached...)
	for i := 0; i < len(reached); i++ {
		for _, c := range columns {
			if len(c.To) > len(reached[i]) && strings.EqualFold(c.To[:len(reached[i])+1], reached[i]+".") {
				reach(c.Table, way{c.Name, c.To})
			}
		}
	}
	out := make([]Field, len(columns))
	for i, c := range columns {
		w := ways[c.Table]
		out[i] = Field{Name: c.Table + "." + c.Name, Link: w.link, To: w.to}
	}
	return out
}

func (t *tables) Read(ctx context.Context, c Call) (out []Records, err error) {
	err = t.with(ctx, func(s store) error {
		// The same moment for every table, where the database can do that.
		return s.atomically(ctx, func(s store) error {
			keys, err := t.keys(ctx, s, c, "copied")
			if err != nil || len(keys) == 0 {
				return err
			}
			steps, err := t.steps(ctx, s, keys)
			if err != nil {
				return err
			}
			var all copied
			for _, r := range slices.Backward(steps) {
				theirs, err := t.theirs(ctx, s, r)
				if err != nil {
					return err
				}
				var rows []json.RawMessage
				for _, w := range theirs {
					more, err := s.rows(ctx, r.Table, w, maxRecords+1)
					if err != nil {
						return err
					}
					rows = append(rows, more...)
				}
				if err := all.add(r.Table, rows); err != nil {
					return err
				}
			}
			out = all
			return nil
		})
	})
	return out, err
}

var errNoDelete = errors.New("this database cannot delete rows; keep them, and empty or mask the columns")
