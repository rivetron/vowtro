package core

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
)

type Vendor struct {
	ID         string  `json:"id" db:"id"`
	Name       string  `json:"name" db:"name"`
	Website    string  `json:"website" db:"website"`
	DataShared string  `json:"data_shared" db:"data_shared"`
	Purpose    string  `json:"purpose" db:"purpose"`
	Contract   string  `json:"contract" db:"contract"`
	RenewsOn   *string `json:"renews_on" db:"renews_on"`
	// Country is where it handles the data, as a two-letter code. Safeguard is what protects the data
	// outside the European Economic Area. Purposes are the keys of the purposes it works for.
	Country   string   `json:"country" db:"country"`
	Safeguard string   `json:"safeguard" db:"safeguard"`
	Purposes  []string `json:"purposes" db:"purposes"`
}

const vendorColumns = `id::text, name, website, data_shared, purpose, contract, renews_on::text, country, safeguard, purposes`

func (c *Core) ListVendors(ctx context.Context) ([]Vendor, error) {
	return many[Vendor](ctx, c.db, `select `+vendorColumns+` from vendors order by name`)
}

func (c *Core) SaveVendor(ctx context.Context, actor Actor, v Vendor) (Vendor, error) {
	var out Vendor
	if err := required("name", v.Name, 200); err != nil {
		return out, err
	}
	if v.Website != "" && connector.CheckURL(v.Website) != nil {
		return out, invalid("the website must be a full web address")
	}
	if v.Country != "" && countryName(v.Country) == "" {
		return out, invalid("the country must be a two-letter code, such as DE")
	}
	if v.RenewsOn != nil && *v.RenewsOn == "" {
		v.RenewsOn = nil
	}
	if v.Purposes == nil {
		v.Purposes = []string{}
	}
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) (err error) {
		if _, err := purposeIDs(ctx, tx, v.Purposes); err != nil {
			return err
		}
		args := []any{v.Name, v.Website, v.DataShared, v.Purpose, v.Contract, v.RenewsOn, v.Country, v.Safeguard, v.Purposes}
		if v.ID == "" {
			out, err = one[Vendor](ctx, tx, `insert into vendors (name, website, data_shared, purpose, contract, renews_on, country, safeguard, purposes)
				values ($1, $2, $3, $4, $5, $6::text::date, $7, $8, $9) returning `+vendorColumns, args...)
		} else {
			out, err = one[Vendor](ctx, tx, `update vendors set name = $1, website = $2, data_shared = $3, purpose = $4, contract = $5, renews_on = $6::text::date,
				country = $7, safeguard = $8, purposes = $9 where id = $10 returning `+vendorColumns, append(args, v.ID)...)
		}
		if err != nil {
			return known(err, "")
		}
		return c.record(ctx, tx, actor, "", "vendor.saved", "Vendor "+out.Name+" saved",
			map[string]any{"contract": out.Contract, "country": out.Country, "safeguard": out.Safeguard})
	})
	return out, err
}

func (c *Core) RemoveVendor(ctx context.Context, actor Actor, id string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(ctx, `delete from vendors where id = $1 returning name`, id).Scan(&name); err != nil {
			return known(err, "")
		}
		return c.record(ctx, tx, actor, "", "vendor.removed", "Vendor "+name+" removed", nil)
	})
}

type Rule struct {
	Attribute string   `json:"attribute"`
	Op        string   `json:"op"`
	Values    []string `json:"values"`
}

type Flag struct {
	ID          string `json:"id" db:"id"`
	Key         string `json:"key" db:"key"`
	Description string `json:"description" db:"description"`
	Enabled     bool   `json:"enabled" db:"enabled"`
	Rollout     int    `json:"rollout" db:"rollout"`
	Rules       []Rule `json:"rules" db:"rules"`
}

const flagColumns = `id::text, key, description, enabled, rollout, rules`

func (c *Core) ListFlags(ctx context.Context) ([]Flag, error) {
	return many[Flag](ctx, c.db, `select `+flagColumns+` from flags order by key`)
}

func (c *Core) SaveFlag(ctx context.Context, actor Actor, f Flag) (Flag, error) {
	var out Flag
	if !slug.MatchString(f.Key) {
		return out, invalid("the key may use lowercase letters, numbers, - and _")
	}
	if f.Rollout < 0 || f.Rollout > 100 {
		return out, invalid("rollout must be between 0 and 100")
	}
	if f.Rules == nil {
		f.Rules = []Rule{}
	}
	for _, r := range f.Rules {
		if r.Attribute == "" || r.Op != "is" && r.Op != "is_not" || len(r.Values) == 0 {
			return out, invalid("each rule needs an attribute, is or is_not, and at least one value")
		}
	}
	rules, err := json.Marshal(f.Rules)
	if err != nil {
		return out, err
	}
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) (err error) {
		out, err = one[Flag](ctx, tx, `insert into flags (key, description, enabled, rollout, rules) values ($1, $2, $3, $4, $5)
			on conflict (key) do update set description = excluded.description, enabled = excluded.enabled,
				rollout = excluded.rollout, rules = excluded.rules, updated_at = now() returning `+flagColumns,
			f.Key, f.Description, f.Enabled, f.Rollout, rules)
		if err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "flag.saved", "Feature flag "+out.Key+" saved", map[string]any{"enabled": out.Enabled, "rollout": out.Rollout})
	})
	return out, err
}

func (c *Core) RemoveFlag(ctx context.Context, actor Actor, id string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var key string
		if err := tx.QueryRow(ctx, `delete from flags where id = $1 returning key`, id).Scan(&key); err != nil {
			return known(err, "")
		}
		return c.record(ctx, tx, actor, "", "flag.removed", "Feature flag "+key+" removed", nil)
	})
}

// On decides a flag for one user of the customer's product. The same user always gets the same answer.
func (f Flag) On(userID string, attributes map[string]string) bool {
	if !f.Enabled {
		return false
	}
	for _, r := range f.Rules {
		if slices.Contains(r.Values, attributes[r.Attribute]) != (r.Op == "is") {
			return false
		}
	}
	h := sha256.Sum256([]byte(f.Key + ":" + userID))
	return int(binary.BigEndian.Uint32(h[:4])%100) < f.Rollout
}

// EvaluateFlags answers for every flag. The user ID and attributes are not stored.
func (c *Core) EvaluateFlags(ctx context.Context, userID string, attributes map[string]string) (map[string]bool, error) {
	if userID == "" {
		return nil, invalid("user_id is required")
	}
	flags, err := c.ListFlags(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, f := range flags {
		out[f.Key] = f.On(userID, attributes)
	}
	return out, nil
}

type UsageEvent struct {
	ID    string          `json:"id" db:"id"`
	At    time.Time       `json:"at" db:"at"`
	Name  string          `json:"name" db:"name"`
	Props json.RawMessage `json:"props" db:"props"`
	// Instance is filled in when events are sent.
	Instance string `json:"instance" db:"-"`
}

// track saves a usage event when the usage module is on. Props must never hold personal data.
func (c *Core) track(ctx context.Context, tx pgx.Tx, name string, props map[string]any) error {
	if props == nil {
		props = map[string]any{}
	}
	b, err := json.Marshal(props)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into usage_events (name, props) select $1, $2
		where (select value ->> 'usage' from settings where key = 'modules') = 'true'`, name, b)
	return err
}

// Pages that may be counted. The fixed list keeps record IDs and search text out of analytics.
var pages = []string{"overview", "requests", "request", "consent", "map", "vendors", "incidents", "evidence", "flags", "settings", "cookies", "notice", "languages", "records", "controls"}

func (c *Core) TrackPage(ctx context.Context, page string) error {
	if !slices.Contains(pages, page) {
		return invalid("unknown page")
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error { return c.track(ctx, tx, "page_viewed", map[string]any{"page": page}) })
}

const usageBatch = 5000

// sendUsage fixes each batch's contents and ID before sending, so a retry sends the same batch.
func (c *Core) sendUsage(ctx context.Context, _ json.RawMessage) error {
	if c.sink == nil {
		return nil
	}
	instance, err := c.InstanceID(ctx)
	if err != nil {
		return err
	}
	for {
		var batch *string
		if err := c.db.QueryRow(ctx, `select min(batch_id::text) from usage_events where sent_at is null and batch_id is not null`).Scan(&batch); err != nil {
			return err
		}
		if batch == nil {
			tag, err := c.db.Exec(ctx, `with b as (select gen_random_uuid() as id)
				update usage_events set batch_id = b.id from b where usage_events.id in
					(select id from usage_events where sent_at is null and batch_id is null order by at limit $1 for update skip locked)`, usageBatch)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return nil
			}
			continue
		}
		events, err := many[UsageEvent](ctx, c.db, `select id::text, at, name, props from usage_events where batch_id = $1 order by at, id`, *batch)
		if err != nil {
			return err
		}
		for i := range events {
			events[i].Instance = instance
		}
		if err := c.sink.Send(ctx, *batch, events); err != nil {
			return fmt.Errorf("sending usage: %w", err)
		}
		if _, err := c.db.Exec(ctx, `update usage_events set sent_at = now() where batch_id = $1`, *batch); err != nil {
			return err
		}
	}
}

type UsageCount struct {
	Day   string `json:"day" db:"day"`
	Name  string `json:"name" db:"name"`
	Count int    `json:"count" db:"count"`
}

type UsageSummary struct {
	Sink   string       `json:"sink"`
	Unsent int          `json:"unsent"`
	Counts []UsageCount `json:"counts"`
}

func (c *Core) Usage(ctx context.Context) (UsageSummary, error) {
	s := UsageSummary{Sink: c.cfg.AnalyticsSink}
	var err error
	if s.Counts, err = many[UsageCount](ctx, c.db, `select to_char(date_trunc('day', at), 'YYYY-MM-DD') as day, name, count(*)::int as count
		from usage_events where at > now() - interval '30 days' group by 1, 2 order by 1 desc, 3 desc`); err != nil {
		return s, err
	}
	return s, c.db.QueryRow(ctx, `select count(*) from usage_events where sent_at is null`).Scan(&s.Unsent)
}

type Overview struct {
	NeedsIdentity int `json:"needs_identity" db:"needs_identity"`
	NeedsApproval int `json:"needs_approval" db:"needs_approval"`
	NeedsAnswer   int `json:"needs_answer" db:"needs_answer"`
	NeedsHelp     int `json:"needs_help" db:"needs_help"`
	Watching      int `json:"watching" db:"watching"`
	Overdue       int `json:"overdue" db:"overdue"`
	Done30        int `json:"done_30_days" db:"done_30"`
	Systems       int `json:"systems" db:"systems"`
	Failing       int `json:"systems_failing" db:"failing"`
	Suggestions   int `json:"suggestions" db:"suggestions"`
	NewDatabases  int `json:"databases_not_on_map" db:"new_databases"`
	Unlinked      int `json:"systems_without_purpose" db:"unlinked"`
	// Waiting counts requests that need a person, once each. The four "needs" counts can overlap.
	Waiting       int  `json:"requests_waiting" db:"waiting"`
	OpenIncidents int  `json:"incidents_open" db:"open_incidents"`
	NoContract    int  `json:"vendors_without_contract" db:"no_contract"`
	NoticeChanged bool `json:"notice_outdated" db:"-"`
	// NoEmail means that no mail server is set, so nobody hears about anything.
	NoEmail bool `json:"no_email" db:"-"`
	// WorkWaits is for how many minutes due work has been waiting, once that is too long.
	WorkWaits int `json:"work_waits_minutes" db:"-"`
	// Paused is there while someone holds back every deletion.
	Paused *Pause `json:"deletions_paused" db:"-"`
	// Backup is there where a backup container runs.
	Backup *Backup `json:"backup" db:"-"`
	// Purposes and Requests say how far someone who is new here has come.
	Purposes int `json:"purposes" db:"purposes"`
	Requests int `json:"requests" db:"requests"`
	// RecordGaps counts what the GDPR records still miss, and ControlsOpen the controls that need a person.
	RecordGaps   int `json:"record_gaps" db:"-"`
	ControlsOpen int `json:"controls_open" db:"-"`
	// Uncovered counts fields on the map that no deletion rule reaches.
	Uncovered int `json:"fields_not_covered" db:"-"`
}

func (c *Core) GetOverview(ctx context.Context) (Overview, error) {
	o, err := one[Overview](ctx, c.db, `select
		count(*) filter (where status = 'received')::int as needs_identity,
		count(*) filter (where status = 'awaiting_approval')::int as needs_approval,
		count(*) filter (where status = 'in_review')::int as needs_answer,
		(select count(distinct request_id) from tasks where status in ('failed', 'needs_person') and action <> 'preview')::int as needs_help,
		count(*) filter (where status = 'monitoring')::int as watching,
		count(*) filter (where status not in ('completed', 'closed', 'monitoring') and due_at < now())::int as overdue,
		count(*) filter (where status = 'completed' and closed_at > now() - interval '30 days')::int as done_30,
		(select count(*) from systems where archived_at is null)::int as systems,
		(select count(*) from purposes)::int as purposes,
		count(*)::int as requests,
		(select count(*) from systems where archived_at is null and health = 'failing')::int as failing,
		(select count(*) from map_suggestions where status = 'open' and kind = 'field')::int as suggestions,
		(select count(*) from map_suggestions where status = 'open' and kind = 'database')::int as new_databases,
		(select count(*) from systems s where archived_at is null and not exists (select from system_purposes where system_id = s.id))::int as unlinked,
		count(*) filter (where status in ('received', 'awaiting_approval', 'in_review') or exists (
			select from tasks t where t.request_id = r.id and t.status in ('failed', 'needs_person') and t.action <> 'preview'))::int as waiting,
		(select count(*) from incidents where resolved_at is null)::int as open_incidents,
		(select count(*) from vendors where contract = 'missing')::int as no_contract
		from requests r`)
	if err != nil {
		return o, err
	}
	o.NoEmail = c.cfg.SMTPAddr == ""
	waits, err := c.WorkWaits(ctx)
	if err != nil {
		return o, err
	}
	o.WorkWaits = int(waits.Minutes())
	if o.Paused, err = c.Paused(ctx); err != nil {
		return o, err
	}
	if o.Backup, err = c.LastBackup(ctx); err != nil {
		return o, err
	}
	rules, err := c.fieldRules(ctx, c.db, nil, false)
	if err != nil {
		return o, err
	}
	for _, r := range rules {
		o.Uncovered += len(r.uncovered())
	}
	if on, err := c.ModuleOn(ctx, "notice"); err != nil {
		return o, err
	} else if on {
		notice, err := c.GetNotice(ctx)
		if err != nil {
			return o, err
		}
		o.NoticeChanged = notice.Outdated
	}
	if on, err := c.ModuleOn(ctx, "gdpr"); err != nil {
		return o, err
	} else if on {
		records, err := c.GetRecords(ctx)
		if err != nil {
			return o, err
		}
		o.RecordGaps = len(records.Gaps)
	}
	if on, err := c.ModuleOn(ctx, "soc2"); err != nil {
		return o, err
	} else if on {
		controls, err := c.ListControls(ctx)
		if err != nil {
			return o, err
		}
		o.ControlsOpen = controls.Open
	}
	return o, nil
}

// Day is how many requests came in and ended on one day.
type Day struct {
	Day      string `json:"day" db:"day"`
	Opened   int    `json:"opened" db:"opened"`
	Finished int    `json:"finished" db:"finished"`
}

// Daily covers the last 30 days, including quiet ones. Offset is the reader's clock in minutes ahead
// of UTC, so that a day starts at their midnight.
func (c *Core) Daily(ctx context.Context, offset int) ([]Day, error) {
	if offset < -14*60 || offset > 14*60 {
		return nil, invalid("the time offset must be within 14 hours")
	}
	return many[Day](ctx, c.db, `with clock as (select make_interval(mins => $1) as ahead),
		opened as (select ((created_at at time zone 'UTC') + ahead)::date as day, count(*)::int as n from requests, clock group by 1),
		finished as (select ((closed_at at time zone 'UTC') + ahead)::date as day, count(*)::int as n from requests, clock where closed_at is not null group by 1)
		select to_char(d, 'YYYY-MM-DD') as day, coalesce(opened.n, 0) as opened, coalesce(finished.n, 0) as finished
		from clock, generate_series(((now() at time zone 'UTC') + ahead)::date - 29, ((now() at time zone 'UTC') + ahead)::date, interval '1 day') d
		left join opened on opened.day = d::date left join finished on finished.day = d::date order by d`, offset)
}
