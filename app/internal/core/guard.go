package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/store"
)

// openParts returns nothing when nobody ever counted, which is not the same as counting nothing.
func openParts(raw []byte) ([]connector.Part, error) {
	if raw == nil {
		return nil, nil
	}
	parts := []connector.Part{}
	return parts, json.Unmarshal(raw, &parts)
}

func rowsIn(parts []connector.Part) (n int) {
	for _, p := range parts {
		if p.Action != connector.HandleKeep {
			n += p.Rows
		}
	}
	return n
}

// look finds what a deletion would do, so that a person can approve exactly that.
func (c *Core) look(ctx context.Context, conn connector.Connector, call connector.Call, system string) (result, error) {
	n, err := conn.Find(ctx, call)
	if err != nil {
		return result{}, err
	}
	res := result{status: "done", found: &n, summary: fmt.Sprintf("%s: %s found", system, plural(n, "record")),
		parts: []connector.Part{{Action: connector.HandleDelete, Rows: n}}}
	planner, ok := conn.(connector.Planner)
	if !ok {
		return res, nil
	}
	parts, err := planner.Plan(ctx, call)
	if many := new(connector.PeopleError); errors.As(err, &many) {
		// The deletion will refuse this too. Say so now, while someone is deciding.
		res.detail, res.parts = capital(many.Error())+".", nil
		return res, nil
	}
	res.parts = parts
	return res, err
}

func capital(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// checkApproved compares the count in a system that has no plan by table. The others compare for themselves, in the
// same transaction as the deletion.
func checkApproved(ctx context.Context, conn connector.Connector, call connector.Call) error {
	if _, ok := conn.(connector.Planner); ok || call.Approved == nil {
		return nil
	}
	n, err := conn.Find(ctx, call)
	if errors.Is(err, connector.ErrUnsupported) {
		return nil
	}
	if err != nil {
		return err
	}
	now := []connector.Part{{Action: connector.HandleDelete, Rows: n}}
	if connector.Beyond(call.Approved, now) {
		return &connector.MoreError{Parts: now}
	}
	return nil
}

// approvedParts copies what each look found to the deletions that follow from it.
func approvedParts(ctx context.Context, tx pgx.Tx, r Request) error {
	_, err := tx.Exec(ctx, `update tasks d set approved = p.parts from tasks p
		where d.request_id = $1 and d.round = $2 and d.action = 'delete' and d.status = 'pending'
			and p.request_id = $1 and p.round = $2 and p.action = 'preview' and p.system_id = d.system_id`, r.ID, r.Round)
	return err
}

// stopTask ends a deletion that would have gone beyond its approval. Trying again by itself would not help.
func (c *Core) stopTask(ctx context.Context, t taskRow, more *connector.MoreError) error {
	var over []string
	for _, p := range more.Parts {
		if p.Action == connector.HandleKeep || p.Rows == 0 || !connector.Beyond(t.approved, []connector.Part{p}) {
			continue
		}
		before := 0
		for _, a := range t.approved {
			if a.Table == p.Table && a.Action == p.Action {
				before += a.Rows
			}
		}
		where := p.Table
		if where == "" {
			where = "Records"
		}
		over = append(over, fmt.Sprintf("%s (%d approved, %d now)", where, before, p.Rows))
	}
	parts, err := json.Marshal(more.Parts)
	if err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := lockRequest(ctx, tx, t.RequestID); err != nil {
			return err
		}
		message := "There is more to delete than was approved, so nothing was changed: " + strings.Join(over, ", ")
		tag, err := tx.Exec(ctx, `update tasks set status = 'failed', error = $2, parts = $3, finished_at = now() where id = $1 and status = 'pending'`, t.ID, message, parts)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if err := c.record(ctx, tx, System, t.RequestID, "deletion.stopped", t.System+": stopped before anything was deleted, because there is more than was approved",
			map[string]any{"task": t.ID, "approved": t.approved, "found": more.Parts}); err != nil {
			return err
		}
		if err := c.track(ctx, tx, "deletion_stopped", nil); err != nil {
			return err
		}
		if err := c.notifyStep(ctx, tx, "task.failed", t.RequestID, t.System); err != nil {
			return err
		}
		return c.advance(ctx, tx, t.RequestID)
	})
}

// ApproveMore lets a deletion go on that stopped because there was more than somebody approved. rows is the total that
// they saw, so that they cannot approve a number that changed in the meantime.
func (c *Core) ApproveMore(ctx context.Context, actor Actor, id string, rows int) error {
	t, err := c.loadTask(ctx, id)
	if err != nil {
		return known(err, "")
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := lockRequest(ctx, tx, t.RequestID); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRow(ctx, `select parts from tasks where id = $1 and action = 'delete' and status = 'failed'`, id).Scan(&raw); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return conflict("this step is not waiting for a new approval")
			}
			return err
		}
		parts, err := openParts(raw)
		if err != nil {
			return err
		}
		if parts == nil || rowsIn(parts) != rows {
			return conflict("the numbers have changed; reload the page and look again")
		}
		if _, err := tx.Exec(ctx, `update tasks set approved = parts, parts = null, status = 'pending', error = '', finished_at = null, run_at = now() where id = $1`, id); err != nil {
			return err
		}
		if err := c.record(ctx, tx, actor, t.RequestID, "deletion.approved_more", fmt.Sprintf("%s: %s approved %s after the deletion had stopped", t.System, actor.Name, plural(rows, "record")),
			map[string]any{"task": id, "approved": parts}); err != nil {
			return err
		}
		return enqueue(ctx, tx, jobTask, taskPayload{id}, time.Now())
	})
}

// Pause holds back every deletion that has not begun.
type Pause struct {
	Reason string    `json:"reason"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
}

// errPaused puts a deletion back in the queue until someone lets it go on.
var errPaused = errors.New("deletions are paused")

const pauseKey = "deletions_paused"

// Paused returns nothing while deletions run.
func (c *Core) Paused(ctx context.Context) (*Pause, error) { return paused(ctx, c.db) }

func paused(ctx context.Context, db store.DB) (*Pause, error) {
	return readSetting[*Pause](ctx, db, pauseKey, nil)
}

func (c *Core) PauseDeletions(ctx context.Context, actor Actor, reason string) error {
	reason = strings.TrimSpace(reason)
	if err := required("why deletions stop", reason, 500); err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		b, err := json.Marshal(Pause{Reason: reason, By: actor.Name, At: time.Now().UTC()})
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `insert into settings (key, value) values ($1, $2) on conflict do nothing`, pauseKey, b)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return conflict("deletions are already paused")
		}
		return c.record(ctx, tx, actor, "", "deletions.paused", actor.Name+" paused every deletion", map[string]any{"reason": reason})
	})
}

func (c *Core) ResumeDeletions(ctx context.Context, actor Actor) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `delete from settings where key = $1`, pauseKey)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return conflict("deletions are not paused")
		}
		return c.record(ctx, tx, actor, "", "deletions.resumed", actor.Name+" let deletions go on", nil)
	})
}

// startDeleting marks the moment from which a deletion can no longer be cancelled. It says no while deletions are paused.
func (c *Core) startDeleting(ctx context.Context, taskID string) (bool, error) {
	tag, err := c.db.Exec(ctx, `update tasks set started_at = coalesce(started_at, now())
		where id = $1 and status = 'pending' and not exists (select from settings where key = $2)`, taskID, pauseKey)
	if err != nil || tag.RowsAffected() > 0 {
		return tag.RowsAffected() > 0, err
	}
	if p, err := c.Paused(ctx); err != nil || p != nil {
		return false, errors.Join(err, errPaused)
	}
	return false, nil
}

// tablesOf names the tables a deletion changes. Whoever reads the evidence needs them next to the total.
func tablesOf(parts []connector.Part) []connector.Part {
	return slices.DeleteFunc(slices.Clone(parts), func(p connector.Part) bool { return p.Table == "" })
}
