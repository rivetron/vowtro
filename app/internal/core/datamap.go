package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/crypt"
	"github.com/rivetron/vowtro/internal/store"
)

type Purpose struct {
	ID          string `json:"id" db:"id"`
	Key         string `json:"key" db:"key"`
	Name        string `json:"name" db:"name"`
	Description string `json:"description" db:"description"`
	// The rest is for the GDPR records. BasisNote explains the legal basis, such as which law or which interest.
	LegalBasis string `json:"legal_basis" db:"legal_basis"`
	BasisNote  string `json:"basis_note" db:"basis_note"`
	// People says whose data it is, such as customers.
	People string `json:"people" db:"people"`
	// Assessment says whether the risky uses were assessed first (a DPIA), and where that is written down.
	Assessment     string `json:"assessment" db:"assessment"`
	AssessmentNote string `json:"assessment_note" db:"assessment_note"`
}

const purposeColumns = `id::text, key, name, description, legal_basis, basis_note, people, assessment, assessment_note`

var slug = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

func (c *Core) ListPurposes(ctx context.Context) ([]Purpose, error) {
	return many[Purpose](ctx, c.db, `select `+purposeColumns+` from purposes order by name`)
}

func (c *Core) SavePurpose(ctx context.Context, actor Actor, p Purpose) (Purpose, error) {
	var out Purpose
	if !slug.MatchString(p.Key) {
		return out, invalid("the key may use lowercase letters, numbers, - and _")
	}
	if err := required("name", p.Name, 100); err != nil {
		return out, err
	}
	for _, text := range []string{p.BasisNote, p.People, p.AssessmentNote} {
		if len(text) > 1000 {
			return out, invalid("one of the answers is too long")
		}
	}
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) (err error) {
		out, err = one[Purpose](ctx, tx, `insert into purposes (key, name, description, legal_basis, basis_note, people, assessment, assessment_note)
			values ($1, $2, $3, $4, $5, $6, $7, $8)
			on conflict (key) do update set name = excluded.name, description = excluded.description, legal_basis = excluded.legal_basis,
				basis_note = excluded.basis_note, people = excluded.people, assessment = excluded.assessment, assessment_note = excluded.assessment_note
			returning `+purposeColumns, p.Key, p.Name, p.Description, p.LegalBasis, p.BasisNote, p.People, p.Assessment, p.AssessmentNote)
		if err != nil {
			return known(err, "")
		}
		return c.record(ctx, tx, actor, "", "purpose.saved", "Purpose "+out.Name+" saved",
			map[string]any{"legal_basis": out.LegalBasis, "assessment": out.Assessment})
	})
	return out, err
}

type SystemRow struct {
	ID   string `json:"id" db:"id"`
	Name string `json:"name" db:"name"`
	Kind string `json:"kind" db:"kind"`
	// Product and Form are the kind's name and which settings it has. See connector.Kind.
	Product     string   `json:"product" db:"-"`
	Form        string   `json:"form" db:"-"`
	Description string   `json:"description" db:"description"`
	Identity    string   `json:"identity" db:"identity"`
	DataFields  []string `json:"data_fields" db:"data_fields"`
	Retention   string   `json:"retention" db:"retention"`
	HoldReason  string   `json:"hold_reason" db:"hold_reason"`
	// AllowDelete is off where people delete by hand. Vowtro then only looks, before and after.
	AllowDelete bool   `json:"allow_delete" db:"allow_delete"`
	Health      string `json:"health" db:"health"`
	HealthError string `json:"health_error" db:"health_error"`
	// Advice are statements that would make it faster to search.
	Advice []string `json:"advice" db:"advice"`
	// Cautions are what the database does by itself when Vowtro deletes there, such as taking other rows along.
	Cautions  []string   `json:"cautions" db:"cautions"`
	CheckedAt *time.Time `json:"checked_at" db:"checked_at"`
	Purposes  []string   `json:"purposes" db:"purposes"`
	LinksTo   []string   `json:"links_to" db:"links_to"`
	// Area is the service, team or kind of tool the system belongs to.
	Area string `json:"area" db:"area"`
	// DescribedAt is when Vowtro last read the system's column names.
	DescribedAt *time.Time `json:"described_at" db:"described_at"`
	// BackupDays is how long a deleted person can still come back from the system's own backups. It is nil if unknown.
	BackupDays *int `json:"backup_days" db:"backup_days"`
	// LookInside lets Vowtro look at a few rows of each table once a day. It keeps none of them.
	LookInside     bool       `json:"look_inside" db:"look_inside"`
	LookedInsideAt *time.Time `json:"looked_inside_at" db:"looked_inside_at"`
	// Working counts steps that are due now, and Watching the checks still to come.
	Working  int `json:"working" db:"working"`
	Watching int `json:"watching" db:"watching"`
	// Server and Database say where a database lives, and GivesID whether it can tell the other
	// systems the company's own ID for a person.
	Server   string `json:"server" db:"-"`
	Database string `json:"database" db:"-"`
	GivesID  bool   `json:"gives_id" db:"-"`
	// Fields says what a deletion does to each of DataFields. Only databases have it.
	Fields []FieldRule `json:"fields" db:"-"`
}

const systemColumns = `s.id::text, s.name, s.kind, s.description, s.identity, s.data_fields, s.retention, s.hold_reason,
	s.allow_delete, s.health, s.health_error, s.advice, s.cautions, s.checked_at, s.area, s.described_at, s.backup_days, s.look_inside, s.looked_inside_at,
	(select count(*) from tasks t where t.system_id = s.id and t.status = 'pending' and t.run_at <= now())::int as working,
	(select count(*) from tasks t where t.system_id = s.id and t.status = 'pending' and t.run_at > now())::int as watching,
	array(select p.key from system_purposes sp join purposes p on p.id = sp.purpose_id where sp.system_id = s.id order by p.key) as purposes,
	array(select l.to_id::text from system_links l join systems t on t.id = l.to_id and t.archived_at is null where l.from_id = s.id) as links_to`

func (c *Core) ListSystems(ctx context.Context) ([]SystemRow, error) {
	list, err := many[SystemRow](ctx, c.db, `select `+systemColumns+` from systems s where archived_at is null order by s.name`)
	if err != nil {
		return nil, err
	}
	return list, c.withFields(ctx, c.db, list)
}

func (c *Core) getSystem(ctx context.Context, db store.DB, id string) (SystemRow, error) {
	s, err := one[SystemRow](ctx, db, `select `+systemColumns+` from systems s where s.id = $1`, id)
	if err != nil {
		return s, err
	}
	list := []SystemRow{s}
	err = c.withFields(ctx, db, list)
	return list[0], err
}

type SystemInput struct {
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	Description string          `json:"description"`
	Identity    string          `json:"identity"`
	DataFields  []string        `json:"data_fields"`
	Retention   string          `json:"retention"`
	HoldReason  string          `json:"hold_reason"`
	AllowDelete bool            `json:"allow_delete"`
	Purposes    []string        `json:"purposes"`
	LinksTo     []string        `json:"links_to"`
	Area        string          `json:"area"`
	BackupDays  *int            `json:"backup_days"`
	LookInside  bool            `json:"look_inside"`
	Config      json.RawMessage `json:"config"`
}

// hidden stands in for a stored secret when settings are shown for editing.
const hidden = "••••••••"

func secretsOf(kind string, cfg map[string]any, each func(m map[string]any, key string)) {
	k, _ := connector.FindKind(kind)
	switch k.Form {
	case "tables", "keys", "series":
		each(cfg, "dsn")
	case "topics":
		each(cfg, "dsn")
		each(cfg, "secret")
	case "webhook":
		each(cfg, "secret")
	case "http":
		if headers, ok := cfg["headers"].(map[string]any); ok {
			for k := range headers {
				each(headers, k)
			}
		}
	}
}

func hostOf(cfg map[string]any) string {
	for _, key := range []string{"url", "base_url"} {
		if s, ok := cfg[key].(string); ok {
			if u, err := url.Parse(s); err == nil {
				return u.Scheme + "://" + u.Host
			}
		}
	}
	return ""
}

// mergeConfig puts stored secrets back where the caller left them hidden. If the address changed, they
// must be typed again, so a stored secret cannot be redirected to a new host.
func mergeConfig(kind string, next, stored json.RawMessage) (json.RawMessage, error) {
	var n, old map[string]any
	if err := json.Unmarshal(next, &n); err != nil {
		return nil, invalid("the connection settings are not valid JSON")
	}
	if stored != nil {
		if err := json.Unmarshal(stored, &old); err != nil {
			return nil, err
		}
	}
	kept := map[string]string{}
	secretsOf(kind, old, func(m map[string]any, key string) { kept[key], _ = m[key].(string) })
	var missing, used bool
	secretsOf(kind, n, func(m map[string]any, key string) {
		if m[key] == hidden {
			used = true
			m[key] = kept[key]
			missing = missing || kept[key] == ""
		}
	})
	if missing || used && hostOf(n) != hostOf(old) {
		return nil, invalid("enter the credentials again")
	}
	return json.Marshal(n)
}

func (c *Core) openConfig(sealed []byte) (json.RawMessage, error) {
	if sealed == nil {
		return nil, nil
	}
	return c.keys.Open("system-config", sealed)
}

// SystemConfig returns connection settings with their secrets hidden.
func (c *Core) SystemConfig(ctx context.Context, id string) (map[string]any, error) {
	var kind string
	var sealed []byte
	if err := c.db.QueryRow(ctx, `select kind, config_enc from systems where id = $1 and archived_at is null`, id).Scan(&kind, &sealed); err != nil {
		return nil, known(err, "")
	}
	raw, err := c.openConfig(sealed)
	if err != nil || raw == nil {
		return map[string]any{}, err
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	secretsOf(kind, cfg, func(m map[string]any, key string) { m[key] = hidden })
	return cfg, nil
}

// SaveSystem adds a system when id is empty, or updates it.
func (c *Core) SaveSystem(ctx context.Context, actor Actor, id string, in SystemInput) (SystemRow, error) {
	var out SystemRow
	if err := required("name", in.Name, 100); err != nil {
		return out, err
	}
	if _, ok := connector.FindKind(in.Kind); !ok {
		return out, invalid("there is no kind of system called %q; GET /kinds lists them", in.Kind)
	}
	if !slices.Contains(identities, in.Identity) {
		return out, invalid("identity must be email, phone or external_id")
	}
	if len(in.Area) > 60 {
		return out, invalid("the service or team is too long")
	}
	if in.BackupDays != nil && (*in.BackupDays < 1 || *in.BackupDays > 3650) {
		return out, invalid("backups can be kept for 1 to 3650 days")
	}
	if in.LookInside && !connector.CanLookInside(in.Kind) {
		return out, invalid("Vowtro cannot look at the rows of this kind of system")
	}
	in.Area = strings.TrimSpace(in.Area)
	if in.DataFields == nil {
		in.DataFields = []string{}
	}
	looked := false
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var sealed []byte
		if id != "" {
			var kind, identity string
			var deleted bool
			if err := tx.QueryRow(ctx, `select kind, identity, config_enc, look_inside, exists (select from suppressions where system_id = $1)
				from systems where id = $1 and archived_at is null for update`, id).Scan(&kind, &identity, &sealed, &looked, &deleted); err != nil {
				return known(err, "")
			}
			if identity != in.Identity && deleted {
				return conflict("people were already deleted from this system using their %s, so restore checks depend on it; add a new system instead", identity)
			}
			if kind != in.Kind && kind != "manual" {
				return invalid("the kind cannot change; add a new system instead")
			}
		}
		if in.Kind != "manual" && (len(in.Config) > 0 || sealed == nil) {
			if len(in.Config) == 0 {
				return invalid("connection settings are required")
			}
			stored, err := c.openConfig(sealed)
			if err != nil {
				return err
			}
			cfg, err := mergeConfig(in.Kind, in.Config, stored)
			if err != nil {
				return err
			}
			if _, err := connector.Open(in.Kind, cfg, c.connectorOptions(in.Identity)); err != nil {
				return invalid("%s", err)
			}
			sealed = c.keys.Seal("system-config", cfg)
		}

		var err error
		if id == "" {
			matchKey := c.keys.Seal("match-key", []byte(crypt.Token("mk_")))
			err = tx.QueryRow(ctx, `insert into systems (name, kind, description, identity, data_fields, retention, hold_reason, allow_delete, config_enc, match_key_enc, area, backup_days, look_inside)
				values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) returning id::text`,
				in.Name, in.Kind, in.Description, in.Identity, in.DataFields, in.Retention, in.HoldReason, in.AllowDelete, sealed, matchKey, in.Area, in.BackupDays, in.LookInside).Scan(&id)
		} else {
			_, err = tx.Exec(ctx, `update systems set name = $2, description = $3, identity = $4, data_fields = $5, retention = $6,
				hold_reason = $7, allow_delete = $8, config_enc = $9, area = $10, kind = $11, backup_days = $12, look_inside = $13,
				health = 'unknown', health_error = '', cautions = '{}' where id = $1`,
				id, in.Name, in.Description, in.Identity, in.DataFields, in.Retention, in.HoldReason, in.AllowDelete, sealed, in.Area, in.Kind, in.BackupDays, in.LookInside)
		}
		if err != nil {
			return known(err, "")
		}
		if err := replaceLinks(ctx, tx, id, in); err != nil {
			return err
		}
		if out, err = c.getSystem(ctx, tx, id); err != nil {
			return err
		}
		if err := c.lookInside(ctx, tx, actor, out, looked); err != nil {
			return err
		}
		if err := c.track(ctx, tx, "system_saved", map[string]any{"kind": in.Kind}); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "system.saved", "System "+in.Name+" saved",
			map[string]any{"allow_delete": in.AllowDelete, "hold_reason": in.HoldReason, "purposes": in.Purposes, "backup_days": in.BackupDays})
	})
	return out, err
}

func replaceLinks(ctx context.Context, tx pgx.Tx, id string, in SystemInput) error {
	if _, err := tx.Exec(ctx, `delete from system_purposes where system_id = $1`, id); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `insert into system_purposes select $1, id from purposes where key = any($2)`, id, in.Purposes)
	if err != nil {
		return err
	}
	if int(tag.RowsAffected()) != len(in.Purposes) {
		return invalid("one of the purposes does not exist")
	}
	if _, err := tx.Exec(ctx, `delete from system_links where from_id = $1`, id); err != nil {
		return err
	}
	for _, to := range in.LinksTo {
		if _, err := tx.Exec(ctx, `insert into system_links (from_id, to_id) values ($1, $2)`, id, to); err != nil {
			return known(err, "a link is listed twice")
		}
	}
	return nil
}

// ArchiveSystem hides a system but keeps its history in past requests.
func (c *Core) ArchiveSystem(ctx context.Context, actor Actor, id string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var open bool
		if err := tx.QueryRow(ctx, `select exists (select from tasks where system_id = $1 and status in ('pending', 'failed', 'needs_person'))`, id).Scan(&open); err != nil {
			return known(err, "")
		}
		if open {
			return conflict("open requests still use this system")
		}
		var name string
		// Credentials are not needed any more, so they are not kept.
		err := tx.QueryRow(ctx, `update systems set archived_at = now(), config_enc = null where id = $1 and archived_at is null returning name`, id).Scan(&name)
		if err != nil {
			return known(err, "")
		}
		if _, err := tx.Exec(ctx, `delete from map_suggestions where system_id = $1`, id); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "system.removed", "System "+name+" removed", nil)
	})
}

func (c *Core) connectorOptions(identity string) connector.Options {
	return connector.Options{Identity: identity, AllowPrivateNetworks: c.cfg.AllowPrivateNetworks,
		Bridge: connector.Bridge{URL: c.cfg.BridgeURL, Token: c.cfg.BridgeToken}, SecretsDir: c.cfg.SecretsDir}
}

type openSystem struct {
	ID          string `db:"id"`
	Name        string `db:"name"`
	Kind        string `db:"kind"`
	Identity    string `db:"identity"`
	ConfigEnc   []byte `db:"config_enc"`
	MatchKeyEnc []byte `db:"match_key_enc"`
	AllowDelete bool   `db:"allow_delete"`
	Health      string `db:"health"`
}

const openSystemSQL = `select id::text, name, kind, identity, config_enc, match_key_enc, allow_delete, health from systems where archived_at is null`

func (c *Core) connect(s openSystem) (connector.Connector, error) {
	cfg, err := c.openConfig(s.ConfigEnc)
	if err != nil {
		return nil, err
	}
	return c.connectWith(s, cfg)
}

func (c *Core) connectWith(s openSystem, cfg json.RawMessage) (connector.Connector, error) {
	opts := c.connectorOptions(s.Identity)
	opts.LookOnly = !s.AllowDelete
	return connector.Open(s.Kind, cfg, opts)
}

func (c *Core) loadSystem(ctx context.Context, id string) (openSystem, error) {
	s, err := one[openSystem](ctx, c.db, openSystemSQL+` and id = $1`, id)
	return s, known(err, "")
}

// MatchKey lets a customer's webhook compare deleted people without learning who they were.
func (c *Core) MatchKey(ctx context.Context, id string) (string, error) {
	s, err := c.loadSystem(ctx, id)
	if err != nil {
		return "", err
	}
	key, err := c.keys.Open("match-key", s.MatchKeyEnc)
	return string(key), err
}

func (c *Core) TestSystem(ctx context.Context, id string) (SystemRow, error) {
	var out SystemRow
	s, err := c.loadSystem(ctx, id)
	if err != nil {
		return out, err
	}
	if s.Kind == "manual" {
		return out, invalid("a manual system has no connection to test")
	}
	if _, err := c.checkSystem(ctx, s); err != nil {
		return out, err
	}
	return c.getSystem(ctx, c.db, id)
}

// checkTime is how long one system may take to answer the hourly check. A full round has to fit in one job.
const checkTime = 20 * time.Second

func (c *Core) checkSystem(ctx context.Context, s openSystem) (health string, err error) {
	message, advice, cautions := "", []string{}, []string{}
	look, cancel := context.WithTimeout(ctx, checkTime)
	defer cancel()
	conn, err := c.connect(s)
	if err == nil {
		err = conn.Test(look)
	}
	if err != nil {
		health, message = "failing", scrub(err.Error(), Subject{})
	} else {
		health = "ok"
		if a, ok := conn.(connector.Adviser); ok {
			// The system works. Not every product can say how it searches, and that is no reason to worry anyone.
			if found, err := a.Advice(look); err == nil && found != nil {
				advice = found
			}
		}
		if a, ok := conn.(connector.Cautioner); ok && s.AllowDelete {
			if found, err := a.Cautions(look); err == nil && found != nil {
				cautions = found
			}
		}
	}
	_, err = c.db.Exec(ctx, `update systems set health = $2, health_error = $3, advice = $4, cautions = $5, checked_at = now() where id = $1`, s.ID, health, message, advice, cautions)
	return health, err
}

// checkSystems looks at every connected system, several at once, and tells the team when one stops working or works again.
// What does not fit in this job goes into the next one.
func (c *Core) checkSystems(ctx context.Context, payload json.RawMessage) error {
	var p struct {
		Before time.Time `json:"before"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	if p.Before.IsZero() {
		// The database's clock also writes checked_at, and may differ from ours.
		if err := c.db.QueryRow(ctx, `select now()`).Scan(&p.Before); err != nil {
			return err
		}
	}
	systems, err := many[openSystem](ctx, c.db, openSystemSQL+` and kind <> 'manual' and (checked_at is null or checked_at < $1) order by checked_at nulls first`, p.Before)
	if err != nil {
		return err
	}
	// The group's own context ends with it, and there is more to do afterwards.
	group, each := errgroup.WithContext(ctx)
	group.SetLimit(8)
	end, _ := ctx.Deadline()
	for _, s := range systems {
		// Go waits here until one of the eight is done.
		group.Go(func() error {
			if !end.IsZero() && time.Until(end) < checkTime+10*time.Second {
				return nil
			}
			health, err := c.checkSystem(each, s)
			if err != nil || health == s.Health || health == "ok" && s.Health == "unknown" {
				return err
			}
			return c.tellHealth(each, s, health)
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	var left bool
	if err := c.db.QueryRow(ctx, `select exists (select from systems where archived_at is null and kind <> 'manual' and (checked_at is null or checked_at < $1))`, p.Before).Scan(&left); err != nil || !left {
		return err
	}
	return enqueue(ctx, c.db, jobHealth, p, time.Now())
}

func (c *Core) tellHealth(ctx context.Context, s openSystem, health string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		data := map[string]any{"system_id": s.ID, "system": s.Name}
		if health == "ok" {
			if err := c.record(ctx, tx, System, "", "system.working", s.Name+" works again", nil); err != nil {
				return err
			}
			return c.emit(ctx, tx, "system.working", data)
		}
		if err := c.record(ctx, tx, System, "", "system.failing", s.Name+" cannot be reached or used", nil); err != nil {
			return err
		}
		return c.announce(ctx, tx, "system.failing", s.Name+" cannot be reached, so requests about it will fail", "/map?system="+s.ID, data)
	})
}

// personalKind is a sort of personal data, recognised by the name of its column.
type personalKind struct {
	words  *regexp.Regexp
	reason string
	// kind picks how a privacy notice names it: the word draft_email, and so on.
	kind string
}

var personal = []personalKind{
	{regexp.MustCompile(`e_?mail`), "looks like an email address", "email"},
	{regexp.MustCompile(`phone|mobile|whatsapp|msisdn`), "looks like a phone number", "phone"},
	{regexp.MustCompile(`aadhaar|aadhar|(^|_)pan(_|$)|passport|voter|driving_?licen|gstin`), "looks like a government ID", "id"},
	{regexp.MustCompile(`(^|_)(first|last|full|middle|sur|father|mother)_?name|card_?holder|recipient`), "looks like a person's name", "name"},
	{regexp.MustCompile(`(^|_)dob(_|$)|birth|gender|religion|caste|marital`), "looks like a personal detail", "personal"},
	{regexp.MustCompile(`(^|_)ip(_|$)|ip_?addr|device_id|user_agent`), "looks like a device identifier", "device"},
	{regexp.MustCompile(`address|pin_?code|zip_?code|postcode|latitude|longitude`), "looks like a location", "address"},
	{regexp.MustCompile(`account_?(no|num)|ifsc|(^|_)upi|(^|_)vpa(_|$)|card_?(no|num)|salary`), "looks like financial data", "payment"},
	{regexp.MustCompile(`diagnos|blood|medical|prescription|disabilit`), "looks like health data", "health"},
}

func looksPersonal(column string) *personalKind {
	column = strings.ToLower(column)
	for i := range personal {
		if personal[i].words.MatchString(column) {
			return &personal[i]
		}
	}
	return nil
}

func (c *Core) suggestFields(ctx context.Context, _ json.RawMessage) error {
	on, err := c.ModuleOn(ctx, "suggestions")
	if err != nil || !on {
		return err
	}
	systems, err := many[openSystem](ctx, c.db, openSystemSQL+` and kind <> 'manual' order by created_at`)
	if err != nil {
		return err
	}
	var failures []error
	for _, s := range systems {
		if err := c.suggestFor(ctx, s); err != nil {
			failures = append(failures, err)
		}
	}
	// Looking inside takes longer than reading names, so each system gets its own job.
	if _, err := c.db.Exec(ctx, `insert into jobs (kind, payload, run_at) select $1, jsonb_build_object('system_id', id), now() from systems
		where look_inside and archived_at is null`, jobContent); err != nil {
		failures = append(failures, err)
	}
	return errors.Join(append(failures, c.suggestDatabases(ctx, systems))...)
}

func (c *Core) suggestFor(ctx context.Context, s openSystem) error {
	conn, err := c.connect(s)
	if err != nil {
		return err
	}
	d, ok := conn.(connector.Describer)
	if !ok {
		return nil
	}
	fields, err := d.Fields(ctx)
	if err != nil {
		return err
	}
	for _, field := range fields {
		p := looksPersonal(field.Name[strings.LastIndex(field.Name, ".")+1:])
		if p == nil {
			continue
		}
		if _, err := c.db.Exec(ctx, `insert into map_suggestions (system_id, field, reason, link_column)
			select id, $2, $3, $4 from systems where id = $1 and $2 <> all(data_fields)
			on conflict do nothing`, s.ID, field.Name, p.reason, field.Link); err != nil {
			return err
		}
	}
	_, err = c.db.Exec(ctx, `update systems set described_at = now() where id = $1`, s.ID)
	return err
}

// ScanNow looks for new fields without waiting for the daily check.
func (c *Core) ScanNow(ctx context.Context) error {
	return enqueue(ctx, c.db, jobSuggest, struct{}{}, time.Now())
}
