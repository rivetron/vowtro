package core

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/crypt"
)

// startPayload tells one system about a yes.
type startPayload struct {
	// ID stays the same across retries, so the system can ignore repeats.
	ID       string   `json:"id"`
	SystemID string   `json:"system_id"`
	Subject  []byte   `json:"subject"`
	Purposes []string `json:"purposes"`
}

// tellYes queues a message to every system that uses data for what the person agreed to.
func (c *Core) tellYes(ctx context.Context, tx pgx.Tx, s Subject, purposes []string) error {
	rows, err := tx.Query(ctx, `select s.id::text, array_agg(p.key order by p.key) from systems s join system_purposes sp on sp.system_id = s.id
		join purposes p on p.id = sp.purpose_id where s.archived_at is null and p.key = any($1) group by s.id`, purposes)
	if err != nil {
		return err
	}
	var starts []startPayload
	for rows.Next() {
		p := startPayload{ID: crypt.Token("start_"), Subject: c.sealSubject(s)}
		if err := rows.Scan(&p.SystemID, &p.Purposes); err != nil {
			return err
		}
		starts = append(starts, p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range starts {
		if err := enqueue(ctx, tx, jobStart, p, time.Now()); err != nil {
			return err
		}
	}
	return nil
}

// agreedStill leaves out purposes that the person has taken back since.
func (c *Core) agreedStill(ctx context.Context, s Subject, purposes []string) ([]string, error) {
	var out []string
	err := c.db.QueryRow(ctx, `select coalesce(array_agg(distinct p.key), '{}') from consents c join purposes p on p.id = c.purpose_id
		where c.subject_hashes && $1 and p.key = any($2) and c.withdrawn_at is null`, c.subjectHashes(s), purposes).Scan(&out)
	return out, err
}

func (c *Core) runStart(ctx context.Context, payload json.RawMessage) error {
	var p startPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	s, err := c.openSubject(p.Subject)
	if err != nil {
		return err
	}
	if p.Purposes, err = c.agreedStill(ctx, s, p.Purposes); err != nil || len(p.Purposes) == 0 {
		return err
	}
	sys, err := c.loadSystem(ctx, p.SystemID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	what, err := c.start(ctx, sys, p, s)
	if err != nil {
		if errors.Is(err, connector.ErrPending) {
			return err
		}
		return errors.New(scrub(err.Error(), s))
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		return c.record(ctx, tx, System, "", what.kind, sys.Name+": "+what.text+" ("+mask(s)+")", map[string]any{"system": sys.ID, "purposes": p.Purposes})
	})
}

// told is how telling a system about a yes went.
type told struct{ kind, text string }

func (c *Core) start(ctx context.Context, sys openSystem, p startPayload, s Subject) (told, error) {
	byHand := func(why string) (told, error) { return told{"use.start_by_hand", why}, nil }
	if !connector.GetsEverything(sys.Kind) && sys.Kind != "manual" {
		// These have one switch for everything they do. It stays off while the person says no to a part of it.
		var no bool
		if err := c.db.QueryRow(ctx, `select exists (select from system_purposes sp where sp.system_id = $2 and `+saidNo("sp.purpose_id")+`)`,
			c.subjectHashes(s), sys.ID).Scan(&no); err != nil {
			return told{}, err
		}
		if no {
			return told{"use.left_off", "left as it was, because the person said no to another use it has"}, nil
		}
	}
	if sys.Kind != "manual" && sys.Identity == "external_id" && s.ExternalID == "" {
		id, _, err := c.findOwnID(ctx, p.ID, s)
		if err != nil {
			return told{}, err
		}
		s.ExternalID = id
	}
	if !connector.GetsEverything(sys.Kind) && sys.Kind != "manual" && s.Get(sys.Identity) == "" {
		return byHand("could not look the person up, so tell it about the yes by hand")
	}
	conn, err := c.connect(sys)
	if err == nil {
		err = conn.Start(ctx, connector.Call{ID: p.ID, Subject: s, Purposes: p.Purposes})
	}
	switch {
	case errors.Is(err, connector.ErrUnsupported):
		return byHand("cannot be told about a yes, so do it by hand")
	case errors.Is(err, connector.ErrUnknown):
		return told{"use.start_unknown", "does not know the person yet, so there was nothing to change"}, nil
	case err != nil:
		return told{}, err
	}
	// The person may have changed their mind while this ran. Then the stop came first and has to come again.
	still, err := c.agreedStill(ctx, s, p.Purposes)
	if err != nil {
		return told{}, err
	}
	if len(still) == len(p.Purposes) {
		return told{"use.started", "told about the yes"}, nil
	}
	return told{"use.stopped", "use stopped again, because the person took it back"}, conn.Stop(ctx, connector.Call{ID: p.ID + "-back", Subject: s, Purposes: p.Purposes})
}

func (c *Core) failStart(ctx context.Context, payload json.RawMessage, cause error) error {
	var p startPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	s, err := c.openSubject(p.Subject)
	if err != nil {
		return err
	}
	sys, err := c.loadSystem(ctx, p.SystemID)
	if err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if err := c.record(ctx, tx, System, "", "use.start_failed", sys.Name+": could not be told that "+mask(s)+" agreed",
			map[string]any{"system": sys.ID, "purposes": p.Purposes, "error": scrub(cause.Error(), s)}); err != nil {
			return err
		}
		return c.email(ctx, tx, sys.Name+" could not be told that someone agreed", "/evidence")
	})
}
