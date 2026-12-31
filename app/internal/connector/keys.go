package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// keysConfig is for stores that hold values under names, such as session:42 or /users/42/theme.
type keysConfig struct {
	DSN string `json:"dsn"`
	// Keys are the names that belong to one person, written with a stand-in for who it is: session:{id}:*
	Keys []string `json:"keys,omitempty"`
	// Members are lists, sets and hashes about many people, in which one entry is the person.
	Members []member `json:"members,omitempty"`
	// StopKey holds whether the person's data may be used. StopField is for one that is a hash.
	StopKey    string `json:"stop_key,omitempty"`
	StopField  string `json:"stop_field,omitempty"`
	StopValue  string `json:"stop_value,omitempty"`
	StartValue string `json:"start_value,omitempty"`
}

type member struct {
	Key    string `json:"key"`
	Member string `json:"member"`
}

// drawer is one open store of keys.
type drawer interface {
	close()
	// find visits the keys that could fit. Vowtro compares each name itself.
	find(ctx context.Context, s shape, visit func(key string) error) error
	// get returns the value in a form that can be written as JSON.
	get(ctx context.Context, key string) (value any, found bool, err error)
	set(ctx context.Context, key, value string) error
	remove(ctx context.Context, key string) (bool, error)
}

// lister is a drawer that also knows lists, sets and hashes.
type lister interface {
	has(ctx context.Context, key, member string) (int, error)
	drop(ctx context.Context, key, member string) (int, error)
	entries(ctx context.Context, key string, visit func(string) error) error
	field(ctx context.Context, key, field string) (string, bool, error)
	setField(ctx context.Context, key, field, value string) error
}

var (
	standIn  = regexp.MustCompile(`\{(id|email|phone)\}`)
	standsIn = map[string]string{"external_id": "{id}", "email": "{email}", "phone": "{phone}"}
)

// checkStandIn makes sure that a name can only ever fit one person.
func checkStandIn(text, identity string) error {
	want := standsIn[identity]
	found := standIn.FindAllString(text, -1)
	if len(found) == 0 {
		return fmt.Errorf("%q does not say who it is about; write %s where the person's value goes", text, want)
	}
	for _, x := range found {
		if x != want {
			return fmt.Errorf("%q uses %s, but this system looks people up by %s", text, x, want)
		}
	}
	if strings.ContainsAny(strings.ReplaceAll(text, want, ""), "{}") {
		return fmt.Errorf("%q has a stand-in that Vowtro does not know; use %s", text, want)
	}
	if strings.Contains(text, "*"+want) || strings.Contains(text, want+"*") {
		return fmt.Errorf("%q needs a sign between %s and *, or it would also fit other people whose value starts the same", text, want)
	}
	return nil
}

// shape is the name of a key with some parts left open.
type shape struct {
	// parts are the fixed pieces. Between two of them, anything goes.
	parts []string
	match *regexp.Regexp
	// before is the part that is the same for everybody. value is the person's, or empty for all of them.
	before, value string
}

// shapeFor fills in the person's value. A star that is part of the value stays an ordinary sign.
func shapeFor(text, value string) shape {
	s := shape{value: value, before: text[:standIn.FindStringIndex(text)[0]]}
	quoted := []string{}
	for p := range strings.SplitSeq(text, "*") {
		p = standIn.ReplaceAllLiteralString(p, value)
		s.parts, quoted = append(s.parts, p), append(quoted, regexp.QuoteMeta(p))
	}
	s.match = regexp.MustCompile(`(?s)^` + strings.Join(quoted, ".*") + `$`)
	return s
}

// shapeOfAll fits the keys of everybody, and its first group is the person's value.
func shapeOfAll(text string) shape {
	at := standIn.FindStringIndex(text)
	rest := standIn.ReplaceAllString(text[at[1]:], "*")
	s := shape{before: text[:at[0]], parts: append(strings.Split(text[:at[0]], "*"), strings.Split(rest, "*")...)}
	quote := func(t string) string {
		return strings.ReplaceAll(regexp.QuoteMeta(t), `\*`, ".*")
	}
	s.match = regexp.MustCompile(`(?s)^` + quote(text[:at[0]]) + `(.+?)` + quote(rest) + `$`)
	return s
}

func (s shape) exact() (string, bool) { return s.parts[0], len(s.parts) == 1 }

func (s shape) prefix() string { return s.parts[0] }

type keys struct {
	cfg      keysConfig
	identity string
	// stars says whether the store can look for names with an open part.
	stars bool
	open  drawerOpener
	// lookOnly leaves out the part of the test that tries the right to delete.
	lookOnly bool
}

type drawerOpener func(ctx context.Context) (drawer, error)

// makeKeys finishes a kind whose store opens like this. lists says whether it knows sets and hashes, and stars whether
// it can look for names with an open part.
func makeKeys(open func(n network, k Kind, dsn string) (drawerOpener, error), lists, stars bool) func(json.RawMessage, Options, Kind) (Connector, error) {
	return func(raw json.RawMessage, opts Options, k Kind) (Connector, error) {
		c := &keys{identity: opts.Identity, stars: stars, lookOnly: opts.LookOnly}
		if err := decode(raw, &c.cfg); err != nil {
			return nil, err
		}
		if err := c.cfg.check(opts.Identity, k, lists, stars); err != nil {
			return nil, err
		}
		// The longest come first, so that what is below a path goes before the path itself.
		slices.SortStableFunc(c.cfg.Keys, func(a, b string) int { return len(b) - len(a) })
		o, err := open(network{allowPrivate: opts.AllowPrivateNetworks}, k, c.cfg.DSN)
		c.open = o
		return c, err
	}
}

func (c *keysConfig) check(identity string, k Kind, lists, stars bool) error {
	if c.DSN == "" || len(c.Keys)+len(c.Members) == 0 {
		return errors.New("the connection address and at least one key are required")
	}
	named := slices.Clone(c.Keys)
	if c.StopKey != "" {
		named = append(named, c.StopKey)
	}
	for _, name := range named {
		if err := checkStandIn(name, identity); err != nil {
			return err
		}
		if !stars && strings.Contains(name, "*") {
			return fmt.Errorf("%s cannot search for keys, so write each one in full, without *", k.Name)
		}
	}
	if !lists && (len(c.Members) > 0 || c.StopField != "") {
		return fmt.Errorf("%s has no lists or hashes that Vowtro can look into", k.Name)
	}
	for _, m := range c.Members {
		if m.Key == "" || strings.ContainsAny(m.Key, "*{}") {
			return errors.New("name the list, set or hash in full, without * or a stand-in")
		}
		if err := checkStandIn(m.Member, identity); err != nil {
			return err
		}
		if strings.Contains(m.Member, "*") {
			return fmt.Errorf("write the entry in %s in full, without *", m.Key)
		}
	}
	if strings.Contains(c.StopKey, "*") {
		return errors.New("the key that stops use has to be written in full, without *")
	}
	if c.StopKey != "" && k.Group == groupSeries {
		return fmt.Errorf("%s cannot hold whether use has stopped", k.Name)
	}
	if c.StopKey != "" && c.StopValue == "" {
		return errors.New("say which value stops use")
	}
	if c.StopKey != "" && c.StopValue == c.StartValue {
		return errors.New("the values that stop and start use have to differ")
	}
	return nil
}

func (k *keys) with(ctx context.Context, do func(drawer) error) error {
	d, err := k.open(ctx)
	if err != nil {
		return err
	}
	defer d.close()
	return do(d)
}

// each visits the person's keys, every one of them once.
func (k *keys) each(ctx context.Context, d drawer, value string, visit func(name, key string) error) error {
	if value == "" || strings.ContainsFunc(value, unicode.IsControl) {
		return errors.New("this value cannot be part of a key")
	}
	seen := map[string]bool{}
	for _, name := range k.cfg.Keys {
		s := shapeFor(name, value)
		// Changing a store while listing it can skip keys, so the list comes first.
		var found []string
		if err := d.find(ctx, s, func(key string) error {
			if s.match.MatchString(key) && !seen[key] {
				seen[key], found = true, append(found, key)
			}
			return nil
		}); err != nil {
			return err
		}
		for _, key := range found {
			if err := visit(name, key); err != nil {
				return err
			}
		}
	}
	return nil
}

// Test looks for somebody who cannot exist, and deletes a key that cannot exist, so it proves the rights and changes nothing.
func (k *keys) Test(ctx context.Context) error {
	nobody := "vowtro-test-" + strings.TrimPrefix(anew(), "masked-")
	return k.with(ctx, func(d drawer) error {
		if err := k.each(ctx, d, nobody, func(string, string) error { return nil }); err != nil {
			return err
		}
		for _, name := range k.cfg.Keys {
			if k.lookOnly {
				break
			}
			if _, err := d.remove(ctx, strings.ReplaceAll(standIn.ReplaceAllLiteralString(name, nobody), "*", "x")); err != nil {
				return err
			}
		}
		for _, m := range k.cfg.Members {
			if _, err := d.(lister).has(ctx, m.Key, nobody); err != nil {
				return fmt.Errorf("%s: %w", m.Key, err)
			}
		}
		return nil
	})
}

func (k *keys) Find(ctx context.Context, c Call) (n int, err error) {
	value := c.Subject.Get(k.identity)
	err = k.with(ctx, func(d drawer) error {
		if err := k.each(ctx, d, value, func(string, string) error { n++; return nil }); err != nil {
			return err
		}
		for _, m := range k.cfg.Members {
			some, err := d.(lister).has(ctx, m.Key, standIn.ReplaceAllLiteralString(m.Member, value))
			if err != nil {
				return err
			}
			n += some
		}
		return nil
	})
	return n, err
}

func (k *keys) stopKey(c Call) (string, error) {
	value := c.Subject.Get(k.identity)
	if value == "" || strings.ContainsFunc(value, unicode.IsControl) {
		return "", errors.New("this value cannot be part of a key")
	}
	return standIn.ReplaceAllLiteralString(k.cfg.StopKey, value), nil
}

func (k *keys) use(ctx context.Context, c Call, value string) error {
	if k.cfg.StopKey == "" || value == "" {
		return ErrUnsupported
	}
	key, err := k.stopKey(c)
	if err != nil {
		return err
	}
	return k.with(ctx, func(d drawer) error {
		if k.cfg.StopField != "" {
			return d.(lister).setField(ctx, key, k.cfg.StopField, value)
		}
		return d.set(ctx, key, value)
	})
}

func (k *keys) Stop(ctx context.Context, c Call) error { return k.use(ctx, c, k.cfg.StopValue) }

func (k *keys) Start(ctx context.Context, c Call) error { return k.use(ctx, c, k.cfg.StartValue) }

// InUse counts a missing value as in use, because then nothing tells the company's own code to stop.
func (k *keys) InUse(ctx context.Context, c Call) (n int, err error) {
	if k.cfg.StopKey == "" {
		return 0, ErrUnsupported
	}
	key, err := k.stopKey(c)
	if err != nil {
		return 0, err
	}
	err = k.with(ctx, func(d drawer) error {
		var now any
		var err error
		if k.cfg.StopField != "" {
			now, _, err = d.(lister).field(ctx, key, k.cfg.StopField)
		} else {
			now, _, err = d.get(ctx, key)
		}
		if err == nil && (now == nil || textOfValue(now) != k.cfg.StopValue) {
			n = 1
		}
		return err
	})
	return n, err
}

func (k *keys) Delete(ctx context.Context, c Call) (n int, err error) {
	value := c.Subject.Get(k.identity)
	err = k.with(ctx, func(d drawer) error {
		for _, m := range k.cfg.Members {
			some, err := d.(lister).drop(ctx, m.Key, standIn.ReplaceAllLiteralString(m.Member, value))
			if err != nil {
				return err
			}
			n += some
		}
		return k.each(ctx, d, value, func(_, key string) error {
			gone, err := d.remove(ctx, key)
			if gone {
				n++
			}
			return err
		})
	})
	return n, err
}

func (k *keys) Match(ctx context.Context, key []byte, hashes [][]byte) (found []Subject, err error) {
	if !k.stars {
		return nil, ErrUnsupported
	}
	seen := map[string]bool{}
	look := func(value string) {
		if s := SubjectFrom(k.identity, value); !seen[s.Get(k.identity)] && contains(hashes, MatchHash(key, k.identity, value)) {
			seen[s.Get(k.identity)], found = true, append(found, s)
		}
	}
	err = k.with(ctx, func(d drawer) error {
		for _, name := range k.cfg.Keys {
			s := shapeOfAll(name)
			if err := d.find(ctx, s, func(key string) error {
				if m := s.match.FindStringSubmatch(key); m != nil {
					look(m[1])
				}
				return nil
			}); err != nil {
				return err
			}
		}
		for _, m := range k.cfg.Members {
			s := shapeOfAll(m.Member)
			if err := d.(lister).entries(ctx, m.Key, func(entry string) error {
				if m := s.match.FindStringSubmatch(entry); m != nil {
					look(m[1])
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return found, err
}

func (k *keys) Read(ctx context.Context, c Call) (out []Records, err error) {
	value := c.Subject.Get(k.identity)
	var all copied
	err = k.with(ctx, func(d drawer) error {
		if err := k.each(ctx, d, value, func(name, key string) error {
			v, found, err := d.get(ctx, key)
			if err != nil || !found {
				return err
			}
			row, err := json.Marshal(map[string]any{"key": key, "value": v})
			if err != nil {
				return err
			}
			return all.add(name, []json.RawMessage{row})
		}); err != nil {
			return err
		}
		for _, m := range k.cfg.Members {
			entry := standIn.ReplaceAllLiteralString(m.Member, value)
			n, err := d.(lister).has(ctx, m.Key, entry)
			if err != nil {
				return err
			}
			if n == 0 {
				continue
			}
			row, err := json.Marshal(map[string]any{"entry": entry})
			if err != nil {
				return err
			}
			if err := all.add(m.Key, []json.RawMessage{row}); err != nil {
				return err
			}
		}
		return nil
	})
	return all, err
}
