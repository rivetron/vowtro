package core

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// answer is what one person said about some uses of their data.
type answer struct {
	subject Subject
	actor   Actor
	// channel is how it came in, and confirmed how we know that it was them.
	channel, confirmed string
	wording            string
	yes, no            []string
	// firm means they saw what they had agreed to before. Then a no takes it back.
	firm bool
}

// take saves an answer and acts on it. Taking the same one twice is harmless.
func (c *Core) take(ctx context.Context, a answer) error {
	if len(a.yes)+len(a.no) == 0 {
		return invalid("say yes or no to at least one use")
	}
	if slices.ContainsFunc(a.yes, func(k string) bool { return slices.Contains(a.no, k) }) {
		return invalid("the same use has a yes and a no")
	}
	p := proof{channel: a.channel, confirmed: a.confirmed}
	if len(a.yes) > 0 {
		w, hash, err := c.shown(ctx, a.wording, a.yes)
		if err != nil {
			return err
		}
		p.wording, p.language, p.notice = hash, w.Language, w.version()
	}
	var takenBack []string
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7361003)`); err != nil {
			return err
		}
		if err := c.agree(ctx, tx, a.actor, a.subject, a.yes, p); err != nil {
			return err
		}
		hashes := c.subjectHashes(a.subject)
		ids, err := purposeIDs(ctx, tx, a.no)
		if err != nil {
			return err
		}
		for i, id := range ids {
			var active, refused bool
			if err := tx.QueryRow(ctx, `select exists (select from consents where subject_hashes && $1 and purpose_id = $2 and withdrawn_at is null),
				exists (select from refusals where subject_hashes && $1 and purpose_id = $2)`, hashes, id).Scan(&active, &refused); err != nil {
				return err
			}
			if active && a.firm {
				takenBack = append(takenBack, a.no[i])
			}
			if active || refused {
				continue
			}
			if _, err := tx.Exec(ctx, `insert into refusals (subject_hashes, purpose_id, channel) values ($1, $2, $3)`, hashes, id, a.channel); err != nil {
				return err
			}
			if err := c.record(ctx, tx, a.actor, "", "consent.refused", mask(a.subject)+" said no to "+a.no[i], map[string]any{"channel": a.channel}); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `update asks set status = 'answered', subject_enc = null, finished_at = now()
			where kind = 'consent' and status in ('waiting', 'sent', 'reminded', 'no_answer') and subject_hashes && $1
				and purpose_ids && (select array_agg(id) from purposes where key = any($2))`, hashes, slices.Concat(a.yes, a.no))
		return err
	})
	if err != nil || len(takenBack) == 0 {
		return err
	}
	return c.takeBack(ctx, a.actor, a.subject, a.channel, a.confirmed, takenBack)
}

// takeBack opens a withdrawal that needs no identity check, because the person came with a link or number of
// their own. Without uses it covers everything they agreed to.
func (c *Core) takeBack(ctx context.Context, actor Actor, s Subject, channel, confirmed string, uses []string) error {
	_, err := c.OpenRequest(ctx, actor, channel, RequestInput{Kind: "withdrawal", Subject: s, Purposes: uses, VerifiedNote: confirmed})
	return err
}

// privateLink is what the address of a person's own page holds. It is encrypted and sits after the #, so it is
// in no log, and nothing about the person has to be stored for it to work.
type privateLink struct {
	// Kind is ask, confirm, choices or request.
	Kind    string    `json:"k"`
	Subject Subject   `json:"s"`
	At      time.Time `json:"t"`
	// Ask is the message this link was in.
	Ask string `json:"a,omitempty"`
	// Request is the one that this link confirms and follows.
	Request string `json:"r,omitempty"`
	// What the person ticked on the open page, which counts once they confirm it.
	Yes     []string `json:"y,omitempty"`
	No      []string `json:"n,omitempty"`
	Wording string   `json:"w,omitempty"`
	// Language is used until they pick another.
	Language string `json:"l,omitempty"`
}

var linkAge = map[string]time.Duration{"ask": 45 * 24 * time.Hour, "confirm": 3 * 24 * time.Hour, "choices": 365 * 24 * time.Hour,
	"request": 90 * 24 * time.Hour}

var consentLinks = []string{"ask", "confirm", "choices"}

const linkLabel = "private-link"

func (c *Core) linkFor(l privateLink) string {
	l.At = time.Now().UTC().Truncate(time.Second)
	b, _ := json.Marshal(l)
	page := "/choices#"
	if l.Kind == "request" {
		page = "/request#"
	}
	return c.cfg.BaseURL + page + base64.RawURLEncoding.EncodeToString(c.keys.Seal(linkLabel, b))
}

var errLink = &Error{Status: 410, Code: "link_ended", Message: "this link has ended; ask for a new one"}

// openLink reads a link that is one of these kinds.
func (c *Core) openLink(token string, kinds ...string) (privateLink, error) {
	var l privateLink
	sealed, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return l, errLink
	}
	b, err := c.keys.Open(linkLabel, sealed)
	if err != nil {
		return l, errLink
	}
	if err := json.Unmarshal(b, &l); err != nil {
		return l, err
	}
	if !slices.Contains(kinds, l.Kind) || time.Since(l.At) > linkAge[l.Kind] {
		return l, errLink
	}
	return l, nil
}

// how says how we know that the holder of a link is the person.
func (l privateLink) how() string {
	if l.Subject.Email != "" {
		return "Used the private link sent to their email address"
	}
	return "Used the private link sent to their WhatsApp number"
}

// PrivatePage is what a person sees behind their own link.
type PrivatePage struct {
	Questions
	// Kind is ask, confirm or choices.
	Kind   string `json:"kind"`
	Person string `json:"person"`
	// Agreed lists the uses they say yes to: today, or by confirming.
	Agreed []string `json:"agreed"`
}

// asked returns the uses in a message that still waits for an answer.
func (c *Core) asked(ctx context.Context, id string) ([]string, error) {
	var keys []string
	err := c.db.QueryRow(ctx, `select array(select key from purposes where id = any(a.purpose_ids) order by array_position(a.purpose_ids, id))
		from asks a where a.id = $1 and a.status in ('waiting', 'sent', 'reminded', 'no_answer')`, id).Scan(&keys)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return keys, err
}

func (c *Core) OpenPrivatePage(ctx context.Context, token, language string) (PrivatePage, error) {
	var out PrivatePage
	l, err := c.openLink(token, consentLinks...)
	if err != nil {
		return out, err
	}
	if language == "" {
		language = l.Language
	}
	out.Kind, out.Person = l.Kind, mask(l.Subject)
	var uses []string
	switch l.Kind {
	case "confirm":
		uses, out.Agreed = l.Yes, l.Yes
	case "ask":
		if uses, err = c.asked(ctx, l.Ask); err != nil {
			return out, err
		}
	}
	// A question that is already answered shows the answer.
	if len(uses) == 0 {
		out.Kind = "choices"
		if uses, out.Agreed, err = c.choicesOf(ctx, l.Subject); err != nil {
			return out, err
		}
	}
	if out.Agreed == nil {
		out.Agreed = []string{}
	}
	out.Questions, err = c.questions(ctx, language, uses)
	return out, err
}

// choicesOf lists the uses a person can decide about, and those they say yes to today.
func (c *Core) choicesOf(ctx context.Context, s Subject) (uses, agreed []string, err error) {
	page, err := c.consentPage(ctx)
	if err != nil {
		return nil, nil, err
	}
	if page.Open {
		uses = page.Purposes
	}
	rows, err := many[struct {
		Key    string `db:"key"`
		Active bool   `db:"active"`
	}](ctx, c.db, `select p.key, bool_or(c.withdrawn_at is null) as active from consents c join purposes p on p.id = c.purpose_id
		where c.subject_hashes && $1 group by p.key order by p.key`, c.subjectHashes(s))
	for _, r := range rows {
		if r.Active {
			agreed = append(agreed, r.Key)
		}
		if !slices.Contains(uses, r.Key) {
			uses = append(slices.Clone(uses), r.Key)
		}
	}
	return uses, agreed, err
}

type PrivateAnswer struct {
	Token   string   `json:"token"`
	Wording string   `json:"wording"`
	Yes     []string `json:"yes"`
	No      []string `json:"no"`
	Adult   bool     `json:"adult"`
}

var errAdult = invalid("only people who are 18 or older can say yes")

func (c *Core) AnswerPrivately(ctx context.Context, in PrivateAnswer) error {
	l, err := c.openLink(in.Token, consentLinks...)
	if err != nil {
		return err
	}
	a := answer{subject: l.Subject, actor: Actor{Name: "Consent page"}, channel: "email", confirmed: l.how(), wording: in.Wording, yes: in.Yes, no: in.No, firm: true}
	switch l.Kind {
	case "confirm":
		// They only saw what they said yes to, and were asked about their age before.
		a.channel, a.wording, a.yes, a.no, a.firm = "page", l.Wording, l.Yes, l.No, false
		var changed bool
		if err := c.db.QueryRow(ctx, `select exists (select from consents c join purposes p on p.id = c.purpose_id
			where c.subject_hashes && $1 and p.key = any($2) and c.withdrawn_at > $3)`, c.subjectHashes(l.Subject), l.Yes, l.At).Scan(&changed); err != nil {
			return err
		}
		if changed {
			return errLink
		}
		return c.take(ctx, a)
	case "choices":
		a.channel = "choices"
	}
	uses, agreed, err := c.choicesOf(ctx, l.Subject)
	if err != nil {
		return err
	}
	if l.Kind == "ask" {
		asked, err := c.asked(ctx, l.Ask)
		if err != nil {
			return err
		}
		uses = append(slices.Clone(uses), asked...)
	}
	for _, key := range slices.Concat(in.Yes, in.No) {
		if !slices.Contains(uses, key) {
			return invalid("this page does not ask about %q", key)
		}
	}
	if !in.Adult && slices.ContainsFunc(in.Yes, func(k string) bool { return !slices.Contains(agreed, k) }) {
		return errAdult
	}
	return c.take(ctx, a)
}

type OpenAnswer struct {
	Email   string   `json:"email"`
	Wording string   `json:"wording"`
	Yes     []string `json:"yes"`
	Adult   bool     `json:"adult"`
}

// AnswerOpenly takes an answer from the open page. Anyone can type any address there, so it only counts once the
// person confirms it from their inbox. Until then nothing about them is stored.
func (c *Core) AnswerOpenly(ctx context.Context, in OpenAnswer) error {
	page, err := c.consentPage(ctx)
	if err != nil {
		return err
	}
	if !page.Open {
		return errPageClosed
	}
	s, err := checkSubject(Subject{Email: in.Email})
	if err != nil {
		return err
	}
	if len(in.Yes) == 0 {
		return invalid("say yes to at least one use")
	}
	if !in.Adult {
		return errAdult
	}
	for i, key := range in.Yes {
		// The page may have changed since this was opened. Repeats would only make the email longer.
		if !slices.Contains(page.Purposes, key) || slices.Contains(in.Yes[:i], key) {
			return errWording
		}
	}
	w, _, err := c.shown(ctx, in.Wording, in.Yes)
	if err != nil {
		return err
	}
	var no []string
	for _, u := range w.Uses {
		if !slices.Contains(in.Yes, u.Key) {
			no = append(no, u.Key)
		}
	}
	say, _, err := c.speak(ctx, w.Language, in.Yes)
	if err != nil {
		return err
	}
	return c.mailPerson(ctx, c.db, s.Email, say.say("mail_confirm_subject"),
		say.say("mail_confirm", say.names(in.Yes)...),
		c.linkFor(privateLink{Kind: "confirm", Subject: s, Yes: in.Yes, No: no, Wording: in.Wording, Language: w.Language}),
		say.say("mail_ignore"))
}

// SendChoicesLink answers the same whether or not the address is known. Only a known one gets an email.
func (c *Core) SendChoicesLink(ctx context.Context, email, language string) error {
	s, err := checkSubject(Subject{Email: email})
	if err != nil {
		return err
	}
	hashes := c.subjectHashes(s)
	var known bool
	if err := c.db.QueryRow(ctx, `select exists (select from consents where subject_hashes && $1) or exists (select from refusals where subject_hashes && $1)`,
		hashes).Scan(&known); err != nil || !known {
		return err
	}
	say, _, err := c.speak(ctx, language, nil)
	if err != nil {
		return err
	}
	return c.mailPerson(ctx, c.db, s.Email, say.say("mail_choices_subject"), say.say("mail_choices"),
		c.linkFor(privateLink{Kind: "choices", Subject: s, Language: say.Language}), say.say("mail_ignore"))
}

// ConsentProof is what the company can show for one consent.
type ConsentProof struct {
	Consent
	Shown *wording `json:"shown"`
	Hash  string   `json:"hash"`
}

func (c *Core) ProofOf(ctx context.Context, id string) (ConsentProof, error) {
	var out ConsentProof
	var err error
	if out.Consent, err = one[Consent](ctx, c.db, consentSQL+`where c.id = $1`, id); err != nil {
		return out, known(err, "")
	}
	var hash []byte
	err = c.db.QueryRow(ctx, `select w.hash, w.content from consents c join consent_wordings w on w.hash = c.wording where c.id = $1`, id).Scan(&hash, &out.Shown)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	out.Hash = hex.EncodeToString(hash)
	return out, err
}
