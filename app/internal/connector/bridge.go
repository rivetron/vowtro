package connector

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Databases that only have a Java driver are reached through a small program next to Vowtro, the bridge. Their SQL
// differs a lot, so Vowtro only sends them statements that all of them know, and compares the values itself.

var (
	bridgeHost   = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	bridgePath   = regexp.MustCompile(`^[\w$#@.-]*(/[\w$#@.-]+)*$`)
	bridgeOption = regexp.MustCompile(`^[\w$#.-]+$`)
	bareName     = regexp.MustCompile(`^[\w$#]+$`)
)

// overBridge opens a database through the bridge. In the pattern of its address, {host} stands for host and port,
// {name} and {port} for each of them, {path} for what comes after, {file} for the same on the server's disk, and {server} for the option of that name. Without
// a pattern, the host is the name of a database in the bridge's own list.
func overBridge(pattern string) func(network, Kind, string) (opener, address, error) {
	return func(n network, k Kind, dsn string) (opener, address, error) {
		allowed := []string{"schema"}
		if strings.Contains(pattern, "{server}") {
			allowed = append(allowed, "server")
		}
		if !n.allowPrivate {
			// The bridge dials on its own, so Vowtro cannot check there which addresses it reaches.
			return nil, address{}, errors.New("this database needs the bridge, which only works where Vowtro may reach private networks")
		}
		a, err := n.readAddress(dsn, k, allowed...)
		if err != nil {
			return nil, a, err
		}
		// Anything else in a JDBC address could switch on options of the driver, and some of those run code.
		if !bridgeHost.MatchString(a.host) || !bridgePath.MatchString(a.path) || slices.Contains(strings.Split(a.path, "/"), "..") {
			return nil, a, fmt.Errorf("write the address like this: %s", k.Address)
		}
		for _, name := range allowed {
			if v := a.options[name]; v != "" && !bridgeOption.MatchString(v) {
				return nil, a, fmt.Errorf("%s in the address may only have letters, digits and _ . - $ #", name)
			}
		}
		if a.tls != "" {
			return nil, a, errors.New("for an encrypted connection, write the driver's own address into the bridge's list and use jdbc://user:password@name")
		}
		if strings.Contains(pattern, "{server}") && a.options["server"] == "" {
			return nil, a, errors.New("add the name of the server to the address, such as ?server=name")
		}
		form := url.Values{"user": {a.user}, "password": {a.password}}
		if pattern == "" {
			form.Set("source", a.host)
		} else {
			file := a.path
			if strings.Contains(file, "/") {
				file = "/" + file
			}
			form.Set("url", strings.NewReplacer("{host}", a.hostPort(), "{name}", a.host, "{port}", a.port, "{path}", a.path, "{file}", file, "{server}", a.options["server"]).Replace(pattern))
		}
		return func(ctx context.Context) (store, error) {
			if pattern != "" {
				if err := n.checkHost(ctx, a.host); err != nil {
					return nil, err
				}
			}
			s, err := n.bridge.open(ctx, form, a.options["schema"])
			if err != nil && a.password != "" {
				// Some drivers repeat what they were given.
				err = errors.New(strings.ReplaceAll(err.Error(), a.password, "(password)"))
			}
			return s, err
		}, a, nil
	}
}

// checkHost refuses the addresses that Vowtro itself never calls, such as the one where a cloud hands out credentials.
// The bridge can know names that Vowtro does not, so a name without an address is left to the bridge.
func (n network) checkHost(ctx context.Context, host string) error {
	found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil
	}
	for _, ip := range found {
		if err := n.check("", netip.AddrPortFrom(ip, 0).String(), nil); err != nil {
			return err
		}
	}
	return nil
}

// bridged is a database behind the bridge.
type bridged struct {
	bridge       Bridge
	id, schema   string
	sign         string
	transactions bool
	seen         map[string][]Column
}

type bridgeLine struct {
	Error        string            `json:"error"`
	End          bool              `json:"end"`
	Session      string            `json:"session"`
	Quote        string            `json:"quote"`
	Transactions bool              `json:"transactions"`
	Columns      []string          `json:"columns"`
	Row          []json.RawMessage `json:"row"`
	Table        string            `json:"table"`
	Name         string            `json:"name"`
	Kind         string            `json:"kind"`
	Type         int               `json:"type"`
	Length       int               `json:"length"`
	Required     bool              `json:"required"`
	Key          bool              `json:"key"`
	To           string            `json:"to"`
}

// post reads the answer line by line. Only an answer with its last line is whole.
func (b Bridge) post(ctx context.Context, path string, form url.Values, visit func(bridgeLine) error) error {
	if b.URL == "" {
		return errors.New("this database is reached through the bridge, which is not set up here")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(b.URL, "/")+path, strings.NewReader(form.Encode()))
	if err != nil {
		return errors.New("the bridge's address is not usable")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+b.Token)
	// Whoever runs Vowtro chose this address, so the rules for addresses that people type in do not apply.
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("the bridge does not answer: %w", withoutURL(err))
	}
	defer res.Body.Close()
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(make([]byte, 0, 1<<16), maxAnswer)
	for lines.Scan() {
		var l bridgeLine
		if err := json.Unmarshal(lines.Bytes(), &l); err != nil {
			return errors.New("the bridge gave an answer that Vowtro does not know")
		}
		switch {
		case l.Error != "" && res.StatusCode == http.StatusBadRequest:
			return fmt.Errorf("the database said: %s", l.Error)
		case l.Error != "":
			return errors.New(l.Error)
		case l.End:
			return nil
		}
		if err := visit(l); err != nil {
			return err
		}
	}
	if err := lines.Err(); err != nil {
		return withoutURL(err)
	}
	return errors.New("the bridge stopped in the middle of its answer")
}

func (b Bridge) open(ctx context.Context, form url.Values, schema string) (store, error) {
	s := &bridged{bridge: b, schema: schema, seen: map[string][]Column{}}
	err := b.post(ctx, "/open", form, func(l bridgeLine) error {
		s.id, s.sign, s.transactions = l.Session, l.Quote, l.Transactions
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (s *bridged) close() {
	// The bridge also closes it by itself after a while.
	_ = s.bridge.post(context.Background(), "/close", url.Values{"session": {s.id}}, func(bridgeLine) error { return nil })
}

func (s *bridged) quote(name string) (string, error) {
	if s.sign == "" {
		if !bareName.MatchString(name) {
			return "", fmt.Errorf("this database cannot use %q as a name", name)
		}
		return name, nil
	}
	return s.sign + strings.ReplaceAll(name, s.sign, s.sign+s.sign) + s.sign, nil
}

func (s *bridged) table(name string) (string, error) {
	t, err := s.quote(name)
	if err != nil || s.schema == "" {
		return t, err
	}
	in, err := s.quote(s.schema)
	return in + "." + t, err
}

// bound is a value for a statement, with the number JDBC gives its type.
func bound(c Column, v string) string {
	if c.Bool || numberType(c.Type) {
		if yes, ok := yesAs("1", "0")(c, v); ok {
			v = yes
		}
	}
	return strconv.Itoa(c.code) + ":" + v
}

func (s *bridged) ask(ctx context.Context, query string, args []string, limit int, visit func(cols []string, row []json.RawMessage) error) error {
	form := url.Values{"session": {s.id}, "sql": {query}, "arg": args}
	if limit > 0 {
		form.Set("max", strconv.Itoa(limit))
	}
	var cols []string
	return s.bridge.post(ctx, "/run", form, func(l bridgeLine) error {
		if l.Columns != nil {
			cols = l.Columns
			return nil
		}
		if l.Row == nil {
			return nil
		}
		return visit(cols, l.Row)
	})
}

func (s *bridged) exec(ctx context.Context, query string, args []string) error {
	return s.ask(ctx, query, args, 0, func([]string, []json.RawMessage) error { return nil })
}

// textIn reads a value as text. Numbers keep every digit.
func textIn(v json.RawMessage) string {
	var text string
	if json.Unmarshal(v, &text) == nil {
		return text
	}
	if string(v) == "null" {
		return ""
	}
	return string(v)
}

func (s *bridged) describe(ctx context.Context, table string) ([]Column, error) {
	if c, ok := s.seen[table]; ok {
		return c, nil
	}
	var out []Column
	err := s.bridge.post(ctx, "/columns", url.Values{"session": {s.id}, "table": {table}, "schema": {s.schema}}, func(l bridgeLine) error {
		c := Column{Table: l.Table, Name: l.Name, Type: strings.ToLower(l.Kind), exact: l.Kind, Length: l.Length, Required: l.Required, required: l.Required,
			Key: l.Key, To: l.To, code: l.Type}
		// The numbers are those of java.sql.Types.
		c.Text = slices.Contains([]int{1, 12, -1, -15, -9, -16, 2005, 2011}, l.Type) && c.Type != "uuid"
		c.Bool = l.Type == 16 || l.Type == -7 || strings.HasPrefix(c.Type, "bool")
		out = append(out, c)
		return nil
	})
	if err == nil {
		s.seen[table] = out
	}
	return out, err
}

func (s *bridged) column(ctx context.Context, table, name string) (Column, error) {
	columns, err := s.describe(ctx, table)
	if err != nil {
		return Column{}, err
	}
	return pick(columns, table, name)
}

func (s *bridged) databases(context.Context) ([]string, error) { return nil, errOneDatabase }

// bridgeQuery is a condition with its values.
type bridgeQuery struct {
	sql  string
	args []string
}

func (q *bridgeQuery) in(col string, c Column, values []string) {
	marks := make([]string, len(values))
	for i, v := range values {
		marks[i] = "?"
		q.args = append(q.args, bound(c, v))
	}
	q.sql = col + " in (" + strings.Join(marks, ", ") + ")"
}

// long says whether a column is too long for a database to compare.
func (c Column) long() bool { return slices.Contains([]int{-1, -16, 2005, 2011}, c.code) }

func (c Column) binary() bool {
	return slices.Contains([]int{-2, -3, -4, 2004}, c.code)
}

var errNobody = errors.New("nobody")

// where writes a condition. For an identity it first asks which values the column holds that fit it, and compares them
// itself: some databases take José for Jose, and few can tidy a phone number. It gives errNobody when nothing fits.
func (s *bridged) where(ctx context.Context, table string, w where) (q bridgeQuery, err error) {
	c, err := s.column(ctx, table, w.column)
	if err != nil {
		return q, err
	}
	col, err := s.quote(w.column)
	if err != nil {
		return q, err
	}
	values := w.values
	if w.identity != "" {
		if values, err = s.fitting(ctx, table, c, col, w); err != nil {
			return q, err
		}
	}
	if len(values) == 0 {
		return q, errNobody
	}
	if c.binary() {
		return q, fmt.Errorf("%s.%s is not text or a number, so Vowtro cannot look for it", table, c.Name)
	}
	q.in(col, c, values)
	if w.except != nil {
		not, err := s.quote(w.except.column.Name)
		if err != nil {
			return q, err
		}
		q.sql += " and (" + not + " is null or " + not + " <> ?)"
		q.args = append(q.args, bound(w.except.column, w.except.value))
	}
	return q, nil
}

func (s *bridged) fitting(ctx context.Context, table string, c Column, col string, w where) ([]string, error) {
	from, err := s.table(table)
	if err != nil {
		return nil, err
	}
	want := w.values[0]
	if c.Text && c.Length > 0 && w.identity != "phone" && utf8.RuneCountInString(want) > c.Length {
		return nil, nil
	}
	query, args := "select "+col+" from "+from+" where "+col+" is not null", []string(nil)
	switch {
	case !c.Text && numberType(c.Type):
		if _, err := strconv.ParseFloat(want, 64); err != nil {
			return nil, nil
		}
		return []string{want}, nil
	case c.Text && !c.long() && w.identity != "phone" && !strings.ContainsFunc(want, func(r rune) bool { return r > unicode.MaxASCII }):
		// Only for speed. A letter outside English could be made small in another way there than here.
		query, args = "select "+col+" from "+from+" where lower(trim("+col+")) = ?", []string{bound(c, strings.ToLower(want))}
	}
	var out []string
	err = s.ask(ctx, query, args, 0, func(_ []string, row []json.RawMessage) error {
		v := textIn(row[0])
		if SubjectFrom(w.identity, v).Get(w.identity) == want && !slices.Contains(out, v) {
			if out = append(out, v); len(out) > 100 {
				return errors.New("one identifier is written in more than 100 ways here; check the match column")
			}
		}
		return nil
	})
	if err != nil || len(out) == 0 {
		return nil, err
	}
	// The database may find more with these values than Vowtro did.
	var q bridgeQuery
	q.in(col, c, out)
	return out, s.ask(ctx, "select "+col+" from "+from+" where "+q.sql, q.args, 0, func(_ []string, row []json.RawMessage) error {
		if v := textIn(row[0]); SubjectFrom(w.identity, v).Get(w.identity) != want {
			return fmt.Errorf("this database takes other values in %s.%s for the same one, so Vowtro cannot tell these people apart", table, c.Name)
		}
		return nil
	})
}

// read runs a query for the rows of a condition. Nobody means no rows.
func (s *bridged) read(ctx context.Context, what, table string, w where, limit int, visit func(cols []string, row []json.RawMessage) error) error {
	q, err := s.where(ctx, table, w)
	if errors.Is(err, errNobody) {
		return nil
	}
	if err != nil {
		return err
	}
	from, err := s.table(table)
	if err != nil {
		return err
	}
	return s.ask(ctx, "select "+what+" from "+from+" where "+q.sql, q.args, limit, visit)
}

func (s *bridged) count(ctx context.Context, table string, w where) (n int, err error) {
	err = s.read(ctx, "count(*)", table, w, 0, func(_ []string, row []json.RawMessage) error {
		n, err = strconv.Atoi(textIn(row[0]))
		return err
	})
	return n, err
}

func (s *bridged) distinct(ctx context.Context, table, name string, _ bool, w where, limit int) (out []string, err error) {
	c, err := s.column(ctx, table, name)
	if err != nil {
		return nil, err
	}
	if c.binary() {
		return nil, fmt.Errorf("%s.%s is not text or a number, so it cannot be used as a key", table, name)
	}
	col, err := s.quote(name)
	if err != nil {
		return nil, err
	}
	err = s.read(ctx, col, table, w, 0, func(_ []string, row []json.RawMessage) error {
		if v := textIn(row[0]); v != "" && len(out) < limit && !slices.Contains(out, v) {
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

func (s *bridged) rows(ctx context.Context, table string, w where, limit int) (out []json.RawMessage, err error) {
	err = s.read(ctx, "*", table, w, limit, func(cols []string, row []json.RawMessage) error {
		var b strings.Builder
		for i, v := range row {
			name, err := json.Marshal(cols[i])
			if err != nil {
				return err
			}
			b.WriteString(map[bool]string{true: "{", false: ","}[i == 0] + string(name) + ":" + string(v))
		}
		out = append(out, json.RawMessage(b.String()+"}"))
		return nil
	})
	return out, err
}

func (s *bridged) each(ctx context.Context, table, name string, visit func(string)) error {
	from, err := s.table(table)
	if err != nil {
		return err
	}
	col, err := s.quote(name)
	if err != nil {
		return err
	}
	return s.ask(ctx, "select "+col+" from "+from+" where "+col+" is not null", nil, 0, func(_ []string, row []json.RawMessage) error {
		visit(textIn(row[0]))
		return nil
	})
}

// maskFor is a new mask that fits the column. It is random, so it says nothing about the person.
func maskFor(c Column) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails
	random := hex.EncodeToString(b)
	switch n := c.Length; {
	case n <= 0 || n >= len("masked-")+32:
		return "masked-" + random
	case n >= len("masked-")+8:
		return "masked-" + random[:n-len("masked-")]
	default:
		return random[:min(n, 32)]
	}
}

func (s *bridged) change(ctx context.Context, table string, set []setting, w where) (int, error) {
	q, err := s.where(ctx, table, w)
	if errors.Is(err, errNobody) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	from, err := s.table(table)
	if err != nil {
		return 0, err
	}
	// Few of these databases say how many rows changed.
	n, err := s.count(ctx, table, w)
	if err != nil || n == 0 {
		return 0, err
	}
	var parts []string
	var args []string
	for _, x := range set {
		col, err := s.quote(x.column.Name)
		if err != nil {
			return 0, err
		}
		switch {
		case x.handling == HandleEmpty:
			parts = append(parts, col+" = null")
		case x.handling == HandleMask && (x.column.long() || x.column.Name == w.column):
			// A long text cannot be compared, and no database asks for it to be unique.
			parts, args = append(parts, col+" = ?"), append(args, bound(x.column, maskFor(x.column)))
		case x.handling == HandleMask:
			if err := s.mask(ctx, from, col, x.column, q); err != nil {
				return 0, err
			}
		default:
			parts, args = append(parts, col+" = ?"), append(args, bound(x.column, x.value))
		}
	}
	if len(parts) > 0 {
		err = s.exec(ctx, "update "+from+" set "+strings.Join(parts, ", ")+" where "+q.sql, slices.Concat(args, q.args))
	}
	return n, err
}

// mask gives each different value a mask of its own, because the column may have to be unique.
func (s *bridged) mask(ctx context.Context, from, col string, c Column, q bridgeQuery) error {
	var old []string
	err := s.ask(ctx, "select "+col+" from "+from+" where "+q.sql, q.args, 0, func(_ []string, row []json.RawMessage) error {
		if v := textIn(row[0]); string(row[0]) != "null" && !slices.Contains(old, v) {
			if old = append(old, v); len(old) > maxRecords {
				return fmt.Errorf("more than %d rows point at one person; check the column that links them", maxRecords)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, v := range old {
		if err := s.exec(ctx, "update "+from+" set "+col+" = ? where "+q.sql+" and "+col+" = ?",
			slices.Concat([]string{bound(c, maskFor(c))}, q.args, []string{bound(c, v)})); err != nil {
			return err
		}
	}
	return nil
}

func (s *bridged) remove(ctx context.Context, table string, w where) (int, error) {
	q, err := s.where(ctx, table, w)
	if errors.Is(err, errNobody) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	from, err := s.table(table)
	if err != nil {
		return 0, err
	}
	n, err := s.count(ctx, table, w)
	if err != nil || n == 0 {
		return 0, err
	}
	return n, s.exec(ctx, "delete from "+from+" where "+q.sql, q.args)
}

func (s *bridged) probe(ctx context.Context, r rule) error {
	from, err := s.table(r.Table)
	if err != nil {
		return err
	}
	query := "delete from " + from + " where 1 = 0"
	if r.Action != "delete" {
		var parts []string
		for _, name := range slices.Concat(r.ClearColumns, r.MaskColumns) {
			col, err := s.quote(name)
			if err != nil {
				return err
			}
			parts = append(parts, col+" = null")
		}
		query = "update " + from + " set " + strings.Join(parts, ", ") + " where 1 = 0"
	}
	if !s.transactions {
		return s.exec(ctx, query, nil)
	}
	if err := s.step(ctx, "/begin", false); err != nil {
		return err
	}
	// Taken back whatever happens, because a trigger can fire even when no row changes.
	err = s.exec(ctx, query, nil)
	return errors.Join(err, s.step(ctx, "/end", false))
}

func (s *bridged) step(ctx context.Context, path string, commit bool) error {
	return s.bridge.post(ctx, path, url.Values{"session": {s.id}, "commit": {strconv.FormatBool(commit)}}, func(bridgeLine) error { return nil })
}

func (s *bridged) atomically(ctx context.Context, steps func(store) error) error {
	if !s.transactions {
		return steps(s)
	}
	if err := s.step(ctx, "/begin", false); err != nil {
		return err
	}
	err := steps(s)
	return errors.Join(err, s.step(ctx, "/end", err == nil))
}
