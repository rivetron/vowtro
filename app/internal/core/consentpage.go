package core

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"rsc.io/qr"

	"github.com/rivetron/vowtro/internal/crypt"
)

// ConsentPage is what the company asks people.
type ConsentPage struct {
	// Open lets people answer. Links that were sent earlier work either way, so consent can always be taken back.
	Open     bool     `json:"open"`
	Purposes []string `json:"purposes"`
}

func (c *Core) consentPage(ctx context.Context) (ConsentPage, error) {
	return getSetting(ctx, c, "consent_page", ConsentPage{Purposes: []string{}})
}

// wording is what a person reads before answering. Its hash goes with the answer.
type wording struct {
	Language  string    `json:"language"`
	Title     string    `json:"title"`
	Intro     string    `json:"intro"`
	Free      string    `json:"free"`
	Adult     string    `json:"adult"`
	Uses      []UseText `json:"uses"`
	NoticeURL string    `json:"notice_url"`
	// Notice is the version of the notice, if it is published here.
	Notice int `json:"notice"`
}

// version names the notice in a consent record.
func (w wording) version() string {
	if w.Notice > 0 {
		return fmt.Sprint(w.Notice)
	}
	return string([]rune(w.NoticeURL)[:min(100, utf8.RuneCountInString(w.NoticeURL))])
}

// show keeps the words a person is about to read, and returns the name they are kept under.
func (c *Core) show(ctx context.Context, s speech) (wording, string, error) {
	w := wording{Language: s.Language, Title: s.Words["page_title"], Intro: s.Words["page_intro"], Free: s.Words["free"],
		Adult: s.Words["adult"], Uses: s.Uses}
	var err error
	if w.NoticeURL, err = c.noticeIn(ctx, s.Language); err != nil {
		return w, "", err
	}
	if strings.HasPrefix(w.NoticeURL, c.cfg.BaseURL+"/notice?") {
		n, _, err := c.latestNotice(ctx)
		if err != nil {
			return w, "", err
		}
		w.Notice = n.Version
	}
	b, err := json.Marshal(w)
	if err != nil {
		return w, "", err
	}
	hash := crypt.Hash(string(b))
	_, err = c.db.Exec(ctx, `insert into consent_wordings (hash, content) values ($1, $2) on conflict do nothing`, hash, b)
	return w, hex.EncodeToString(hash), err
}

var errWording = invalid("we do not know which words this person read; load the questions again")

// shown finds words that people have really been shown, and checks that they cover some uses.
func (c *Core) shown(ctx context.Context, name string, uses []string) (wording, []byte, error) {
	var w wording
	hash, err := hex.DecodeString(name)
	if err != nil {
		return w, nil, errWording
	}
	err = c.db.QueryRow(ctx, `select content from consent_wordings where hash = $1`, hash).Scan(&w)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, nil, errWording
	}
	for _, key := range uses {
		if !slices.ContainsFunc(w.Uses, func(u UseText) bool { return u.Key == key }) {
			return w, nil, errWording
		}
	}
	return w, hash, err
}

// Questions is what the public pages and the website form need to ask.
type Questions struct {
	Language  string            `json:"language"`
	Languages []string          `json:"languages"`
	Words     map[string]string `json:"words"`
	Uses      []UseText         `json:"uses"`
	Wording   string            `json:"wording"`
	NoticeURL string            `json:"notice_url"`
	Mark      bool              `json:"mark"`
	// ByEmail says whether an address can be confirmed. WhatsApp is a link to the company's chat, if there is one.
	ByEmail  bool   `json:"by_email"`
	WhatsApp string `json:"whatsapp"`
}

func (c *Core) questions(ctx context.Context, language string, keys []string) (Questions, error) {
	q, s, err := c.words(ctx, language, keys)
	if err != nil {
		return q, err
	}
	w, name, err := c.show(ctx, s)
	q.Uses, q.Wording, q.NoticeURL = s.Uses, name, w.NoticeURL
	if q.Uses == nil {
		q.Uses = []UseText{}
	}
	return q, err
}

// words are what a page says around the questions.
func (c *Core) words(ctx context.Context, language string, keys []string) (Questions, speech, error) {
	var q Questions
	s, offered, err := c.speak(ctx, language, keys)
	if err != nil {
		return q, s, err
	}
	plan, err := c.GetPlan(ctx)
	if err != nil {
		return q, s, err
	}
	wa, err := c.whatsappSettings(ctx)
	return Questions{Language: s.Language, Languages: offered, Words: s.only(partConsent), Uses: []UseText{}, Mark: plan.Plan.ConsentMark,
		ByEmail: c.cfg.SMTPAddr != "", WhatsApp: wa.link(s.Words["wa_start"])}, s, err
}

// OpenWords is for the page where people ask for their own link. It works when the consent page is closed.
func (c *Core) OpenWords(ctx context.Context, language string) (Questions, error) {
	q, s, err := c.words(ctx, language, nil)
	if err == nil {
		q.NoticeURL, err = c.noticeIn(ctx, s.Language)
	}
	return q, err
}

var errPageClosed = &Error{Status: 404, Message: "this page is closed"}

// OpenPage is the consent page that anyone can visit.
func (c *Core) OpenPage(ctx context.Context, language string) (Questions, error) {
	page, err := c.consentPage(ctx)
	if err != nil {
		return Questions{}, err
	}
	if !page.Open {
		return Questions{}, errPageClosed
	}
	return c.questions(ctx, language, page.Purposes)
}

// ConsentPageStatus is what the team sees while setting the page up.
type ConsentPageStatus struct {
	Page ConsentPage `json:"page"`
	// Languages lists those that are ready, the first one first. Unfinished lists the others that are on.
	Languages  []string `json:"languages"`
	Unfinished []string `json:"unfinished"`
	Link       string   `json:"link"`
	QR         string   `json:"qr"`
	NoticeURL  string   `json:"notice_url"`
	ByEmail    bool     `json:"by_email"`
}

func (c *Core) GetConsentPage(ctx context.Context) (ConsentPageStatus, error) {
	out := ConsentPageStatus{Unfinished: []string{}, Link: c.cfg.BaseURL + "/agree", ByEmail: c.cfg.SMTPAddr != ""}
	var err error
	if out.Page, err = c.consentPage(ctx); err != nil {
		return out, err
	}
	t, err := c.texts(ctx)
	if err != nil {
		return out, err
	}
	_, out.Languages = t.pick("", partConsent, out.Page.Purposes)
	for _, code := range t.codes() {
		if !slices.Contains(out.Languages, code) {
			out.Unfinished = append(out.Unfinished, code)
		}
	}
	if out.NoticeURL, err = c.NoticeURL(ctx); err != nil {
		return out, err
	}
	out.QR, err = qrImage(out.Link)
	return out, err
}

// askable checks that people can be asked about these uses.
func (c *Core) askable(ctx context.Context, keys []string) ([]Purpose, error) {
	all, err := c.ListPurposes(ctx)
	if err != nil {
		return nil, err
	}
	var out []Purpose
	for i, key := range keys {
		at := slices.IndexFunc(all, func(p Purpose) bool { return p.Key == key })
		if at < 0 || slices.Contains(keys[:i], key) {
			return nil, invalid("there is no purpose called %q, or it is there twice", key)
		}
		p := all[at]
		if p.LegalBasis != "" && p.LegalBasis != "consent" {
			return nil, invalid("%s does not rest on consent, so do not ask for it: a person who says no would expect it to stop", p.Name)
		}
		out = append(out, p)
	}
	return out, nil
}

// described checks that people can read what each use means.
func described(uses []Purpose) error {
	for _, u := range uses {
		if u.Description == "" || utf8.RuneCountInString(u.Description) > 400 {
			return invalid("say in the data map what %s means, in 400 characters at most; people have to know what they agree to", u.Name)
		}
	}
	return nil
}

func (c *Core) SetConsentPage(ctx context.Context, actor Actor, p ConsentPage) error {
	if len(p.Purposes) > 20 {
		return invalid("ask about 20 uses at most")
	}
	uses, err := c.askable(ctx, p.Purposes)
	if err != nil {
		return err
	}
	if p.Open {
		if len(uses) == 0 {
			return invalid("choose at least one use to ask about")
		}
		if err := described(uses); err != nil {
			return err
		}
		t, err := c.texts(ctx)
		if err != nil {
			return err
		}
		// A language that comes first but is not ready would hide the page from most people.
		if _, missing := t.in(t.On[0], partConsent, p.Purposes); len(missing) > 0 {
			return invalid("the first language is not finished yet; add what it lacks under Languages")
		}
		url, err := c.NoticeURL(ctx)
		if err != nil {
			return err
		}
		if url == "" {
			return invalid("publish a privacy notice first; people have to be able to read it before they answer")
		}
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if err := putSetting(ctx, tx, "consent_page", p); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "consent_page.changed", "Consent page saved", map[string]any{"open": p.Open, "purposes": p.Purposes})
	})
}

// qrImage draws a QR code that an <img> can show.
func qrImage(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG()), nil
}
