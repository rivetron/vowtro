package core

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// People who use the public form hear back twice: when their request arrives, and when it is finished. Requests that
// the company's own systems or staff send are theirs to answer.

const publicForm = "public"

// wordsFor finds what the request form and its emails say.
func (c *Core) wordsFor(ctx context.Context, language string) (speech, []string, error) {
	t, err := c.texts(ctx)
	if err != nil {
		return speech{}, nil, err
	}
	s, offered := t.pick(language, partForm, nil)
	return s, offered, nil
}

// writeBack answers someone who just sent a request. Until they press the button behind the link, all we know is
// that somebody typed their address. It writes the same way about a request that was already open.
func (c *Core) writeBack(ctx context.Context, tx pgx.Tx, r Request, email, language string) error {
	say, _, err := c.wordsFor(ctx, language)
	if err != nil {
		return err
	}
	link := c.linkFor(privateLink{Kind: "request", Request: r.ID, Language: say.Language})
	about := r.Ref + ": " + say.Words["form_"+r.Kind]
	by := strings.ReplaceAll(say.Words["form_answer_by"], "{date}", r.DueAt.UTC().Format(time.DateOnly))
	body := []string{about, say.Words["form_mail"], link, say.Words["form_mail_ignore"], by}
	if r.Status != statusReceived {
		body = []string{about, say.Words["form_working"] + ".", by, link}
	}
	return c.queueMail(ctx, tx, personMail{To: email, Subject: r.Ref + ": " + say.Words["form_sent_title"], Body: body,
		Request: r.ID, What: "that their request arrived"})
}

// tells says whether Vowtro can write to the person behind a request.
func (c *Core) tells(source string, s Subject) bool {
	return source == publicForm && s.Email != "" && c.cfg.SMTPAddr != ""
}

func (c *Core) subjectOf(ctx context.Context, tx pgx.Tx, id string) (Subject, error) {
	var sealed []byte
	if err := tx.QueryRow(ctx, `select subject_enc from requests where id = $1`, id).Scan(&sealed); err != nil || sealed == nil {
		return Subject{}, err
	}
	return c.openSubject(sealed)
}

var errCannotTell = conflict("Vowtro cannot email this person; answer them yourself")

func checkAnswer(answer string) (string, error) {
	answer = strings.TrimSpace(answer)
	if len(answer) > 4000 {
		return "", invalid("the answer is too long")
	}
	return answer, nil
}

// promise keeps what to tell the person until the request is finished.
func (c *Core) promise(ctx context.Context, tx pgx.Tx, id, answer string) error {
	var sealed []byte
	if answer != "" {
		sealed = c.keys.Seal("answer", []byte(answer))
	}
	_, err := tx.Exec(ctx, `update requests set tell = true, answer_enc = $2 where id = $1`, id, sealed)
	return err
}

// tellFinished writes to the person once, if that was promised. It has to run before their details are wiped.
func (c *Core) tellFinished(ctx context.Context, tx pgx.Tx, r Request) error {
	var sealed, answer []byte
	var language string
	err := tx.QueryRow(ctx, `update requests set tell = false where id = $1 and tell returning subject_enc, answer_enc, language`, r.ID).
		Scan(&sealed, &answer, &language)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	s, err := c.openSubject(sealed)
	if err != nil {
		return err
	}
	// The mail server may have been taken away since.
	if !c.tells(r.Source, s) {
		return nil
	}
	say, _, err := c.wordsFor(ctx, language)
	if err != nil {
		return err
	}
	body := []string{r.Ref + ": " + say.Words["form_"+r.Kind], say.Words["form_done"] + "."}
	nothing, err := foundNothing(ctx, tx, r.ID)
	if err != nil {
		return err
	}
	if nothing {
		body = append(body, say.Words["form_nothing"])
	}
	if answer != nil {
		text, err := c.keys.Open("answer", answer)
		if err != nil {
			return err
		}
		body = append(body, string(text))
	}
	return c.queueMail(ctx, tx, personMail{To: s.Email, Subject: r.Ref + ": " + say.Words["form_done"], Body: body,
		Request: r.ID, What: "that their request is finished"})
}

// failMail tells the team when an email about a request did not get through. Someone else has to reach the person.
func (c *Core) failMail(ctx context.Context, payload json.RawMessage, cause error) error {
	m, err := c.openMail(payload)
	if err != nil || m.Request == "" {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, err := lockRequest(ctx, tx, m.Request)
		if err != nil {
			return err
		}
		if err := c.record(ctx, tx, System, r.ID, "person.not_told", "The email telling them "+m.What+" could not be sent",
			map[string]any{"error": strings.TrimSpace(cause.Error())}); err != nil {
			return err
		}
		return c.email(ctx, tx, "An email to the person in request "+r.Ref+" could not be sent", "/requests/"+r.ID)
	})
}

// OwnRequest is what someone sees behind the link in our email about their request.
type OwnRequest struct {
	Language  string            `json:"language"`
	Languages []string          `json:"languages"`
	Words     map[string]string `json:"words"`
	Ref       string            `json:"ref"`
	Kind      string            `json:"kind"`
	// State is confirm, checking, working, ready or finished. When it is ready, File says how long it stays.
	State     string     `json:"state"`
	File      *FileState `json:"file"`
	DueAt     time.Time  `json:"due_at"`
	NoticeURL string     `json:"notice_url"`
}

func (c *Core) OpenOwnRequest(ctx context.Context, token, language string) (OwnRequest, error) {
	var out OwnRequest
	l, err := c.openLink(token, "request")
	if err != nil {
		return out, err
	}
	r, err := getRequest(ctx, c.db, l.Request)
	if err != nil {
		return out, err
	}
	if language == "" {
		language = l.Language
	}
	say, offered, err := c.wordsFor(ctx, language)
	if err != nil {
		return out, err
	}
	out = OwnRequest{Language: say.Language, Languages: offered, Words: say.only(partForm), Ref: r.Ref, Kind: r.Kind, State: "working", DueAt: r.DueAt}
	if out.File, err = c.fileState(ctx, r.ID); err != nil {
		return out, err
	}
	switch {
	case out.File != nil:
		out.State = "ready"
		words, err := c.fileWords(ctx, say.Language)
		if err != nil {
			return out, err
		}
		maps.Copy(out.Words, words.only(partFile))
	case r.ClosedAt != nil || r.Status == statusMonitoring:
		out.State = "finished"
	case r.Status == statusReceived && r.ConfirmedAt != nil:
		out.State = "checking"
	case r.Status == statusReceived:
		out.State = "confirm"
	}
	out.NoticeURL, err = c.noticeIn(ctx, say.Language)
	return out, err
}

// ConfirmOwnRequest starts a request once its sender says, from their own inbox, that it is theirs. When they gave more
// than an email address, the team still checks the rest: this proves the inbox and nothing else.
func (c *Core) ConfirmOwnRequest(ctx context.Context, token string) error {
	l, err := c.openLink(token, "request")
	if err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, err := lockRequest(ctx, tx, l.Request)
		if err != nil {
			return err
		}
		if r.Status != statusReceived || r.ConfirmedAt != nil {
			return nil
		}
		if _, err := tx.Exec(ctx, `update requests set confirmed_at = now() where id = $1`, r.ID); err != nil {
			return err
		}
		s, err := c.subjectOf(ctx, tx, r.ID)
		if err != nil {
			return err
		}
		actor := Actor{Name: "Request form"}
		if s == (Subject{Email: s.Email}) {
			return c.begin(ctx, tx, actor, r.ID, "Confirmed from the inbox of the address they gave")
		}
		return c.record(ctx, tx, actor, r.ID, "person.confirmed", "They confirmed from their inbox. The team checks the rest", nil)
	})
}

// EmailStatus is what an admin sees about the mail server.
type EmailStatus struct {
	On     bool   `json:"on"`
	Server string `json:"server"`
	From   string `json:"from"`
	// Failed counts emails given up on in the last two weeks. After that, their jobs are gone.
	Failed    int    `json:"failed"`
	LastError string `json:"last_error"`
}

func (c *Core) GetEmail(ctx context.Context) (EmailStatus, error) {
	out := EmailStatus{On: c.cfg.SMTPAddr != "", Server: c.cfg.SMTPAddr, From: c.cfg.SMTPFrom}
	err := c.db.QueryRow(ctx, `select count(*)::int, coalesce((array_agg(last_error order by finished_at desc))[1], '')
		from jobs where status = 'failed' and kind = any($1)`, []string{jobEmail, jobMail, jobAsk}).Scan(&out.Failed, &out.LastError)
	return out, err
}

// SendTestEmail goes out at once, so the admin sees what the mail server said.
func (c *Core) SendTestEmail(_ context.Context, to string) error {
	if c.cfg.SMTPAddr == "" {
		return errNoMail
	}
	if err := c.deliver("", personMail{To: to, Subject: "Vowtro can send emails", Body: []string{"This is the test you asked for. " +
		"If you can read it, your team hears about new requests, and people hear back about theirs."}}); err != nil {
		return &Error{Status: 502, Message: "the mail server did not take it: " + scrub(err.Error(), Subject{})}
	}
	return nil
}
