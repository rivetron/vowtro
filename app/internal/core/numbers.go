package core

import (
	"context"
	"time"
)

// Number is one measurement for a monitoring system. None of them says anything about a person.
type Number struct {
	Name  string  `db:"name"`
	Label string  `db:"label"`
	Value float64 `db:"value"`
}

// Numbers says how this installation is doing. The names are explained in internal/metrics.
func (c *Core) Numbers(ctx context.Context) ([]Number, error) {
	out, err := many[Number](ctx, c.db, `
		select 'requests' as name, status as label, count(*)::float8 as value from requests group by status
		union all select 'requests_overdue', '', count(*)::float8 from requests where status not in ('completed', 'closed', 'monitoring') and due_at < now()
		union all select 'steps_failed', '', count(*)::float8 from tasks t join requests r on r.id = t.request_id where t.status = 'failed' and r.closed_at is null
		union all select 'steps_by_hand', '', count(*)::float8 from tasks t join requests r on r.id = t.request_id where t.status = 'needs_person' and r.closed_at is null
		union all select 'data_returned', '', count(*)::float8 from evidence where type = 'data.returned'
		union all select 'systems', health, count(*)::float8 from systems where archived_at is null group by health
		union all select 'jobs_waiting', '', count(*)::float8 from jobs where status = 'queued' and run_at <= now()
		union all select 'jobs_failed', kind, count(*)::float8 from jobs where status = 'failed' group by kind
		union all select 'evidence_entries', '', coalesce(max(seq), 0)::float8 from evidence
		union all select 'evidence_stamped', '', extract(epoch from max(at))::float8 from evidence_stamps having max(at) is not null`)
	if err != nil {
		return nil, err
	}
	waits, err := c.WorkWaits(ctx)
	if err != nil {
		return nil, err
	}
	out = append(out, Number{Name: "work_waits", Value: waits.Seconds()})
	held, err := c.Paused(ctx)
	if err != nil {
		return nil, err
	}
	isPaused := Number{Name: "deletions_paused"}
	if held != nil {
		isPaused.Value = 1
	}
	out = append(out, isPaused)
	backup, err := c.LastBackup(ctx)
	if err != nil || backup == nil {
		return out, err
	}
	ok := Number{Name: "backup_ok"}
	if backup.Error == "" {
		ok.Value = 1
	}
	return append(out, ok, Number{Name: "backup_success", Value: float64(unixOf(backup.Success))}), nil
}

func unixOf(t *time.Time) int64 {
	if t == nil {
		return 0
	}
	return t.Unix()
}
