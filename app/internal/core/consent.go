package core

import (
	"context"
	"encoding/hex"
	"time"

	"github.com/jackc/pgx/v5"
)

type Consent struct {
	ID            string     `json:"id" db:"id"`
	Person        string     `json:"person" db:"subject_label"`
	Purpose       string     `json:"purpose" db:"purpose"`
	PurposeName   string     `json:"purpose_name" db:"purpose_name"`
	NoticeVersion string     `json:"notice_version" db:"notice_version"`
	Source        string     `json:"source" db:"source"`
	GrantedAt     time.Time  `json:"granted_at" db:"granted_at"`
	WithdrawnAt   *time.Time `json:"withdrawn_at" db:"withdrawn_at"`
	// Channel is how it came in. It is empty for consents from before Vowtro could ask.
	Channel string `json:"channel" db:"channel"`
	// Confirmed says how we know that it was this person.
	Confirmed string `json:"confirmed" db:"confirmed"`
	Language  string `json:"language" db:"language"`
	// Proven means there is something to show for it: the words the person read, or at least the notice.
	Proven bool `json:"proven" db:"proven"`
	// NoticeSentAt is when someone who agreed earlier was sent the privacy notice.
	NoticeSentAt *time.Time `json:"notice_sent_at" db:"notice_sent_at"`
}

// provenSQL is true for a consent c that the company can show something for.
const provenSQL = `(c.wording is not null or c.notice_version <> '' and (c.channel <> 'import' or c.confirmed <> ''))`

const consentSQL = `select c.id::text, c.subject_label, p.key as purpose, p.name as purpose_name, c.notice_version, c.source,
	c.granted_at, c.withdrawn_at, c.channel, c.confirmed, c.language, c.notice_sent_at,
	` + provenSQL + ` as proven from consents c join purposes p on p.id = c.purpose_id `

// ListConsents returns the newest consents, or only the active ones that nothing proves.
func (c *Core) ListConsents(ctx context.Context, unproven bool, limit int) ([]Consent, error) {
	return many[Consent](ctx, c.db, consentSQL+`where not $1 or c.withdrawn_at is null and not `+provenSQL+` order by c.granted_at desc limit $2`, unproven, limit)
}

// ConsentsOf returns the history for one person, newest first.
func (c *Core) ConsentsOf(ctx context.Context, s Subject) ([]Consent, error) {
	s, err := checkSubject(s)
	if err != nil {
		return nil, err
	}
	return many[Consent](ctx, c.db, consentSQL+`where c.subject_hashes && $1 order by c.granted_at desc`, c.subjectHashes(s))
}

type ConsentInput struct {
	Subject       Subject  `json:"subject"`
	Purposes      []string `json:"purposes"`
	NoticeVersion string   `json:"notice_version"`
	// Wording and Declined come from the form that consent.js puts on a website. The wording proves what the
	// person read, and takes the place of the notice version.
	Wording  string   `json:"wording"`
	Declined []string `json:"declined"`
}

// proof is what is kept next to a consent to show later that it was given.
type proof struct {
	channel, language, confirmed, notice string
	wording                              []byte
}

// GrantConsent records an agreement that the company collected. Recording the same active consent again changes nothing.
func (c *Core) GrantConsent(ctx context.Context, actor Actor, channel string, in ConsentInput) ([]Consent, error) {
	s, err := checkSubject(in.Subject)
	if err != nil {
		return nil, err
	}
	if in.Wording != "" {
		err = c.take(ctx, answer{subject: s, actor: actor, channel: channel, confirmed: "Recorded by " + actor.Name, wording: in.Wording, yes: in.Purposes, no: in.Declined})
	} else {
		err = c.grant(ctx, actor, channel, s, in)
	}
	if err != nil {
		return nil, err
	}
	return c.ConsentsOf(ctx, s)
}

func (c *Core) grant(ctx context.Context, actor Actor, channel string, s Subject, in ConsentInput) error {
	if len(in.Purposes) == 0 {
		return invalid("choose at least one purpose")
	}
	if len(in.Declined) > 0 {
		return invalid("send the wording along with what was declined")
	}
	if err := required("notice_version", in.NoticeVersion, 100); err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7361003)`); err != nil {
			return err
		}
		return c.agree(ctx, tx, actor, s, in.Purposes, proof{channel: channel, notice: in.NoticeVersion})
	})
}

// agree saves consents and tells connected systems about new ones. The caller holds the lock. A consent whose
// words are known is enough. One without them is joined by the new one.
func (c *Core) agree(ctx context.Context, tx pgx.Tx, actor Actor, s Subject, purposes []string, p proof) error {
	ids, err := purposeIDs(ctx, tx, purposes)
	if err != nil {
		return err
	}
	hashes := c.subjectHashes(s)
	// A yes replaces an earlier no.
	if _, err := tx.Exec(ctx, `delete from refusals where subject_hashes && $1 and purpose_id = any($2)`, hashes, ids); err != nil {
		return err
	}
	var fresh []string
	for i, id := range ids {
		tag, err := tx.Exec(ctx, `insert into consents (subject_hashes, subject_label, purpose_id, notice_version, source, channel, language, confirmed, wording)
			select $1, $2, $3, $4, $5, $6, $7, $8, $9::bytea where not exists (
				select from consents where subject_hashes && $1 and purpose_id = $3 and withdrawn_at is null
					and case when $9::bytea is null then notice_version = $4 else wording is not null end)`,
			hashes, mask(s), id, p.notice, actor.Name, p.channel, p.language, p.confirmed, p.wording)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		fresh = append(fresh, purposes[i])
		data := map[string]any{"notice_version": p.notice, "channel": p.channel}
		if p.wording != nil {
			data["wording"], data["language"] = hex.EncodeToString(p.wording), p.language
		}
		if err := c.record(ctx, tx, actor, "", "consent.granted", mask(s)+" agreed to "+purposes[i], data); err != nil {
			return err
		}
		if err := c.emit(ctx, tx, "consent.granted", map[string]any{"purpose": purposes[i]}); err != nil {
			return err
		}
		if err := c.track(ctx, tx, "consent_granted", nil); err != nil {
			return err
		}
	}
	// A company that sends us its own consents already acts on them.
	if len(fresh) == 0 || p.channel == "api" {
		return nil
	}
	return c.tellYes(ctx, tx, s, fresh)
}

// purposeIDs keeps the order of keys and fails if one is unknown.
func purposeIDs(ctx context.Context, tx pgx.Tx, keys []string) ([]string, error) {
	ids := make([]string, len(keys))
	for i, key := range keys {
		if err := tx.QueryRow(ctx, `select id::text from purposes where key = $1`, key).Scan(&ids[i]); err != nil {
			if err == pgx.ErrNoRows {
				return nil, invalid("there is no purpose called %q", key)
			}
			return nil, err
		}
	}
	return ids, nil
}
