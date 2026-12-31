package core

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
)

// held says each kind of content in words.
var held = map[string]string{
	"email": "email addresses", "phone": "phone numbers", "aadhaar": "Aadhaar numbers", "pan": "PANs", "gstin": "GST numbers",
	"card": "card numbers", "iban": "bank accounts (IBAN)", "ip": "IP addresses", "upi": "UPI addresses",
}

type contentPayload struct {
	SystemID string `json:"system_id"`
}

// lookInside notes that someone let Vowtro look at rows, or stopped it, and starts the first look.
func (c *Core) lookInside(ctx context.Context, tx pgx.Tx, actor Actor, s SystemRow, before bool) error {
	if s.LookInside == before {
		return nil
	}
	if !s.LookInside {
		return c.record(ctx, tx, actor, "", "content.off", s.Name+": Vowtro no longer looks at rows", nil)
	}
	if err := c.record(ctx, tx, actor, "", "content.on", s.Name+": Vowtro may look at up to 200 rows of each table once a day, and keeps none of them", nil); err != nil {
		return err
	}
	return enqueue(ctx, tx, jobContent, contentPayload{s.ID}, time.Now())
}

// runLookInside suggests columns whose values are personal data, whatever their name says.
func (c *Core) runLookInside(ctx context.Context, payload json.RawMessage) error {
	var p contentPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	var allowed bool
	if err := c.db.QueryRow(ctx, `select coalesce((select look_inside from systems where id = $1 and archived_at is null), false)`, p.SystemID).Scan(&allowed); err != nil || !allowed {
		return err
	}
	if on, err := c.ModuleOn(ctx, "suggestions"); err != nil || !on {
		return err
	}
	s, err := c.loadSystem(ctx, p.SystemID)
	if err != nil {
		return err
	}
	conn, err := c.connect(s)
	if err != nil {
		return err
	}
	inspector, ok := conn.(connector.Inspector)
	if !ok {
		return nil
	}
	// The job ends after two minutes. A very large database is looked at in part.
	look, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	found, err := inspector.Inspect(look)
	if err != nil && look.Err() == nil {
		return err
	}
	var fields []connector.Field
	if d, ok := conn.(connector.Describer); ok {
		if fields, err = d.Fields(ctx); err != nil {
			return err
		}
	}
	for _, f := range found {
		link := ""
		if i := slices.IndexFunc(fields, func(x connector.Field) bool { return x.Name == f.Field }); i >= 0 {
			link = fields[i].Link
		}
		reason := fmt.Sprintf("holds %s, in %d of %d rows", held[f.Kind], f.Rows, f.Looked)
		if f.Inside {
			reason = fmt.Sprintf("holds text with %s in it, in %d of %d rows", held[f.Kind], f.Rows, f.Looked)
		}
		if _, err := c.db.Exec(ctx, `insert into map_suggestions (system_id, field, reason, link_column)
			select id, $2, $3, $4 from systems where id = $1 and $2 <> all(data_fields)
			on conflict do nothing`, s.ID, f.Field, reason, link); err != nil {
			return err
		}
	}
	_, err = c.db.Exec(ctx, `update systems set looked_inside_at = now() where id = $1`, s.ID)
	return err
}

// goneFromBackups is the date from which a system's own backups cannot bring back someone who is deleted today.
func goneFromBackups(ctx context.Context, tx pgx.Tx, systemID string) (string, error) {
	var days *int
	if err := tx.QueryRow(ctx, `select backup_days from systems where id = $1`, systemID).Scan(&days); err != nil || days == nil {
		return "", err
	}
	return time.Now().UTC().AddDate(0, 0, *days+1).Format("2 January 2006"), nil
}

// longestWatch is how long a request may stay open only to look once more after the backups have expired. Vowtro has to
// keep the person's details until then, so a year of backups is not worth a year of that.
const longestWatch = 100

// checkAfterBackups looks once more when nothing can bring the person back any longer.
func (c *Core) checkAfterBackups(ctx context.Context, tx pgx.Tx, r Request, systems []string) error {
	last := slices.Max(c.cfg.RecheckDelays)
	rows, err := tx.Query(ctx, `select distinct backup_days from systems where id = any($1) and backup_days <= $2 order by 1`, systems, longestWatch)
	if err != nil {
		return err
	}
	days, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return err
	}
	for _, n := range days {
		wait := time.Duration(n+1) * 24 * time.Hour
		if wait <= last {
			continue
		}
		if err := c.addTasks(ctx, tx, r, "recheck", spell(wait), time.Now().Add(wait), `select id from systems where id = any($7) and backup_days = $8`, systems, n); err != nil {
			return err
		}
	}
	return nil
}
