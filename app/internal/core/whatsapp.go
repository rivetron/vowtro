package core

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/rivetron/vowtro/internal/crypt"
)

// whatsappSettings connect the company's own WhatsApp number, through its own account at Meta.
type whatsappSettings struct {
	PhoneID string `json:"phone_id"`
	// Number and Name come from Meta, which proves that the token works.
	Number string `json:"number"`
	Name   string `json:"name"`
	// VerifyToken is what Meta repeats when the callback address is set up there.
	VerifyToken string `json:"verify_token"`
	// Secret holds the token and app secret, encrypted.
	Secret []byte `json:"secret"`
	chat   string
}

type whatsappSecret struct {
	Token     string `json:"token"`
	AppSecret string `json:"app_secret"`
}

func (c *Core) whatsappSettings(ctx context.Context) (whatsappSettings, error) {
	s, err := getSetting(ctx, c, "whatsapp", whatsappSettings{})
	s.chat = c.cfg.WhatsAppChatURL
	return s, err
}

func (c *Core) whatsappSecret(s whatsappSettings) (whatsappSecret, error) {
	var out whatsappSecret
	b, err := c.keys.Open("whatsapp", s.Secret)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(b, &out)
}

// link opens a chat with the company. The person sends the first message, so the company does not need an
// opt-in for WhatsApp before it.
func (s whatsappSettings) link(text string) string {
	if s.Number == "" {
		return ""
	}
	return s.chat + "/" + digits(s.Number) + "?text=" + url.QueryEscape(text)
}

func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

type WhatsAppStatus struct {
	Connected   bool   `json:"connected"`
	PhoneID     string `json:"phone_id"`
	Number      string `json:"number"`
	Name        string `json:"name"`
	CallbackURL string `json:"callback_url"`
	VerifyToken string `json:"verify_token"`
	Link        string `json:"link"`
	QR          string `json:"qr"`
	// LastMessage is when Meta last delivered something. Until then the callback may not be set up.
	LastMessage *time.Time `json:"last_message"`
}

const whatsappPath = "/api/v1/public/whatsapp"

func (c *Core) GetWhatsApp(ctx context.Context) (WhatsAppStatus, error) {
	out := WhatsAppStatus{CallbackURL: c.cfg.BaseURL + whatsappPath}
	s, err := c.whatsappSettings(ctx)
	if err != nil || s.Number == "" {
		return out, err
	}
	say, _, err := c.speak(ctx, "", nil)
	if err != nil {
		return out, err
	}
	out.Connected, out.PhoneID, out.Number, out.Name, out.VerifyToken = true, s.PhoneID, s.Number, s.Name, s.VerifyToken
	out.Link = s.link(say.Words["wa_start"])
	if out.QR, err = qrImage(out.Link); err != nil {
		return out, err
	}
	return out, c.db.QueryRow(ctx, `select max(at) from whatsapp_messages`).Scan(&out.LastMessage)
}

type WhatsAppInput struct {
	PhoneID string `json:"phone_id"`
	// Token and AppSecret can be left out later to keep the ones that are stored.
	Token     string `json:"token"`
	AppSecret string `json:"app_secret"`
}

func (c *Core) SetWhatsApp(ctx context.Context, actor Actor, in WhatsAppInput) (WhatsAppStatus, error) {
	var out WhatsAppStatus
	if in.PhoneID == "" || digits(in.PhoneID) != in.PhoneID || len(in.PhoneID) > 30 {
		return out, invalid("the phone number ID is the long number that Meta shows next to the phone number")
	}
	s, err := c.whatsappSettings(ctx)
	if err != nil {
		return out, err
	}
	var secret whatsappSecret
	if s.Secret != nil {
		if secret, err = c.whatsappSecret(s); err != nil {
			return out, err
		}
	}
	if t := strings.TrimSpace(in.Token); t != "" {
		secret.Token = t
	}
	if t := strings.TrimSpace(in.AppSecret); t != "" {
		secret.AppSecret = t
	}
	if secret.Token == "" || secret.AppSecret == "" || len(secret.Token)+len(secret.AppSecret) > 4000 {
		return out, invalid("the access token and the app secret are both needed")
	}
	var phone struct {
		Number string `json:"display_phone_number"`
		Name   string `json:"verified_name"`
	}
	if err := c.meta(ctx, http.MethodGet, in.PhoneID+"?fields=display_phone_number,verified_name", secret.Token, nil, &phone); err != nil {
		return out, invalid("Meta did not accept this: %s", err)
	}
	if digits(phone.Number) == "" {
		return out, invalid("Meta gave no phone number for this ID")
	}
	b, err := json.Marshal(secret)
	if err != nil {
		return out, err
	}
	s.PhoneID, s.Number, s.Name, s.Secret = in.PhoneID, phone.Number, phone.Name, c.keys.Seal("whatsapp", b)
	if s.VerifyToken == "" {
		s.VerifyToken = crypt.Token("vowtro_")
	}
	if err := c.saveWhatsApp(ctx, actor, s, "WhatsApp connected"); err != nil {
		return out, err
	}
	return c.GetWhatsApp(ctx)
}

func (c *Core) RemoveWhatsApp(ctx context.Context, actor Actor) error {
	return c.saveWhatsApp(ctx, actor, whatsappSettings{}, "WhatsApp disconnected")
}

func (c *Core) saveWhatsApp(ctx context.Context, actor Actor, s whatsappSettings, what string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if err := putSetting(ctx, tx, "whatsapp", s); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "whatsapp.changed", what, nil)
	})
}

// meta calls the WhatsApp Cloud API.
func (c *Core) meta(ctx context.Context, method, path, token string, body, into any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.WhatsAppURL+"/"+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return errors.New("Meta cannot be reached from this server")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		var answer struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(b, &answer) == nil && answer.Error.Message != "" {
			return errors.New(answer.Error.Message)
		}
		return fmt.Errorf("status %d", res.StatusCode)
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(b, into)
}

// CheckWhatsAppCallback answers Meta's test of the callback address.
func (c *Core) CheckWhatsAppCallback(ctx context.Context, token string) error {
	s, err := c.whatsappSettings(ctx)
	if err != nil {
		return err
	}
	if s.VerifyToken == "" || !crypt.Equal(token, s.VerifyToken) {
		return errNotMeta
	}
	return nil
}

var errNotMeta = &Error{Status: http.StatusForbidden, Message: "this did not come from Meta"}

// whatsappMessage is the part of a message that matters here.
type whatsappMessage struct {
	From string `json:"from"`
	ID   string `json:"id"`
	Text struct {
		Body string `json:"body"`
	} `json:"text"`
	Interactive struct {
		Button struct {
			ID string `json:"id"`
		} `json:"button_reply"`
		List struct {
			ID string `json:"id"`
		} `json:"list_reply"`
	} `json:"interactive"`
}

// ReceiveWhatsApp takes what Meta sends. Meta repeats a message until it gets an answer, so each one is stored
// and handled once.
func (c *Core) ReceiveWhatsApp(ctx context.Context, body []byte, signature string) error {
	s, err := c.whatsappSettings(ctx)
	if err != nil {
		return err
	}
	if s.Secret == nil {
		return errNotMeta
	}
	secret, err := c.whatsappSecret(s)
	if err != nil {
		return err
	}
	given, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
	if err != nil || !hmac.Equal(given, crypt.HMAC([]byte(secret.AppSecret), string(body))) {
		return errNotMeta
	}
	var in struct {
		Entry []struct {
			Changes []struct {
				Value struct {
					Metadata struct {
						PhoneID string `json:"phone_number_id"`
					} `json:"metadata"`
					Messages []whatsappMessage `json:"messages"`
				} `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return invalid("this is not a message from WhatsApp")
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		for _, e := range in.Entry {
			for _, ch := range e.Changes {
				if ch.Value.Metadata.PhoneID != s.PhoneID {
					continue
				}
				for _, m := range ch.Value.Messages {
					// Someone who hides their number behind a username cannot be matched to anything.
					if m.ID == "" || digits(m.From) == "" {
						continue
					}
					// Only a stop word matters in a text, and those are short.
					m.Text.Body = string([]rune(m.Text.Body)[:min(40, len([]rune(m.Text.Body)))])
					b, err := json.Marshal(m)
					if err != nil {
						return err
					}
					tag, err := tx.Exec(ctx, `insert into whatsapp_messages (id, sealed) values ($1, $2) on conflict do nothing`, m.ID, c.keys.Seal("whatsapp-message", b))
					if err != nil {
						return err
					}
					if tag.RowsAffected() == 0 {
						continue
					}
					if err := enqueue(ctx, tx, jobWhatsApp, whatsappPayload{m.ID}, time.Now()); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

type whatsappPayload struct {
	ID string `json:"id"`
}

func (c *Core) runWhatsApp(ctx context.Context, payload json.RawMessage) error {
	var p whatsappPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	var sealed []byte
	if err := c.db.QueryRow(ctx, `select sealed from whatsapp_messages where id = $1`, p.ID).Scan(&sealed); err != nil || sealed == nil {
		return err
	}
	b, err := c.keys.Open("whatsapp-message", sealed)
	if err != nil {
		return err
	}
	var m whatsappMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	s, err := checkSubject(Subject{Phone: "+" + digits(m.From)})
	if err != nil {
		return c.forgetWhatsApp(ctx, p.ID)
	}
	if err := c.answerWhatsApp(ctx, s, m); err != nil {
		return errors.New(strings.ReplaceAll(scrub(err.Error(), s), digits(m.From), "[person]"))
	}
	return c.forgetWhatsApp(ctx, p.ID)
}

func (c *Core) forgetWhatsApp(ctx context.Context, id string) error {
	_, err := c.db.Exec(ctx, `update whatsapp_messages set sealed = null where id = $1`, id)
	return err
}

func (c *Core) failWhatsApp(ctx context.Context, payload json.RawMessage, cause error) error {
	var p whatsappPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	if err := c.forgetWhatsApp(ctx, p.ID); err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		return c.record(ctx, tx, System, "", "whatsapp.failed", "A WhatsApp message could not be answered", map[string]any{"error": cause.Error()})
	})
}

// How a consent that came by WhatsApp was confirmed.
const byWhatsApp = "Wrote from their WhatsApp number"

// answerWhatsApp takes the next step of a conversation. All it needs to know is in the button that was
// pressed, so nothing about the conversation is stored.
func (c *Core) answerWhatsApp(ctx context.Context, s Subject, m whatsappMessage) error {
	page, err := c.consentPage(ctx)
	if err != nil {
		return err
	}
	if stop, err := c.isStop(ctx, m); err != nil {
		return err
	} else if stop {
		return c.stopWhatsApp(ctx, s, page)
	}
	if !page.Open {
		return nil
	}
	button := m.Interactive.Button.ID + m.Interactive.List.ID
	kind, rest, _ := strings.Cut(button, "|")
	lang, rest, _ := strings.Cut(rest, "|")
	say, languages, err := c.speak(ctx, lang, page.Purposes)
	if err != nil {
		return err
	}
	switch kind {
	case "more":
		from, _ := strconv.Atoi(rest)
		return c.askLanguage(ctx, s, say, languages, from)
	case "lang":
		return c.askAdult(ctx, s, say)
	case "adult":
		if rest != "yes" {
			return c.sendWhatsApp(ctx, s, say.say("adult_needed"), nil)
		}
		return c.askUse(ctx, s, say, 0)
	case "use":
		// use|language|purpose|yes|wording
		parts := strings.Split(rest, "|")
		if len(parts) != 3 {
			return nil
		}
		at := slices.IndexFunc(say.Uses, func(u UseText) bool { return u.Key == parts[0] })
		if at < 0 {
			return c.askAdult(ctx, s, say)
		}
		a := answer{subject: s, actor: Actor{Name: "WhatsApp"}, channel: "whatsapp", confirmed: byWhatsApp, wording: parts[2], firm: true}
		if parts[1] == "yes" {
			a.yes = parts[:1]
		} else {
			a.no = parts[:1]
		}
		err := c.take(ctx, a)
		if _, ok := errors.AsType[*Error](err); ok {
			// The button is from an older question. Start over.
			return c.askAdult(ctx, s, say)
		}
		if err != nil {
			return err
		}
		return c.askUse(ctx, s, say, at+1)
	}
	if len(languages) > 1 {
		return c.askLanguage(ctx, s, say, languages, 0)
	}
	return c.askAdult(ctx, s, say)
}

// isStop knows the word to stop in every language that Vowtro or the company has it in.
func (c *Core) isStop(ctx context.Context, m whatsappMessage) (bool, error) {
	text := strings.ToUpper(strings.Trim(strings.TrimSpace(m.Text.Body), ".!।۔"))
	if text == "" {
		return false, nil
	}
	languages, err := c.languages(ctx)
	words := []string{"STOP", "UNSUBSCRIBE"}
	for _, l := range languages.On {
		words = append(words, strings.ToUpper(strings.TrimSpace(l.Words["wa_stop"])))
	}
	for _, built := range builtInWords {
		words = append(words, strings.ToUpper(built["wa_stop"]))
	}
	return slices.Contains(words, text), err
}

// stopWhatsApp takes back everything, and remembers the no for what was never agreed to. It works even when
// the page is closed.
func (c *Core) stopWhatsApp(ctx context.Context, s Subject, page ConsentPage) error {
	uses, _, err := c.choicesOf(ctx, s)
	if err != nil {
		return err
	}
	if len(uses) > 0 {
		if err := c.take(ctx, answer{subject: s, actor: Actor{Name: "WhatsApp"}, channel: "whatsapp", confirmed: byWhatsApp, no: uses, firm: true}); err != nil {
			return err
		}
	}
	say, _, err := c.speak(ctx, "", nil)
	if err != nil {
		return err
	}
	return c.sendWhatsApp(ctx, s, say.say("wa_stopped"), nil)
}

type choice struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (c *Core) askLanguage(ctx context.Context, s Subject, say speech, languages []string, from int) error {
	// WhatsApp shows ten choices at most, so the tenth can lead to the others.
	languages = languages[max(0, min(from, len(languages)-1)):]
	show := languages
	if len(show) > 10 {
		show = show[:9]
	}
	var choices []choice
	for _, code := range show {
		name := display.Self.Name(language.Make(code))
		if name == "" {
			name = strings.ToUpper(code)
		}
		choices = append(choices, choice{"lang|" + code, string([]rune(name)[:min(20, len([]rune(name)))])})
	}
	if left := len(languages) - len(show); left > 0 {
		choices = append(choices, choice{fmt.Sprintf("more|%s|%d", say.Language, max(0, from)+len(show)), fmt.Sprintf("… +%d", left)})
	}
	return c.sendWhatsApp(ctx, s, say.say("wa_language"), choices)
}

// askAdult opens with everything the page says on top, so that both show the same.
func (c *Core) askAdult(ctx context.Context, s Subject, say speech) error {
	notice, err := c.noticeIn(ctx, say.Language)
	if err != nil {
		return err
	}
	text := strings.Join([]string{say.say("page_intro"), say.say("free"), say.say("notice") + ": " + notice, say.say("wa_adult")}, "\n\n")
	return c.sendWhatsApp(ctx, s, text, []choice{{"adult|" + say.Language + "|yes", say.say("wa_yes")}, {"adult|" + say.Language + "|no", say.say("wa_no")}})
}

// askUse asks about one use, or ends the conversation after the last.
func (c *Core) askUse(ctx context.Context, s Subject, say speech, at int) error {
	if at >= len(say.Uses) {
		link := c.linkFor(privateLink{Kind: "choices", Subject: s, Language: say.Language})
		return c.sendWhatsApp(ctx, s, say.say("wa_saved")+"\n\n"+say.say("change")+": "+link, nil)
	}
	_, name, err := c.show(ctx, say)
	if err != nil {
		return err
	}
	u := say.Uses[at]
	id := "use|" + say.Language + "|" + u.Key + "|"
	return c.sendWhatsApp(ctx, s, "*"+u.Name+"*\n"+u.Description+"\n\n"+say.say("wa_use"),
		[]choice{{id + "yes|" + name, say.say("wa_yes")}, {id + "no|" + name, say.say("wa_no")}})
}

// sendWhatsApp answers someone who has just written, which needs no template and is free for a day.
func (c *Core) sendWhatsApp(ctx context.Context, s Subject, text string, choices []choice) error {
	settings, err := c.whatsappSettings(ctx)
	if err != nil {
		return err
	}
	if settings.Secret == nil {
		return nil
	}
	secret, err := c.whatsappSecret(settings)
	if err != nil {
		return err
	}
	type object = map[string]any
	message := object{"messaging_product": "whatsapp", "recipient_type": "individual", "to": digits(s.Phone)}
	switch {
	case len(choices) == 0:
		message["type"], message["text"] = "text", object{"body": text}
	case len(choices) <= 3:
		var buttons []object
		for _, b := range choices {
			buttons = append(buttons, object{"type": "reply", "reply": b})
		}
		message["type"] = "interactive"
		message["interactive"] = object{"type": "button", "body": object{"text": text}, "action": object{"buttons": buttons}}
	default:
		title := string([]rune(text)[:min(20, len([]rune(text)))])
		message["type"] = "interactive"
		message["interactive"] = object{"type": "list", "body": object{"text": text},
			"action": object{"button": title, "sections": []object{{"title": title, "rows": choices}}}}
	}
	return c.meta(ctx, http.MethodPost, settings.PhoneID+"/messages", secret.Token, message, nil)
}
