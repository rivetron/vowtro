package core

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Journal is what a restored backup must not forget: who was deleted, who took a consent back, and which requests there
// were. It is written every few minutes, and has keyed hashes instead of names and addresses.
type Journal struct {
	At      time.Time `json:"at"`
	Install string    `json:"install"`
	// Seq and Head are the newest entry of the evidence.
	Seq       int64            `json:"seq"`
	Head      string           `json:"head"`
	Deleted   []journalDeleted `json:"deleted"`
	Withdrawn []journalConsent `json:"withdrawn"`
	Refused   []journalRefusal `json:"refused"`
	Requests  []JournalRequest `json:"requests"`
}

type journalDeleted struct {
	System  string    `json:"system" db:"system_id"`
	Hash    []byte    `json:"hash" db:"match_hash"`
	Request *string   `json:"request" db:"request_id"`
	At      time.Time `json:"at" db:"created_at"`
}

type journalConsent struct {
	ID string    `json:"id" db:"id"`
	At time.Time `json:"at" db:"withdrawn_at"`
}

type journalRefusal struct {
	ID      string    `json:"id" db:"id"`
	Hashes  [][]byte  `json:"hashes" db:"subject_hashes"`
	Purpose string    `json:"purpose" db:"purpose_id"`
	Channel string    `json:"channel" db:"channel"`
	At      time.Time `json:"at" db:"at"`
}

type JournalRequest struct {
	ID       string     `json:"id" db:"id"`
	Ref      string     `json:"ref" db:"ref"`
	Kind     string     `json:"kind" db:"kind"`
	Received time.Time  `json:"received" db:"created_at"`
	Ended    *time.Time `json:"ended" db:"closed_at"`
}

const (
	journalLabel = "journal"
	appliedKey   = "journal_applied"
)

// ReadJournal collects what happened since a time, all at one moment.
func (c *Core) ReadJournal(ctx context.Context, since time.Time) (Journal, error) {
	j := Journal{At: time.Now().UTC(), Install: c.keys.Install()}
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) (err error) {
		if _, err = tx.Exec(ctx, `set transaction isolation level repeatable read, read only`); err != nil {
			return err
		}
		if j.Seq, j.Head, err = head(ctx, tx); err != nil {
			return err
		}
		if j.Deleted, err = many[journalDeleted](ctx, tx, `select system_id::text, match_hash, request_id::text, created_at from suppressions where created_at > $1 order by created_at`, since); err != nil {
			return err
		}
		if j.Withdrawn, err = many[journalConsent](ctx, tx, `select id::text, withdrawn_at from consents where withdrawn_at > $1 order by withdrawn_at`, since); err != nil {
			return err
		}
		if j.Refused, err = many[journalRefusal](ctx, tx, `select id::text, subject_hashes, purpose_id::text, channel, at from refusals where at > $1 order by at`, since); err != nil {
			return err
		}
		j.Requests, err = many[JournalRequest](ctx, tx, `select id::text, ref, kind, created_at, closed_at from requests where created_at > $1 or closed_at > $1 order by ref`, since)
		return err
	})
	return j, err
}

func head(ctx context.Context, tx pgx.Tx) (seq int64, hash string, err error) {
	if err = tx.QueryRow(ctx, `select seq, hash from evidence order by seq desc limit 1`).Scan(&seq, &hash); err == pgx.ErrNoRows {
		err = nil
	}
	return seq, hash, err
}

// SealJournal and OpenJournal keep it readable only for whoever has the secret key.
func (c *Core) SealJournal(j Journal) ([]byte, error) {
	b, err := json.Marshal(j)
	return c.keys.Seal(journalLabel, b), err
}

func (c *Core) OpenJournal(sealed []byte) (j Journal, err error) {
	b, err := c.keys.Open(journalLabel, sealed)
	if err != nil {
		return j, invalid("this journal is damaged, or was made with another VOWTRO_SECRET_KEY")
	}
	return j, json.Unmarshal(b, &j)
}

// Follows says whether the database goes on from where a journal ends. After a restore it does not, until the journal
// has been applied.
func (c *Core) Follows(ctx context.Context, j Journal) (bool, error) {
	var there bool
	if err := c.db.QueryRow(ctx, `select $1 = 0 or exists (select from evidence where seq = $1 and hash = $2)`, j.Seq, j.Head).Scan(&there); err != nil || there {
		return there, err
	}
	applied, err := getSetting(ctx, c, appliedKey, "")
	return applied == j.Head, err
}

// Applied is what a journal brought back, and what nobody can.
type Applied struct {
	Deleted   int64 `json:"deleted"`
	Withdrawn int64 `json:"withdrawn"`
	Refused   int64 `json:"refused"`
	// Missing requests came in after the backup. Reopened ones ended after it, so they are open again here.
	Missing  []JournalRequest `json:"missing"`
	Reopened []JournalRequest `json:"reopened"`
	// Lost is how many entries of the evidence came after the backup.
	Lost int64 `json:"lost"`
}

// ApplyJournal is for right after a restore, before the app starts again.
func (c *Core) ApplyJournal(ctx context.Context, j Journal) (out Applied, err error) {
	if j.Install != c.keys.Install() {
		return out, invalid("this journal belongs to another installation")
	}
	if ok, err := c.Follows(ctx, j); err != nil {
		return out, err
	} else if ok {
		return out, conflict("nothing is missing: this database already has everything in the journal of %s", j.At.UTC().Format("2 January 2006 15:04"))
	}
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		// This lock is the one of record, which comes last.
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7361002)`); err != nil {
			return err
		}
		seq, _, err := head(ctx, tx)
		if err != nil {
			return err
		}
		out.Lost = max(j.Seq-seq, 0)
		run := func(count *int64, sql string, args ...any) error {
			tag, err := tx.Exec(ctx, sql, args...)
			*count += tag.RowsAffected()
			return err
		}
		for _, d := range j.Deleted {
			// A system that was added after the backup is gone with everything about it.
			if err := run(&out.Deleted, `insert into suppressions (system_id, match_hash, request_id, created_at)
				select id, $2, (select id from requests where id = $3), $4 from systems where id = $1 on conflict do nothing`, d.System, d.Hash, d.Request, d.At); err != nil {
				return err
			}
		}
		for _, w := range j.Withdrawn {
			if err := run(&out.Withdrawn, `update consents set withdrawn_at = $2 where id = $1 and withdrawn_at is null`, w.ID, w.At); err != nil {
				return err
			}
		}
		for _, r := range j.Refused {
			if err := run(&out.Refused, `insert into refusals (id, subject_hashes, purpose_id, channel, at)
				select $1, $2, id, $4, $5 from purposes where id = $3 on conflict do nothing`, r.ID, r.Hashes, r.Purpose, r.Channel, r.At); err != nil {
				return err
			}
		}
		out.Missing, out.Reopened = []JournalRequest{}, []JournalRequest{}
		last := 0
		for _, r := range j.Requests {
			var open bool
			switch err := tx.QueryRow(ctx, `select closed_at is null from requests where id = $1`, r.ID).Scan(&open); {
			case err == pgx.ErrNoRows:
				out.Missing = append(out.Missing, r)
			case err != nil:
				return err
			case open && r.Ended != nil:
				out.Reopened = append(out.Reopened, r)
			}
			var number int
			if _, err := fmt.Sscanf(r.Ref, "VTO-%d", &number); err == nil {
				last = max(last, number)
			}
		}
		// People outside already have these numbers, so nobody else may get one.
		if _, err := tx.Exec(ctx, `select setval('request_ref_seq', $1) from request_ref_seq where last_value < $1`, last); err != nil {
			return err
		}
		if err := putSetting(ctx, tx, appliedKey, j.Head); err != nil {
			return err
		}
		return c.record(ctx, tx, System, "", "backup.restored", fmt.Sprintf("A backup was restored. The journal brought back %s and %s, and %s missing",
			plural(int(out.Deleted), "deletion"), plural(int(out.Withdrawn+out.Refused), "withdrawn consent"), areMissing(len(out.Missing))),
			map[string]any{"journal": j.At, "result": out, "last_entry_before": map[string]any{"seq": j.Seq, "hash": j.Head}})
	})
	return out, err
}

func areMissing(n int) string {
	if n == 1 {
		return "1 request is"
	}
	return fmt.Sprintf("%d requests are", n)
}

// SaveBackup keeps how the last backup went, and says so once when they stop working.
func (c *Core) SaveBackup(ctx context.Context, b Backup) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		before, err := readSetting[*Backup](ctx, tx, backupKey, nil)
		if err != nil {
			return err
		}
		if b.Success == nil && before != nil {
			b.Success = before.Success
		}
		if err := putSetting(ctx, tx, backupKey, b); err != nil {
			return err
		}
		if b.Error == "" || before != nil && before.Error != "" {
			return nil
		}
		return c.emit(ctx, tx, "backup.failed", map[string]any{"at": b.At, "error": b.Error})
	})
}

// refs lists the references, for a message.
func refs(all []JournalRequest) []string {
	out := []string{}
	for _, r := range all {
		out = append(out, r.Ref)
	}
	slices.Sort(out)
	return out
}

// Say puts the result in words for whoever restores.
func (a Applied) Say() string {
	s := fmt.Sprintf("Brought back: %s, %s and %s.\n", plural(int(a.Deleted), "deletion"), plural(int(a.Withdrawn), "withdrawn consent"), plural(int(a.Refused), "refusal"))
	if a.Lost > 0 {
		s += fmt.Sprintf("Lost: the newest %s of the evidence.\n", plural(int(a.Lost), "entry"))
	}
	if len(a.Missing) > 0 {
		s += "These requests came in after the backup and are missing. Ask the people again, or enter them by hand:\n"
		for _, r := range a.Missing {
			state := "was still open"
			if r.Ended != nil {
				state = "had ended"
			}
			s += fmt.Sprintf("  %s  %s, received %s, %s\n", r.Ref, r.Kind, r.Received.UTC().Format("2 January 2006 15:04"), state)
		}
	}
	if len(a.Reopened) > 0 {
		s += fmt.Sprintf("These had ended after the backup and are open again: %v\n", refs(a.Reopened))
	}
	return s
}
