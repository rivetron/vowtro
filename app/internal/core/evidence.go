package core

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type Evidence struct {
	Seq       int64           `json:"seq" db:"seq"`
	At        time.Time       `json:"at" db:"at"`
	RequestID *string         `json:"request_id" db:"request_id"`
	Actor     string          `json:"actor" db:"actor"`
	Type      string          `json:"type" db:"type"`
	Summary   string          `json:"summary" db:"summary"`
	Data      json.RawMessage `json:"data" db:"data"`
	PrevHash  string          `json:"prev_hash" db:"prev_hash"`
	Hash      string          `json:"hash" db:"hash"`
}

const evidenceColumns = `seq, at, request_id::text, actor, type, summary, data, prev_hash, hash`

// Content is what an entry's hash covers.
func (e Evidence) Content() string {
	id := ""
	if e.RequestID != nil {
		id = *e.RequestID
	}
	b, _ := json.Marshal([]string{fmt.Sprint(e.Seq), e.At.UTC().Format(time.RFC3339Nano), id, e.Actor, e.Type, e.Summary, string(e.Data), e.PrevHash})
	return string(b)
}

// record appends to the evidence. Each entry's keyed hash covers the one before it, so an edit,
// removal or reorder shows up in Verify. Never pass a person's identifiers: entries are permanent.
func (c *Core) record(ctx context.Context, tx pgx.Tx, actor Actor, requestID, kind, summary string, data map[string]any) error {
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7361002)`); err != nil {
		return err
	}
	e := Evidence{Actor: actor.Name, Type: kind, Summary: summary, At: time.Now().UTC().Truncate(time.Microsecond)}
	if requestID != "" {
		e.RequestID = &requestID
	}
	if data == nil {
		data = map[string]any{}
	}
	var err error
	if e.Data, err = json.Marshal(data); err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `select seq, hash from evidence order by seq desc limit 1`).Scan(&e.Seq, &e.PrevHash)
	if err != nil && err != pgx.ErrNoRows {
		return err
	}
	e.Seq++
	e.Hash = c.keys.EvidenceHash(e.Seq, e.Content())
	_, err = tx.Exec(ctx, `insert into evidence (seq, at, request_id, actor, type, summary, data, prev_hash, hash)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		e.Seq, e.At, e.RequestID, e.Actor, e.Type, e.Summary, string(e.Data), e.PrevHash, e.Hash)
	// Whoever listens should not hear about being added or removed, because that may be the reason for this entry.
	if err != nil || strings.HasPrefix(kind, "endpoint.") {
		return err
	}
	return c.emit(ctx, tx, evidenceEvent, map[string]any{"entry": e})
}

// logEvidence writes new entries to the server's own log, for companies that collect logs in one place. Entries can
// appear twice after a crash, and never go missing.
func (c *Core) logEvidence(ctx context.Context) (bool, error) {
	busy := false
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var mine bool
		if err := tx.QueryRow(ctx, `select pg_try_advisory_xact_lock(7361004)`).Scan(&mine); err != nil || !mine {
			return err
		}
		// Older entries are in the export. The log begins when it is switched on.
		from, err := readSetting(ctx, tx, "evidence_logged", int64(-1))
		if err != nil {
			return err
		}
		if from < 0 {
			if err := tx.QueryRow(ctx, `select coalesce(max(seq), 0) from evidence`).Scan(&from); err != nil {
				return err
			}
			return putSetting(ctx, tx, "evidence_logged", from)
		}
		entries, err := many[Evidence](ctx, tx, `select `+evidenceColumns+` from evidence where seq > $1 order by seq limit 500`, from)
		if err != nil || len(entries) == 0 {
			return err
		}
		for _, e := range entries {
			c.log.Info("evidence", "entry", e)
		}
		busy = len(entries) == 500
		return putSetting(ctx, tx, "evidence_logged", entries[len(entries)-1].Seq)
	})
	return busy, err
}

func (c *Core) ListEvidence(ctx context.Context, before int64, limit int) ([]Evidence, error) {
	return many[Evidence](ctx, c.db, `select `+evidenceColumns+` from evidence
		where $1 = 0 or seq < $1 order by seq desc limit $2`, before, limit)
}

type Verification struct {
	OK       bool   `json:"ok"`
	Entries  int64  `json:"entries"`
	BrokenAt int64  `json:"broken_at,omitempty"`
	Head     string `json:"head"`
	// Stamped is the newest entry that an outside timestamp covers, and StampProblem what a timestamp contradicts.
	Stamped      int64  `json:"stamped,omitempty"`
	StampProblem string `json:"stamp_problem,omitempty"`
}

func (c *Core) VerifyEvidence(ctx context.Context) (Verification, error) {
	v := Verification{OK: true}
	rows, err := c.db.Query(ctx, `select `+evidenceColumns+` from evidence order by seq`)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		e, err := pgx.RowToStructByName[Evidence](rows)
		if err != nil {
			return v, err
		}
		if e.Seq != v.Entries+1 || e.PrevHash != v.Head || e.Hash != c.keys.EvidenceHash(e.Seq, e.Content()) {
			v.OK, v.BrokenAt = false, v.Entries+1
			return v, nil
		}
		v.Entries, v.Head = e.Seq, e.Hash
	}
	if err := rows.Err(); err != nil {
		return v, err
	}
	if v.Stamped, v.StampProblem, err = c.checkStamps(ctx); v.StampProblem != "" {
		v.OK = false
	}
	return v, err
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	if before, ok := strings.CutSuffix(word, "y"); ok {
		return fmt.Sprintf("%d %sies", n, before)
	}
	return fmt.Sprintf("%d %ss", n, word)
}
