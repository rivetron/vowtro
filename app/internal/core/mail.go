package core

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/store"
)

// personMail is one email. Its body is a list of paragraphs.
type personMail struct {
	To      string   `json:"to"`
	Subject string   `json:"subject"`
	Body    []string `json:"body"`
	// Unsubscribe is the page where the person can say no to more of these.
	Unsubscribe string `json:"unsubscribe"`
	// Request is the one this is about, and What says what the person hears, for the evidence.
	Request string `json:"request,omitempty"`
	What    string `json:"what,omitempty"`
}

type sealedPayload struct {
	Sealed []byte `json:"sealed"`
}

var errNoMail = invalid("emails are not set up on this server")

// mailPerson queues an email to someone outside the team. The address is encrypted until it is sent.
func (c *Core) mailPerson(ctx context.Context, db store.DB, to, subject string, body ...string) error {
	return c.queueMail(ctx, db, personMail{To: to, Subject: subject, Body: body})
}

func (c *Core) queueMail(ctx context.Context, db store.DB, m personMail) error {
	if c.cfg.SMTPAddr == "" {
		return errNoMail
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return enqueue(ctx, db, jobMail, sealedPayload{c.keys.Seal(jobMail, b)}, time.Now())
}

func (c *Core) openMail(payload json.RawMessage) (personMail, error) {
	var p sealedPayload
	var m personMail
	if err := json.Unmarshal(payload, &p); err != nil {
		return m, err
	}
	b, err := c.keys.Open(jobMail, p.Sealed)
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}

func (c *Core) sendMail(ctx context.Context, payload json.RawMessage) error {
	m, err := c.openMail(payload)
	if err != nil {
		return err
	}
	if err := c.deliverToPerson(ctx, m); err != nil || m.Request == "" {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		// Whoever writes about a request locks it first. The other way round, two of them can wait for each other, and
		// this email would go out again.
		if _, err := lockRequest(ctx, tx, m.Request); err != nil {
			return err
		}
		return c.record(ctx, tx, System, m.Request, "person.told", "Told them by email "+m.What, nil)
	})
}

// deliverToPerson sends in the company's name. A mail server may repeat the address in its answer, which is
// stored with the job.
func (c *Core) deliverToPerson(ctx context.Context, m personMail) error {
	theme, err := c.GetTheme(ctx)
	if err != nil {
		return err
	}
	if err := c.deliver(theme.Name, m); err != nil {
		return errors.New(scrub(err.Error(), Subject{Email: m.To}))
	}
	return nil
}

func (c *Core) deliver(name string, m personMail) error {
	host, _, err := net.SplitHostPort(c.cfg.SMTPAddr)
	if err != nil {
		return err
	}
	from, err := mail.ParseAddress(c.cfg.SMTPFrom)
	if err != nil {
		return errors.New("VOWTRO_SMTP_FROM is not an email address")
	}
	if name != "" {
		from.Name = name
	}
	var auth smtp.Auth
	if c.cfg.SMTPUser != "" {
		auth = smtp.PlainAuth("", c.cfg.SMTPUser, c.cfg.SMTPPassword, host)
	}
	headers := []string{"From: " + from.String(), "To: " + m.To, "Subject: " + mime.QEncoding.Encode("utf-8", oneLine(m.Subject)),
		"Date: " + time.Now().Format(time.RFC1123Z), "MIME-Version: 1.0", "Content-Type: text/plain; charset=utf-8",
		"Content-Transfer-Encoding: quoted-printable"}
	if m.Unsubscribe != "" {
		headers = append(headers, "List-Unsubscribe: <"+m.Unsubscribe+">")
	}
	var b bytes.Buffer
	for _, h := range headers {
		b.WriteString(oneLine(h) + "\r\n")
	}
	b.WriteString("\r\n")
	body := quotedprintable.NewWriter(&b)
	// Writing to memory cannot fail.
	body.Write([]byte(strings.Join(m.Body, "\r\n\r\n") + "\r\n"))
	body.Close()
	return c.hand(host, auth, from.Address, m.To, b.Bytes())
}

// hand gives a message to the mail server. Port 465 speaks TLS from the first byte; others switch to it when the server
// offers it. Unlike smtp.SendMail it does not wait forever for a server that stopped answering.
func (c *Core) hand(host string, auth smtp.Auth, from, to string, message []byte) error {
	conn, err := net.DialTimeout("tcp", c.cfg.SMTPAddr, 15*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(time.Minute)); err != nil {
		return err
	}
	encrypt := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	direct := strings.HasSuffix(c.cfg.SMTPAddr, ":465")
	if direct {
		conn = tls.Client(conn, encrypt)
	}
	s, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	if offered, _ := s.Extension("STARTTLS"); offered && !direct {
		if err := s.StartTLS(encrypt); err != nil {
			return err
		}
	}
	if auth != nil {
		if offered, _ := s.Extension("AUTH"); !offered {
			return errors.New("the mail server does not take a user name and password here")
		}
		if err := s.Auth(auth); err != nil {
			return err
		}
	}
	if err := s.Mail(from); err != nil {
		return err
	}
	if err := s.Rcpt(to); err != nil {
		return err
	}
	w, err := s.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(message); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	// The server has it. An error now must not send it a second time.
	s.Quit()
	return nil
}

func oneLine(s string) string { return strings.NewReplacer("\r", "", "\n", "").Replace(s) }
