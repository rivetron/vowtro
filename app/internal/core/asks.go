package core

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Ask is one message to one person: a question about consent, or a notice to someone who agreed earlier.
type Ask struct {
	ID         string     `json:"id" db:"id"`
	Kind       string     `json:"kind" db:"kind"`
	Person     string     `json:"person" db:"subject_label"`
	Purposes   []string   `json:"purposes" db:"purposes"`
	Language   string     `json:"language" db:"language"`
	Status     string     `json:"status" db:"status"`
	AskedBy    string     `json:"asked_by" db:"asked_by"`
	CreatedAt  time.Time  `json:"created_at" db:"created_at"`
	FinishedAt *time.Time `json:"finished_at" db:"finished_at"`
}

func (c *Core) ListAsks(ctx context.Context) ([]Ask, error) {
	return many[Ask](ctx, c.db, `select a.id::text, a.kind, a.subject_label, a.language, a.status, a.asked_by, a.created_at, a.finished_at,
		array(select name from purposes where id = any(a.purpose_ids) order by array_position(a.purpose_ids, id)) as purposes
		from asks a order by a.created_at desc limit 200`)
}

type AskInput struct {
	// Kind is consent or notice.
	Kind     string   `json:"kind"`
	Emails   []string `json:"emails"`
	Purposes []string `json:"purposes"`
	Language string   `json:"language"`
	// Reason is why the company may write to these people. It goes into the evidence.
	Reason string `json:"reason"`
}

// Asked says how many people get a message, and why the others do not.
type Asked struct {
	Asked   int `json:"asked"`
	Agreed  int `json:"agreed"`
	Refused int `json:"refused"`
	Recent  int `json:"recent"`
	// Nothing counts people who were to get the notice, but have no consent without proof.
	Nothing int `json:"nothing"`
}

const askLimit = 1000

// askAgainAfter is how long someone who did not answer is left alone.
const askAgainAfter = "1 year"

// Ask sends a question, or the notice, to everyone on the list who may still get one.
func (c *Core) Ask(ctx context.Context, actor Actor, in AskInput) (Asked, error) {
	var out Asked
	if in.Kind != "consent" && in.Kind != "notice" {
		return out, invalid("kind must be consent or notice")
	}
	if c.cfg.SMTPAddr == "" {
		return out, errNoMail
	}
	if err := required("why you may write to these people", in.Reason, 500); err != nil {
		return out, err
	}
	if len(in.Emails) == 0 || len(in.Emails) > askLimit {
		return out, invalid("enter 1 to %d email addresses", askLimit)
	}
	people := map[string]Subject{}
	for _, email := range in.Emails {
		s, err := checkSubject(Subject{Email: email})
		if err != nil {
			return out, invalid("%q is not an email address", string([]rune(email)[:min(60, len([]rune(email)))]))
		}
		people[s.Email] = s
	}
	if err := c.readyToWrite(ctx); err != nil {
		return out, err
	}
	var uses []Purpose
	if in.Kind == "consent" {
		var err error
		if uses, err = c.askable(ctx, in.Purposes); err != nil {
			return out, err
		}
		if len(uses) == 0 {
			return out, invalid("choose at least one use to ask about")
		}
		if err := described(uses); err != nil {
			return out, err
		}
	}
	say, languages, err := c.speak(ctx, in.Language, in.Purposes)
	if err != nil {
		return out, err
	}
	if in.Language == "" {
		in.Language = say.Language
	}
	if !slices.Contains(languages, in.Language) {
		return out, invalid("this language is not finished yet; add its words under Languages")
	}
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7361003)`); err != nil {
			return err
		}
		for _, s := range people {
			var ids []string
			if in.Kind == "notice" {
				if ids, err = c.unproven(ctx, tx, s); err != nil {
					return err
				}
				if len(ids) == 0 {
					out.Nothing++
					continue
				}
			} else {
				why, err := c.mayAsk(ctx, tx, s, in.Purposes, "")
				if err != nil {
					return err
				}
				for _, u := range why {
					if u.Reason == "" {
						ids = append(ids, u.ID)
					}
				}
				if len(ids) == 0 {
					switch why[0].Reason {
					case "agreed":
						out.Agreed++
					case "refused":
						out.Refused++
					default:
						out.Recent++
					}
					continue
				}
			}
			if err := c.ask(ctx, tx, actor, in.Kind, s, ids, in.Language); err != nil {
				return err
			}
			out.Asked++
		}
		what := " to ask for consent"
		if in.Kind == "notice" {
			what = " with the privacy notice"
		}
		return c.record(ctx, tx, actor, "", "consent.asked", plural(out.Asked, "email")+what,
			map[string]any{"reason": in.Reason, "purposes": in.Purposes, "counts": out})
	})
	return out, err
}

// readyToWrite checks that a message can carry the notice it has to carry.
func (c *Core) readyToWrite(ctx context.Context) error {
	url, err := c.NoticeURL(ctx)
	if err == nil && url == "" {
		err = invalid("publish a privacy notice first; people have to be able to read it before they answer")
	}
	return err
}

func (c *Core) ask(ctx context.Context, tx pgx.Tx, actor Actor, kind string, s Subject, purposeIDs []string, language string) error {
	var id string
	if err := tx.QueryRow(ctx, `insert into asks (kind, subject_enc, subject_hashes, subject_label, purpose_ids, language, asked_by)
		values ($1, $2, $3, $4, $5, $6, $7) returning id::text`,
		kind, c.sealSubject(s), c.subjectHashes(s), mask(s), purposeIDs, language, actor.Name).Scan(&id); err != nil {
		return err
	}
	return enqueue(ctx, tx, jobAsk, askPayload{id, "ask"}, time.Now())
}

// saidNo is SQL for whether the person with the hashes in $1 says no to a purpose: they refused it, took it
// back, or sent a request to stop it.
func saidNo(purpose string) string {
	return `(not exists (select from consents c where c.subject_hashes && $1 and c.purpose_id = ` + purpose + ` and c.withdrawn_at is null)
		and (exists (select from refusals f where f.subject_hashes && $1 and f.purpose_id = ` + purpose + `)
			or exists (select from consents c where c.subject_hashes && $1 and c.purpose_id = ` + purpose + `)
			or exists (select from requests r where r.subject_hashes && $1 and r.kind in ('withdrawal', 'objection')
				and r.verified_at is not null and ` + purpose + ` = any(r.purpose_ids))))`
}

type askable struct {
	ID  string `db:"id"`
	Key string `db:"key"`
	// Reason is empty when the person may be asked. Otherwise it is agreed, refused or recent.
	Reason string `db:"reason"`
}

// mayAsk says for each use whether this person may be asked about it. Someone who said no once, or asked for
// their data to be deleted, is never asked again. The ask named by except does not count as a recent one.
func (c *Core) mayAsk(ctx context.Context, tx pgx.Tx, s Subject, purposes []string, except string) ([]askable, error) {
	return many[askable](ctx, tx, `select p.id::text, p.key, case
			when exists (select from consents c where c.subject_hashes && $1 and c.purpose_id = p.id and c.withdrawn_at is null and `+provenSQL+`) then 'agreed'
			when exists (select from requests r where r.subject_hashes && $1 and r.kind = 'erasure' and r.verified_at is not null)
				or `+saidNo("p.id")+` then 'refused'
			when exists (select from asks a where a.subject_hashes && $1 and a.kind = 'consent' and p.id = any(a.purpose_ids)
				and a.status <> 'failed' and a.id::text <> $3 and a.created_at > now() - interval '`+askAgainAfter+`') then 'recent'
			else '' end as reason
		from purposes p where p.key = any($2) order by array_position($2, p.key)`, c.subjectHashes(s), purposes, except)
}

// unproven lists the uses this person agreed to without anything to show for it, and has had no notice about.
func (c *Core) unproven(ctx context.Context, tx pgx.Tx, s Subject) ([]string, error) {
	var ids []string
	err := tx.QueryRow(ctx, `select array_agg(distinct c.purpose_id::text) from consents c
		where c.subject_hashes && $1 and c.withdrawn_at is null and c.notice_sent_at is null and not `+provenSQL+`
			and not exists (select from asks a where a.kind = 'notice' and a.status = 'waiting' and a.subject_hashes && $1 and c.purpose_id = any(a.purpose_ids))`,
		c.subjectHashes(s)).Scan(&ids)
	return ids, err
}

type askPayload struct {
	ID string `json:"id"`
	// Step is ask, remind or end.
	Step string `json:"step"`
}

type askRow struct {
	Kind       string   `db:"kind"`
	Status     string   `db:"status"`
	Language   string   `db:"language"`
	SubjectEnc []byte   `db:"subject_enc"`
	Purposes   []string `db:"purposes"`
}

// runAsk takes one step: the message, its one reminder, or the end of waiting for an answer.
func (c *Core) runAsk(ctx context.Context, payload json.RawMessage) error {
	var p askPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	if p.Step == "end" {
		return c.moveAsk(ctx, p.ID, "reminded", "no_answer", "", 0)
	}
	a, err := one[askRow](ctx, c.db, `select a.kind, a.status, a.language, a.subject_enc,
		array(select key from purposes where id = any(a.purpose_ids) order by array_position(a.purpose_ids, id)) as purposes
		from asks a where a.id = $1`, p.ID)
	if err != nil {
		return err
	}
	from, to, next := "waiting", "sent", "remind"
	if p.Step == "remind" {
		from, to, next = "sent", "reminded", "end"
	}
	if a.Status != from || a.SubjectEnc == nil {
		return nil
	}
	s, err := c.openSubject(a.SubjectEnc)
	if err != nil {
		return err
	}
	if a.Kind == "notice" {
		return c.sendNotice(ctx, p.ID, s, a)
	}
	// Much can have happened since this was queued.
	var open []string
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		uses, err := c.mayAsk(ctx, tx, s, a.Purposes, p.ID)
		for _, u := range uses {
			if u.Reason == "" {
				open = append(open, u.Key)
			}
		}
		return err
	})
	if err != nil {
		return err
	}
	if len(open) == 0 {
		return c.moveAsk(ctx, p.ID, from, "answered", "", 0)
	}
	say, _, err := c.speak(ctx, a.Language, open)
	if err != nil {
		return err
	}
	notice, err := c.noticeIn(ctx, say.Language)
	if err != nil {
		return err
	}
	link := c.linkFor(privateLink{Kind: "ask", Subject: s, Ask: p.ID, Language: a.Language})
	m := personMail{To: s.Email, Subject: say.say("mail_ask_subject"), Unsubscribe: link,
		Body: []string{say.say("mail_ask", say.names(open)...), link, say.say("free")}}
	if p.Step == "remind" {
		m.Subject = say.say("mail_reminder_subject")
		m.Body = append(m.Body, say.say("mail_reminder"))
	}
	m.Body = append(m.Body, say.say("notice")+": "+notice)
	if err := c.deliverToPerson(ctx, m); err != nil {
		return err
	}
	return c.moveAsk(ctx, p.ID, from, to, next, c.cfg.AskReminderAfter)
}

// moveAsk changes where an ask stands and plans what comes next. The address is only kept for the reminder.
func (c *Core) moveAsk(ctx context.Context, id, from, to, next string, wait time.Duration) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update asks set status = $3, subject_enc = case when $4 = 'remind' then subject_enc end,
			finished_at = case when $4 = '' then now() end where id = $1 and status = $2`, id, from, to, next)
		if err != nil || tag.RowsAffected() == 0 || next == "" {
			return err
		}
		return enqueue(ctx, tx, jobAsk, askPayload{id, next}, time.Now().Add(wait))
	})
}

func (c *Core) sendNotice(ctx context.Context, id string, s Subject, a askRow) error {
	say, _, err := c.speak(ctx, a.Language, a.Purposes)
	if err != nil {
		return err
	}
	notice, err := c.noticeIn(ctx, say.Language)
	if err != nil {
		return err
	}
	link := c.linkFor(privateLink{Kind: "choices", Subject: s, Language: a.Language})
	if err := c.deliverToPerson(ctx, personMail{To: s.Email, Subject: say.say("mail_notice_subject"), Unsubscribe: link,
		Body: []string{say.say("mail_notice", say.names(a.Purposes)...), notice, say.say("mail_choices"), link}}); err != nil {
		return err
	}
	if _, err := c.db.Exec(ctx, `update consents set notice_sent_at = now() from asks a
		where a.id = $1 and consents.subject_hashes && a.subject_hashes and purpose_id = any(a.purpose_ids) and withdrawn_at is null and notice_sent_at is null`, id); err != nil {
		return err
	}
	return c.moveAsk(ctx, id, "waiting", "sent", "", 0)
}

func (c *Core) failAsk(ctx context.Context, payload json.RawMessage, cause error) error {
	var p askPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var person string
		if err := tx.QueryRow(ctx, `update asks set status = 'failed', subject_enc = null, finished_at = now() where id = $1 returning subject_label`, p.ID).Scan(&person); err != nil {
			return err
		}
		return c.record(ctx, tx, System, "", "consent.ask_failed", "The message to "+person+" could not be sent", map[string]any{"error": strings.TrimSpace(cause.Error())})
	})
}
