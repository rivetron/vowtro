package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/store"
)

type job struct {
	ID        int64           `db:"id"`
	Kind      string          `db:"kind"`
	Payload   json.RawMessage `db:"payload"`
	Attempts  int             `db:"attempts"`
	LockToken string          `db:"lock_token"`
	CreatedAt time.Time       `db:"created_at"`
}

const (
	jobTask       = "task"
	jobEvent      = "event"
	jobEmail      = "email"
	jobRestore    = "restore_check"
	jobHealth     = "check_systems"
	jobSuggest    = "suggest_fields"
	jobDue        = "due_alerts"
	jobUsage      = "send_usage"
	jobCleanup    = "cleanup"
	jobControls   = "check_controls"
	jobMail       = "mail"
	jobAsk        = "ask"
	jobStart      = "start"
	jobWhatsApp   = "whatsapp"
	jobStamp      = "stamp"
	jobContent    = "look_inside"
	lease         = 3 * time.Minute
	jobTimeout    = 2 * time.Minute
	pendingLimit  = 48 * time.Hour
	pauseCheck    = 5 * time.Second
	keepJobs      = "14 days"
	keepUsageDays = "180 days"
)

type handler struct {
	run func(context.Context, json.RawMessage) error
	// failed runs once when every attempt is used up.
	failed func(context.Context, json.RawMessage, error) error
	// private jobs hold a person's details, so they are wiped once they are over.
	private bool
}

func (c *Core) handlers() map[string]handler {
	return map[string]handler{
		jobTask:     {run: c.runTask, failed: c.failTask},
		jobRestore:  {run: c.runRestoreCheck, failed: c.failRestoreCheck},
		jobEvent:    {run: c.sendEvent, failed: c.failEvent},
		jobEmail:    {run: c.sendEmail},
		jobHealth:   {run: c.checkSystems},
		jobSuggest:  {run: c.suggestFields},
		jobDue:      {run: c.alertDue},
		jobUsage:    {run: c.sendUsage},
		jobCleanup:  {run: c.cleanup},
		jobControls: {run: c.checkControls},
		jobStamp:    {run: c.stampDaily},
		jobContent:  {run: c.runLookInside},
		jobMail:     {run: c.sendMail, failed: c.failMail, private: true},
		jobAsk:      {run: c.runAsk, failed: c.failAsk},
		jobStart:    {run: c.runStart, failed: c.failStart, private: true},
		jobWhatsApp: {run: c.runWhatsApp, failed: c.failWhatsApp},
	}
}

func (c *Core) schedule() map[string]time.Duration {
	return map[string]time.Duration{
		jobHealth:   time.Hour,
		jobSuggest:  24 * time.Hour,
		jobDue:      time.Hour,
		jobUsage:    c.cfg.AnalyticsInterval,
		jobCleanup:  24 * time.Hour,
		jobControls: 24 * time.Hour,
		jobStamp:    24 * time.Hour,
	}
}

func enqueue(ctx context.Context, db store.DB, kind string, payload any, at time.Time) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `insert into jobs (kind, payload, run_at) values ($1, $2, $3)`, kind, b, at)
	return err
}

// Work runs jobs until ctx ends, then lets the current ones finish.
func (c *Core) Work(ctx context.Context) error {
	for kind := range c.schedule() {
		if _, err := c.db.Exec(ctx, `insert into schedules (kind) values ($1) on conflict do nothing`, kind); err != nil {
			return err
		}
	}
	handlers := c.handlers()
	var wg sync.WaitGroup
	wg.Go(func() {
		c.every(ctx, func(ctx context.Context) (bool, error) { return false, c.enqueueDue(ctx) })
	})
	if c.cfg.EvidenceLog {
		wg.Go(func() { c.every(ctx, c.logEvidence) })
	}
	for range c.cfg.Workers {
		wg.Go(func() {
			c.every(ctx, func(ctx context.Context) (bool, error) { return c.runNext(ctx, handlers) })
		})
	}
	wg.Wait()
	return nil
}

// every calls fn repeatedly, resting only when fn found nothing to do.
func (c *Core) every(ctx context.Context, fn func(context.Context) (bool, error)) {
	for ctx.Err() == nil {
		busy, err := fn(ctx)
		if err != nil && ctx.Err() == nil {
			c.log.Error("worker", "error", err)
		}
		if busy && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(c.cfg.PollInterval):
		}
	}
}

// workLate is how long work that is due may wait before something must be wrong.
const workLate = 10 * time.Minute

// WorkWaits returns how long work has been waiting, and nothing while that is normal. It is how a web app notices that
// the worker next to it has stopped.
func (c *Core) WorkWaits(ctx context.Context) (time.Duration, error) {
	var seconds float64
	err := c.db.QueryRow(ctx, `select coalesce(extract(epoch from now() - least(
		(select min(greatest(run_at, coalesce(locked_until, run_at))) from jobs where status = 'queued'),
		(select min(next_run_at) from schedules))), 0)::float8`).Scan(&seconds)
	if late := time.Duration(seconds) * time.Second; late > workLate {
		return late, err
	}
	return 0, err
}

// enqueueDue moves each schedule forward in the same transaction as its job, so several workers
// cannot run one period twice.
func (c *Core) enqueueDue(ctx context.Context) error {
	for kind, every := range c.schedule() {
		err := c.tx(ctx, func(c *Core, tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `update schedules set next_run_at = now() + $2 where kind = $1 and next_run_at <= now()`, kind, every)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			return enqueue(ctx, tx, kind, struct{}{}, time.Now())
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *Core) runNext(ctx context.Context, handlers map[string]handler) (bool, error) {
	j, err := one[job](ctx, c.db, `
		update jobs set attempts = attempts + 1, locked_until = now() + $1, lock_token = gen_random_uuid()
		where id = (
			select id from jobs
			where status = 'queued' and run_at <= now() and (locked_until is null or locked_until < now())
			order by run_at for update skip locked limit 1)
		returning id, kind, payload, attempts, lock_token::text, created_at`, lease)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	// A shutdown must not cut a deletion off halfway.
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), jobTimeout)
	defer cancel()
	h, known := handlers[j.Kind]
	if known {
		err = safely(func() error { return h.run(runCtx, j.Payload) })
	} else {
		err = fmt.Errorf("unknown job kind %q", j.Kind)
	}

	doneCtx, cancelDone := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancelDone()
	finish := func(sql string, args ...any) error {
		_, err := c.db.Exec(doneCtx, sql+` where id = $1 and lock_token = $2`, append([]any{j.ID, j.LockToken}, args...)...)
		return err
	}
	over := `update jobs set payload = case when $3 then '{}' else payload end, finished_at = now(), `
	switch {
	case err == nil:
		return true, finish(over+`status = 'done', last_error = ''`, h.private)
	case errors.Is(err, errPaused):
		// Waiting for a person says nothing about the system, so the time it gets to finish starts again.
		return true, finish(`update jobs set attempts = attempts - 1, locked_until = null, created_at = now(), run_at = now() + $3`, pauseCheck)
	case errors.Is(err, connector.ErrPending) && time.Since(j.CreatedAt) < pendingLimit:
		return true, finish(`update jobs set attempts = attempts - 1, locked_until = null, run_at = now() + $3`, 6*c.cfg.RetryBase)
	case j.Attempts < c.cfg.MaxAttempts && known && !errors.Is(err, connector.ErrUnsupported):
		wait := c.cfg.RetryBase * time.Duration(1<<(j.Attempts-1))
		return true, finish(`update jobs set locked_until = null, run_at = now() + $3, last_error = $4`, wait, err.Error())
	}
	c.log.Warn("job failed", "job", j.ID, "kind", j.Kind, "attempts", j.Attempts)
	if known && h.failed != nil {
		if ferr := h.failed(doneCtx, j.Payload, err); ferr != nil {
			return true, ferr
		}
	}
	return true, finish(over+`status = 'failed', last_error = $4`, h.private, err.Error())
}

func safely(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
		}
	}()
	return fn()
}

func (c *Core) cleanup(ctx context.Context, _ json.RawMessage) error {
	for _, sql := range []string{
		`delete from sessions where expires_at < now()`,
		`delete from tries where resets_at < now()`,
		`delete from jobs where status <> 'queued' and finished_at < now() - interval '` + keepJobs + `'`,
		`delete from whatsapp_messages where at < now() - interval '` + keepJobs + `'`,
		`delete from usage_events where at < now() - interval '` + keepUsageDays + `'`,
	} {
		if _, err := c.db.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return c.dropFiles(ctx)
}
