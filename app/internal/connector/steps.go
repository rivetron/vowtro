package connector

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Part is how many of a person's rows one table holds, and what a deletion does with them.
type Part struct {
	Table  string `json:"table"`
	Action string `json:"action"`
	Rows   int    `json:"rows"`
	// People means that each row is somebody of their own, so one more row is one more person.
	People bool `json:"people,omitempty"`
}

// Planner says what a deletion would do in each table, without doing it.
type Planner interface {
	Plan(ctx context.Context, c Call) ([]Part, error)
}

// MoreError means that there is more to delete than was approved. Nothing was changed.
type MoreError struct{ Parts []Part }

func (e *MoreError) Error() string {
	return "there is more to delete than was approved, so nothing was changed"
}

// Beyond says whether now is noticeably more than what was approved. People go on using a product until they are gone,
// so ten rows or a tenth more is normal. Another person is not, and neither is a table nobody saw.
func Beyond(approved, now []Part) bool {
	for _, n := range merged(now) {
		if n.Action == actionKeep || n.Rows == 0 {
			continue
		}
		seen := merged(approved)
		i := slices.IndexFunc(seen, func(a Part) bool { return a.Table == n.Table && a.Action == n.Action })
		if i < 0 {
			return true
		}
		room := max(10, seen[i].Rows/10)
		if n.People {
			room = 0
		}
		if n.Rows > seen[i].Rows+room {
			return true
		}
	}
	return false
}

// merged adds up tables that are reached in more than one way.
func merged(parts []Part) []Part {
	var out []Part
	for _, p := range parts {
		i := slices.IndexFunc(out, func(o Part) bool { return o.Table == p.Table && o.Action == p.Action })
		if i < 0 {
			out = append(out, p)
			continue
		}
		out[i].Rows += p.Rows
		out[i].People = out[i].People && p.People
	}
	return out
}

// step is one table and the keys that lead to a person's rows in it.
type step struct {
	related
	keys []string
}

// maxSteps is how far a table may be from the person.
const maxSteps = 10

// depth counts the tables between a person and this one. It fails when the way there is missing or goes in a circle.
func (c databaseConfig) depth(r related) (int, error) {
	n := 1
	for r.Via != "" && r.Via != c.Table {
		i := slices.IndexFunc(c.Related, func(x related) bool { return x.Table == r.Via })
		if i < 0 {
			return 0, fmt.Errorf("%s is reached through %s, which is not in the list; add %s too", r.Table, r.Via, r.Via)
		}
		if n++; n > maxSteps {
			return 0, fmt.Errorf("the way to %s goes in a circle or through more than %d tables", r.Table, maxSteps)
		}
		r = c.Related[i]
	}
	return n, nil
}

// steps works out whose rows are whose, table by table, before anything changes. The farthest tables come first and the
// person last, so that a deletion that stopped halfway still finds everything when it is tried again. next returns the
// values of one column in the rows that a step leads to.
func (c databaseConfig) steps(person []string, next func(from step, column string) ([]string, error)) ([]step, error) {
	type placed struct {
		related
		depth int
	}
	order := make([]placed, len(c.Related))
	for i, r := range c.Related {
		d, err := c.depth(r)
		if err != nil {
			return nil, err
		}
		order[i] = placed{r, d}
	}
	slices.SortStableFunc(order, func(a, b placed) int { return cmp.Compare(a.depth, b.depth) })
	root := step{related{rule: c.rule, Column: c.KeyColumn}, person}
	known := []step{root}
	asked := map[string][]string{}
	for _, r := range order {
		if r.Via == "" {
			known = append(known, step{r.related, person})
			continue
		}
		var keys []string
		for _, from := range known {
			if from.Table != r.Via || len(from.keys) == 0 {
				continue
			}
			what := strings.Join([]string{from.Table, from.Column, from.Via, from.Key, r.Key}, "\x00")
			found, ok := asked[what]
			if !ok {
				var err error
				if found, err = next(from, r.Key); err != nil {
					return nil, err
				}
				asked[what] = found
			}
			keys = append(keys, found...)
		}
		slices.Sort(keys)
		if keys = slices.Compact(keys); len(keys) > maxRecords {
			return nil, fmt.Errorf("more than %d rows in %s lead to %s for one person; check the columns that link them", maxRecords, r.Via, r.Table)
		}
		known = append(known, step{r.related, keys})
	}
	// Farthest first, and in the order they were written down where that makes no difference.
	out := make([]step, 0, len(known))
	for d := maxSteps; d > 0; d-- {
		for i, r := range order {
			if r.depth == d {
				out = append(out, known[i+1])
			}
		}
	}
	return append(out, root), nil
}

// parts counts every step.
func (c databaseConfig) parts(steps []step, count func(step) (int, error)) ([]Part, error) {
	var out []Part
	for i, s := range slices.Backward(steps) {
		p := Part{Table: s.Table, Action: s.Action, People: i == len(steps)-1 && c.KeyColumn != c.MatchColumn}
		if len(s.keys) > 0 {
			var err error
			if p.Rows, err = count(s); err != nil {
				return nil, err
			}
		}
		out = append(out, p)
	}
	return merged(out), nil
}

// guard stops a deletion that would go beyond what was approved.
func (c databaseConfig) guard(call Call, steps []step, count func(step) (int, error)) error {
	if call.Approved == nil {
		return nil
	}
	now, err := c.parts(steps, count)
	if err != nil {
		return err
	}
	if Beyond(call.Approved, now) {
		return &MoreError{now}
	}
	return nil
}

// batch keeps a statement short enough for every database. Oracle takes 1,000 values in a list, and SQL Server about
// 2,000 in a statement.
const batch = 500

// PeopleError means that one identifier matches too many people, so the settings must be wrong.
type PeopleError struct {
	n    int
	done string
}

func (e *PeopleError) Error() string {
	return fmt.Sprintf("%d people match one identifier, so nothing was %s; check the match and key columns. If one person can have many rows in this table, use the match column as the key column too", e.n, e.done)
}

func (c databaseConfig) checkRelated() error {
	for _, r := range c.Related {
		if r.Table == "" || r.Column == "" {
			return errors.New("each related table needs a table and a column")
		}
		if (r.Via == "") != (r.Key == "") {
			return fmt.Errorf("%s needs both the table it hangs from and the column there", r.Table)
		}
		if r.Via == r.Table {
			return fmt.Errorf("%s cannot hang from itself", r.Table)
		}
		if _, err := c.depth(r); err != nil {
			return err
		}
		if r.Action == actionKeep {
			continue
		}
		if err := r.check(); err != nil {
			return err
		}
	}
	return nil
}
