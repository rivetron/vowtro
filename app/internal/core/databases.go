package core

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	"github.com/rivetron/vowtro/internal/connector"
)

// maxDatabases keeps a shared server with hundreds of databases from flooding the map.
const maxDatabases = 100

const people = `customer|user|client|member|account|person|people|patient|student|employee|buyer|guest|subscriber|contact|lead|profile`

var (
	peopleTable = regexp.MustCompile(`(^|[._])(` + people + `)s?$`)
	personID    = regexp.MustCompile(`^(` + people + `)_?(id|uuid|ref)$`)
	emailColumn = regexp.MustCompile(`e_?mail`)
	phoneColumn = regexp.MustCompile(`phone|mobile|msisdn`)
	useColumn   = regexp.MustCompile(`marketing|newsletter|promo|subscribed|opt_?in|offers`)
	stopsUse    = regexp.MustCompile(`unsub|out|stop|block|no_`)
)

// proposal is Vowtro's reading of a database it has not connected yet, from table structure alone.
type proposal struct {
	table, match, key, identity, stop string
	action                            tableRule
	related                           []tableRule
	fields                            []string
}

type tableRule struct {
	Table        string   `json:"table"`
	Column       string   `json:"column"`
	Action       string   `json:"action"`
	ClearColumns []string `json:"clear_columns,omitempty"`
	MaskColumns  []string `json:"mask_columns,omitempty"`
	// Via and Key say what Column points at, when that is not the person.
	Via string `json:"via,omitempty"`
	Key string `json:"key,omitempty"`
}

// ruleFor keeps a row that belongs to a person and removes the person from it. Where the database does not
// allow that, the row is deleted.
func ruleFor(columns []connector.Column, link connector.Column) tableRule {
	r := tableRule{Table: link.Table, Column: link.Name, Action: "clear"}
	for _, c := range columns {
		if c.Name != link.Name && looksPersonal(c.Name) == nil {
			continue
		}
		switch {
		case !c.Required:
			r.ClearColumns = append(r.ClearColumns, c.Name)
		case c.Text && c.To == "" && !c.Key:
			r.MaskColumns = append(r.MaskColumns, c.Name)
		default:
			return tableRule{Table: link.Table, Column: link.Name, Action: "delete"}
		}
	}
	return r
}

// ruleBelow is ruleFor for a table that hangs from another one. A row that stays has to go on pointing at a row that
// stays, and a table with nothing personal in it only matters for what hangs from it.
func ruleBelow(columns []connector.Column, link connector.Column, parent tableRule) tableRule {
	r := ruleFor(columns, link)
	if parent.Action != "delete" {
		kept := slices.DeleteFunc(slices.Clone(columns), func(c connector.Column) bool { return c.Name == link.Name && looksPersonal(c.Name) == nil })
		if r = ruleFor(kept, link); r.Action == "clear" && len(r.ClearColumns)+len(r.MaskColumns) == 0 {
			r.Action = connector.HandleKeep
		}
	}
	_, r.Key, _ = connector.SplitField(link.To)
	r.Via = parent.Table
	return r
}

// below adds the tables that hang from the ones already found, as deep as they go.
func below(best *proposal, names []string, tables map[string][]connector.Column) {
	seen := map[string]bool{best.table: true}
	for _, r := range best.related {
		seen[r.Table] = true
	}
	for i := -1; i < len(best.related); i++ {
		parent := best.action
		if i >= 0 {
			parent = best.related[i]
		}
		for _, name := range names {
			if seen[name] {
				continue
			}
			for _, c := range tables[name] {
				if to, _, ok := connector.SplitField(c.To); ok && to == parent.Table {
					best.related, seen[name] = append(best.related, ruleBelow(tables[name], c, parent)), true
					break
				}
			}
		}
	}
	// A table that leads nowhere needs no rule.
	for i := len(best.related) - 1; i >= 0; i-- {
		r := best.related[i]
		if r.Action == connector.HandleKeep && !slices.ContainsFunc(best.related, func(x tableRule) bool { return x.Via == r.Table }) {
			best.related = slices.Delete(best.related, i, i+1)
		}
	}
}

// propose finds the table that holds people and how the other tables hang off it.
func propose(columns []connector.Column) (proposal, bool) {
	tables := map[string][]connector.Column{}
	pointedAt := map[string]int{}
	var names []string
	for _, c := range columns {
		if tables[c.Table] == nil {
			names = append(names, c.Table)
		}
		tables[c.Table] = append(tables[c.Table], c)
		if table, _, ok := connector.SplitField(c.To); ok {
			pointedAt[table]++
		}
	}
	var best proposal
	var link connector.Column
	top := 0
	for _, name := range names {
		p := proposal{table: name}
		var match connector.Column
		score, personalColumns := 0, 0
		// An email address or phone number in a table of orders can be someone else's, such as whoever a
		// parcel goes to. There, the customer's ID says whose row it is.
		listsPeople := peopleTable.MatchString(strings.ToLower(name))
		idScore := 40
		if listsPeople {
			idScore = 10
		}
		for _, c := range tables[name] {
			lower := strings.ToLower(c.Name)
			if looksPersonal(c.Name) != nil {
				personalColumns++
			}
			if c.Key {
				p.key = c.Name
			}
			if c.Bool && p.stop == "" && useColumn.MatchString(lower) && !stopsUse.MatchString(lower) {
				p.stop = c.Name
			}
			switch {
			case c.Text && emailColumn.MatchString(lower) && score < 30:
				match, p.identity, score = c, "email", 30
			case c.Text && phoneColumn.MatchString(lower) && score < 20:
				match, p.identity, score = c, "phone", 20
			case personID.MatchString(lower) && score < idScore:
				match, p.identity, score = c, "external_id", idScore
			}
		}
		// A table of events has many rows for one person, so its own key would look like many people.
		if p.identity == "external_id" || score > 0 && !listsPeople && pointedAt[name] == 0 {
			p.key = match.Name
		}
		if score == 0 || p.key == "" {
			continue
		}
		if listsPeople {
			score += 40
		}
		if score += min(personalColumns, 5) + min(pointedAt[name], 5); score > top {
			p.match = match.Name
			best, link, top = p, match, score
		}
	}
	if top == 0 {
		return best, false
	}
	if best.identity == "external_id" {
		best.action = ruleFor(tables[best.table], link)
	} else {
		best.action = tableRule{Table: best.table, Action: "delete"}
	}
	for _, name := range names {
		if name == best.table {
			continue
		}
		for _, c := range tables[name] {
			// Services rarely point at each other's tables, so the same column name counts as well.
			if c.To == best.table+"."+best.key || best.identity == "external_id" && c.Name == best.match {
				best.related = append(best.related, ruleFor(tables[name], c))
				break
			}
		}
	}
	below(&best, names, tables)
	for _, c := range columns {
		if looksPersonal(c.Name) != nil {
			best.fields = append(best.fields, c.Table+"."+c.Name)
		}
	}
	return best, true
}

func (p proposal) config(dsn string) (json.RawMessage, error) {
	cfg := map[string]any{"dsn": dsn, "table": p.table, "match_column": p.match, "key_column": p.key, "action": p.action.Action,
		"clear_columns": p.action.ClearColumns, "mask_columns": p.action.MaskColumns, "related": p.related}
	if p.stop != "" {
		cfg["stop_column"], cfg["stop_value"] = p.stop, "false"
	}
	return json.Marshal(cfg)
}

// ServerInput names a database server: by its address, or through a system that is already on it.
type ServerInput struct {
	Address  string `json:"address"`
	SystemID string `json:"system_id"`
}

func (c *Core) serverAddress(ctx context.Context, in ServerInput) (string, error) {
	if in.SystemID == "" {
		if err := required("the server's address", in.Address, 1000); err != nil {
			return "", err
		}
		return strings.TrimSpace(in.Address), nil
	}
	sys, err := c.loadSystem(ctx, in.SystemID)
	if err != nil {
		return "", err
	}
	if !connector.IsDatabase(sys.Kind) {
		return "", invalid("%s is not a database", sys.Name)
	}
	return c.addressOf(sys)
}

func (c *Core) addressOf(sys openSystem) (string, error) {
	raw, err := c.openConfig(sys.ConfigEnc)
	if err != nil {
		return "", err
	}
	var cfg struct {
		DSN string `json:"dsn"`
	}
	return cfg.DSN, json.Unmarshal(raw, &cfg)
}

type FoundDatabase struct {
	Name string `json:"name"`
	// System is set when the database is already on the map.
	System   string   `json:"system"`
	Error    string   `json:"error"`
	Table    string   `json:"table"`
	Match    string   `json:"match_column"`
	Identity string   `json:"identity"`
	Fields   []string `json:"fields"`
}

// LookAtServer lists a server's databases and what Vowtro would add for each. It reads table and column
// names, never the data.
func (c *Core) LookAtServer(ctx context.Context, in ServerInput) ([]FoundDatabase, error) {
	dsn, err := c.serverAddress(ctx, in)
	if err != nil {
		return nil, err
	}
	if _, err := connector.WithDatabase(dsn, ""); err != nil {
		return nil, invalid("%s", err)
	}
	opts := c.connectorOptions("")
	names, err := connector.Databases(ctx, dsn, opts)
	if err != nil {
		return nil, invalid("this server cannot be read: %s", scrub(err.Error(), Subject{}))
	}
	on, err := c.onServer(ctx, dsn)
	if err != nil {
		return nil, err
	}
	out := []FoundDatabase{}
	for _, name := range names {
		if on[name] != ownDatabase && len(out) < maxDatabases {
			out = append(out, FoundDatabase{Name: name, System: on[name], Fields: []string{}})
		}
	}
	var group errgroup.Group
	group.SetLimit(6)
	for i := range out {
		group.Go(func() error {
			p, err := c.readDatabase(ctx, dsn, out[i].Name)
			if err != nil {
				out[i].Error = err.Error()
				return nil
			}
			out[i].Table, out[i].Match, out[i].Identity, out[i].Fields = p.table, p.match, p.identity, append(out[i].Fields, p.fields...)
			return nil
		})
	}
	err = group.Wait()
	// The one that comes with the server only counts when somebody keeps people in it.
	return slices.DeleteFunc(out, func(d FoundDatabase) bool { return d.Name == connector.Usual && d.System == "" && d.Error != "" }), err
}

func (c *Core) readDatabase(ctx context.Context, dsn, name string) (proposal, error) {
	to, err := connector.WithDatabase(dsn, name)
	if err != nil {
		return proposal{}, invalid("%s", err)
	}
	columns, err := connector.Columns(ctx, to, c.connectorOptions(""))
	if err != nil {
		return proposal{}, invalid("it cannot be read: %s", scrub(err.Error(), Subject{}))
	}
	p, ok := propose(columns)
	if !ok {
		return p, invalid("no table here looks like it holds people")
	}
	return p, nil
}

const ownDatabase = "\x00own"

// onServer names the system for each database that is on the map and on the same server as dsn.
func (c *Core) onServer(ctx context.Context, dsn string) (map[string]string, error) {
	server, _ := connector.Place(dsn)
	systems, err := many[openSystem](ctx, c.db, openSystemSQL+` and kind = any($1) order by name`, connector.DatabaseKinds())
	if err != nil {
		return nil, err
	}
	on := map[string]string{}
	for _, s := range systems {
		address, err := c.addressOf(s)
		if err != nil {
			return nil, err
		}
		if host, database := connector.Place(address); host == server {
			if database == "" {
				database = connector.Whole
			}
			if on[database] == "" {
				on[database] = s.Name
			}
		}
	}
	if host, database := connector.Place(c.cfg.DatabaseURL); host == server {
		on[database] = ownDatabase
	}
	return on, nil
}

type DatabaseInput struct {
	ServerInput
	Database string   `json:"database"`
	Name     string   `json:"name"`
	Area     string   `json:"area"`
	Purposes []string `json:"purposes"`
}

// AddDatabase puts a database on the map with rules read from its structure. Deletion stays off until a
// person has looked at them.
func (c *Core) AddDatabase(ctx context.Context, actor Actor, in DatabaseInput) (SystemRow, error) {
	var out SystemRow
	if err := required("database", in.Database, 200); err != nil {
		return out, err
	}
	dsn, err := c.serverAddress(ctx, in.ServerInput)
	if err != nil {
		return out, err
	}
	p, err := c.readDatabase(ctx, dsn, in.Database)
	if err != nil {
		return out, err
	}
	to, err := connector.WithDatabase(dsn, in.Database)
	if err != nil {
		return out, invalid("%s", err)
	}
	cfg, err := p.config(to)
	if err != nil {
		return out, err
	}
	kind, err := connector.KindOf(to)
	if err != nil {
		return out, invalid("%s", err)
	}
	saved, err := c.SaveSystem(ctx, actor, "", SystemInput{Name: in.Name, Kind: kind, Area: in.Area, Identity: p.identity,
		DataFields: p.fields, Purposes: in.Purposes, Config: cfg})
	if err != nil {
		return out, err
	}
	if err := c.settleDatabases(ctx, to); err != nil {
		return out, err
	}
	return c.TestSystem(ctx, saved.ID)
}

// settleDatabases closes suggestions for databases that have since been put on the map.
func (c *Core) settleDatabases(ctx context.Context, dsn string) error {
	on, err := c.onServer(ctx, dsn)
	if err != nil {
		return err
	}
	ids, err := c.systemsOn(ctx, dsn)
	if err != nil {
		return err
	}
	for name := range on {
		if _, err := c.db.Exec(ctx, `update map_suggestions set status = 'accepted' where kind = 'database' and status = 'open'
			and field = $1 and system_id = any($2)`, name, ids); err != nil {
			return err
		}
	}
	return nil
}

func (c *Core) systemsOn(ctx context.Context, dsn string) ([]string, error) {
	server, _ := connector.Place(dsn)
	systems, err := many[openSystem](ctx, c.db, openSystemSQL+` and kind = any($1)`, connector.DatabaseKinds())
	var ids []string
	for _, s := range systems {
		address, err := c.addressOf(s)
		if err != nil {
			return nil, err
		}
		if host, _ := connector.Place(address); host == server {
			ids = append(ids, s.ID)
		}
	}
	return ids, err
}

// suggestDatabases flags databases that sit next to a connected one but are not on the map. A new service
// usually starts with one.
func (c *Core) suggestDatabases(ctx context.Context, systems []openSystem) error {
	seen := map[string]bool{}
	var failures []error
	for _, s := range systems {
		if !connector.IsDatabase(s.Kind) {
			continue
		}
		dsn, err := c.addressOf(s)
		if err != nil {
			return err
		}
		server, _ := connector.Place(dsn)
		if seen[server] {
			continue
		}
		names, err := connector.Databases(ctx, dsn, c.connectorOptions(""))
		if err != nil {
			failures = append(failures, err)
			continue
		}
		seen[server] = true
		if err := c.settleDatabases(ctx, dsn); err != nil {
			return err
		}
		on, err := c.onServer(ctx, dsn)
		if err != nil {
			return err
		}
		names = slices.DeleteFunc(names, func(n string) bool { return on[n] != "" || n == connector.Usual })
		ids, err := c.systemsOn(ctx, dsn)
		if err != nil {
			return err
		}
		if _, err := c.db.Exec(ctx, `insert into map_suggestions (system_id, kind, field, reason)
			select $1, 'database', n, 'is on the same server as ' || $2 from unnest($3::text[]) n
			where not exists (select from map_suggestions where kind = 'database' and field = n and system_id = any($4))
			on conflict do nothing`, s.ID, s.Name, names[:min(len(names), maxDatabases)], ids); err != nil {
			return err
		}
	}
	return errors.Join(failures...)
}

// withOwnID fills in the company's own ID for the person when a system needs it and the request has none.
// It asks the systems that hold the ID next to an identifier the request does have.
func (c *Core) withOwnID(ctx context.Context, t taskRow, sys openSystem, s Subject) (Subject, error) {
	if sys.Kind == "manual" || sys.Identity != "external_id" || s.ExternalID != "" {
		return s, nil
	}
	id, from, err := c.findOwnID(ctx, t.ID, s)
	if err != nil || id == "" {
		return s, err
	}
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, err := lockRequest(ctx, tx, t.RequestID)
		if err != nil {
			return err
		}
		var sealed []byte
		if err := tx.QueryRow(ctx, `select subject_enc from requests where id = $1`, r.ID).Scan(&sealed); err != nil || sealed == nil {
			return err
		}
		now, err := c.openSubject(sealed)
		if err != nil {
			return err
		}
		if now.ExternalID != "" {
			s = now
			return nil
		}
		now.ExternalID = id
		s = now.Normalize()
		if _, err := tx.Exec(ctx, `update requests set subject_enc = $2, subject_hashes = $3 where id = $1`, r.ID, c.sealSubject(s), c.subjectHashes(s)); err != nil {
			return err
		}
		return c.record(ctx, tx, System, r.ID, "person.identified", from+" gave this person's ID, so systems that only know the ID can be checked", nil)
	})
	return s, err
}

// findOwnID asks for the ID that the company's other systems know this person by. It returns nothing when no
// system knows it, or when they disagree.
func (c *Core) findOwnID(ctx context.Context, callID string, s Subject) (id, from string, err error) {
	systems, err := many[openSystem](ctx, c.db, openSystemSQL+` and kind = any($1) order by name`, connector.DatabaseKinds())
	if err != nil {
		return "", "", err
	}
	for _, source := range systems {
		conn, err := c.connect(source)
		if err != nil {
			return "", "", err
		}
		knows, ok := conn.(connector.Identifier)
		if !ok {
			continue
		}
		found, err := knows.OwnIDs(ctx, connector.Call{ID: callID, Subject: s})
		if errors.Is(err, connector.ErrUnsupported) {
			continue
		}
		if err != nil {
			return "", "", errors.New(source.Name + " could not be asked for this person's ID: " + err.Error())
		}
		for _, f := range found {
			// Two different IDs could be two people, so a person has to decide.
			if f = strings.TrimSpace(f); f == "" || f == id {
				continue
			} else if id != "" {
				return "", "", nil
			}
			id, from = f, source.Name
		}
	}
	return id, from, nil
}
