package core

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Section is one part of a privacy notice. Lines that start with "- " are a list.
type Section struct {
	Heading string `json:"heading"`
	Body    string `json:"body"`
}

type Notice struct {
	Version  int       `json:"version" db:"version"`
	Language string    `json:"language" db:"language"`
	Sections []Section `json:"sections" db:"sections"`
	// Translations hold the same sections in other languages.
	Translations map[string][]Section `json:"translations" db:"translations"`
	PublishedBy  string               `json:"published_by" db:"published_by"`
	PublishedAt  time.Time            `json:"published_at" db:"published_at"`
}

// languages lists those the notice can be read in, starting with the one it was written in.
func (n Notice) languages() []string {
	return append([]string{n.Language}, slices.Sorted(maps.Keys(n.Translations))...)
}

type NoticeStatus struct {
	Published *Notice `json:"published"`
	// Language is what the team writes in. Drafts say in each language what the data map says today.
	Language string               `json:"language"`
	Drafts   map[string][]Section `json:"drafts"`
	// Outdated means the map has changed since the notice was published.
	Outdated bool `json:"outdated"`
}

func (c *Core) latestNotice(ctx context.Context) (*Notice, []Section, error) {
	type row struct {
		Notice
		Drafted []Section `db:"drafted"`
	}
	n, err := one[row](ctx, c.db, `select version, language, sections, translations, drafted, published_by, published_at from notices order by version desc limit 1`)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	return &n.Notice, n.Drafted, err
}

func (c *Core) GetNotice(ctx context.Context) (NoticeStatus, error) {
	s := NoticeStatus{Drafts: map[string][]Section{}}
	published, drafted, err := c.latestNotice(ctx)
	if err != nil {
		return s, err
	}
	d, err := c.noticeDraft(ctx)
	if err != nil {
		return s, err
	}
	s.Published, s.Language = published, d.Own
	for _, code := range d.codes() {
		s.Drafts[code] = d.in(code)
	}
	s.Outdated = published != nil && !reflect.DeepEqual(drafted, d.in(published.Language))
	return s, nil
}

// NoticeURL is where people can read the notice: the company's own address first, then the one published here.
func (c *Core) NoticeURL(ctx context.Context) (string, error) {
	theme, err := c.GetTheme(ctx)
	if err != nil || theme.PrivacyURL != "" {
		return theme.PrivacyURL, err
	}
	on, err := c.ModuleOn(ctx, "notice")
	if err != nil || !on {
		return "", err
	}
	n, _, err := c.latestNotice(ctx)
	if err != nil || n == nil {
		return "", err
	}
	return c.cfg.BaseURL + "/notice", nil
}

// noticeIn is where people can read the notice in their language. The company's own page has its own way to choose one.
func (c *Core) noticeIn(ctx context.Context, language string) (string, error) {
	at, err := c.NoticeURL(ctx)
	if at == c.cfg.BaseURL+"/notice" {
		at += "?lang=" + url.QueryEscape(language)
	}
	return at, err
}

// PublicNotice is what anyone can read. Who published it is nobody else's business.
type PublicNotice struct {
	Version     int               `json:"version"`
	Language    string            `json:"language"`
	Languages   []string          `json:"languages"`
	Sections    []Section         `json:"sections"`
	Words       map[string]string `json:"words"`
	PublishedAt time.Time         `json:"published_at"`
}

func (c *Core) PublicNotice(ctx context.Context, language string) (PublicNotice, error) {
	var out PublicNotice
	n, _, err := c.latestNotice(ctx)
	if err == nil && n == nil {
		err = ErrNotFound
	}
	if err != nil {
		return out, err
	}
	t, err := c.texts(ctx)
	if err != nil {
		return out, err
	}
	out = PublicNotice{Version: n.Version, Language: n.Language, Languages: n.languages(), Sections: n.Sections, PublishedAt: n.PublishedAt}
	if s, ok := n.Translations[mainCode(language)]; ok {
		out.Language, out.Sections = mainCode(language), s
	}
	out.Words = t.whole(out.Language, partNotice, nil).only(partNotice)
	return out, nil
}

func checkSections(sections []Section) error {
	if len(sections) == 0 || len(sections) > 30 {
		return invalid("a notice needs 1 to 30 sections")
	}
	for i := range sections {
		if err := required("each heading", sections[i].Heading, 150); err != nil {
			return err
		}
		if err := required("the text under "+sections[i].Heading, sections[i].Body, 10_000); err != nil {
			return err
		}
		if slices.ContainsFunc(sections[:i], func(s Section) bool { return s.Heading == sections[i].Heading }) {
			return invalid("use the heading %q once", sections[i].Heading)
		}
	}
	return nil
}

// PublishNotice takes the notice in the team's language, and the same sections in as many others as there are.
func (c *Core) PublishNotice(ctx context.Context, actor Actor, sections []Section, translations map[string][]Section) (Notice, error) {
	var out Notice
	if err := checkSections(sections); err != nil {
		return out, err
	}
	d, err := c.noticeDraft(ctx)
	if err != nil {
		return out, err
	}
	if translations == nil {
		translations = map[string][]Section{}
	}
	for code, s := range translations {
		if code == d.Own || !slices.Contains(d.codes(), code) {
			return out, invalid("add %q under Languages before you publish the notice in it", code)
		}
		if err := checkSections(s); err != nil {
			return out, err
		}
		// Nobody should learn less because of the language they read.
		if len(s) != len(sections) {
			return out, invalid("the notice has %s, but its translation %q has %d", plural(len(sections), "section"), code, len(s))
		}
	}
	now, err := json.Marshal(sections)
	if err != nil {
		return out, err
	}
	others, err := json.Marshal(translations)
	if err != nil {
		return out, err
	}
	was, err := json.Marshal(d.in(d.Own))
	if err != nil {
		return out, err
	}
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) (err error) {
		out, err = one[Notice](ctx, tx, `insert into notices (language, sections, translations, drafted, published_by) values ($1, $2, $3, $4, $5)
			returning version, language, sections, translations, published_by, published_at`, d.Own, now, others, was, actor.Name)
		if err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "notice.published", "Privacy notice published",
			map[string]any{"version": out.Version, "language": d.Own, "sections": sections, "translations": translations})
	})
	return out, err
}

// kindsIn names the kinds of personal data among a system's fields in plain words.
func kindsIn(fields []string, words map[string]string) []string {
	var out []string
	for _, f := range fields {
		column := f[strings.LastIndex(f, ".")+1:]
		kind := strings.ReplaceAll(column, "_", " ")
		if p := looksPersonal(column); p != nil {
			kind = words["draft_"+p.kind]
		} else if column == "name" {
			kind = words["draft_name"]
		}
		if !slices.Contains(out, kind) {
			out = append(out, kind)
		}
	}
	slices.Sort(out)
	return out
}

func list(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return "- " + strings.Join(items, "\n- ")
}

// fullStops are for the languages that do not end a sentence with a dot.
var fullStops = map[string]string{"hi": "।", "bn": "।", "pa": "।", "or": "।", "as": "।", "ur": "۔"}

// noticeDraft holds what the company really does, so a notice can say it in any language.
type noticeDraft struct {
	texts
	laws       laws
	systems    []SystemRow
	vendors    []Vendor
	controller Controller
	contact    string
	cookies    bool
	// requests and choices are the addresses of those pages, if they are open.
	requests, choices string
}

func (c *Core) noticeDraft(ctx context.Context) (noticeDraft, error) {
	var d noticeDraft
	theme, err := c.GetTheme(ctx)
	if err != nil {
		return d, err
	}
	d.contact = theme.Contact
	if d.texts, err = c.texts(ctx); err != nil {
		return d, err
	}
	if d.laws, err = c.laws(ctx); err != nil {
		return d, err
	}
	if d.systems, err = c.ListSystems(ctx); err != nil {
		return d, err
	}
	if d.laws.gdpr {
		if d.controller, err = c.GetController(ctx); err != nil {
			return d, err
		}
	}
	on := map[string]bool{}
	for _, m := range []string{"vendors", "cookies", "public_form", "consent"} {
		if on[m], err = c.ModuleOn(ctx, m); err != nil {
			return d, err
		}
	}
	d.cookies = on["cookies"]
	if on["vendors"] {
		if d.vendors, err = c.ListVendors(ctx); err != nil {
			return d, err
		}
	}
	if on["public_form"] {
		d.requests = c.cfg.BaseURL + "/request"
	}
	if on["consent"] {
		page, err := c.consentPage(ctx)
		if err != nil {
			return d, err
		}
		if page.Open {
			d.choices = c.cfg.BaseURL + "/choices"
		}
	}
	return d, nil
}

// in writes a notice from the data map, so it says what the company really does. A person has to read it
// before it is published. What the team typed on other screens stays in the team's language.
func (d noticeDraft) in(language string) []Section {
	var keys []string
	for _, p := range d.purposes {
		keys = append(keys, p.Key)
	}
	s := d.whole(language, partDraft, keys)
	say := func(key string, fill ...string) string {
		return strings.NewReplacer(fill...).Replace(s.Words["draft_"+key])
	}
	stop := "."
	if mark, ok := fullStops[language]; ok {
		stop = mark
	}
	var uses, kept []string
	for _, p := range d.purposes {
		var fields []string
		for _, sys := range d.systems {
			if slices.Contains(sys.Purposes, p.Key) {
				fields = append(fields, sys.DataFields...)
			}
		}
		u, _ := s.use(p.Key)
		line := u.Name
		if u.Description != "" {
			line += ": " + strings.TrimRight(u.Description, ".।۔")
		}
		if kinds := kindsIn(fields, s.Words); len(kinds) > 0 {
			line += stop + " " + say("data", "{kinds}", strings.Join(kinds, ", "))
		}
		line += stop
		if d.laws.gdpr && p.LegalBasis != "" {
			line += " " + say("why_"+p.LegalBasis)
			if p.BasisNote != "" {
				line += ": " + strings.TrimSuffix(p.BasisNote, ".")
			}
			line += stop
		}
		uses = append(uses, line)
	}
	for _, sys := range d.systems {
		if sys.Retention == "" {
			continue
		}
		name := sys.Description
		if name == "" {
			name = sys.Name
		}
		kept = append(kept, name+": "+strings.TrimSuffix(sys.Retention, ".")+".")
	}
	who := say("who_text")
	for _, part := range [][2]string{{"our_name", d.controller.Name}, {"our_address", d.controller.Address}, {"our_contact", d.controller.Contact},
		{"our_officer", d.controller.Officer}, {"our_representative", d.controller.Representative}} {
		if part[1] != "" {
			who += "\n" + say(part[0], "{text}", strings.TrimSuffix(part[1], "."))
		}
	}
	out := []Section{{say("who"), who}}
	if len(uses) > 0 {
		out = append(out, Section{say("uses"), list(uses)})
	}
	if len(kept) > 0 {
		out = append(out, Section{say("kept"), list(kept)})
	}
	if len(d.vendors) > 0 {
		var shared []string
		for _, v := range d.vendors {
			shared = append(shared, v.sentence(language, d.laws.gdpr))
		}
		out = append(out, Section{say("shared"), say("shared_text") + "\n" + list(shared)})
	}
	if d.cookies {
		var groups []string
		for _, key := range d.categories {
			groups = append(groups, s.Words["cookies_"+key]+": "+s.Words["cookies_"+key+"_text"])
		}
		out = append(out, Section{say("cookies"), say("cookies_text") + "\n" + list(groups)})
	}
	rights := say("choices_text")
	if d.laws.gdpr {
		rights += "\n" + say("choices_gdpr") + "\n" + say("choices_object")
	}
	if d.requests != "" {
		rights += "\n" + say("request", "{url}", d.requests)
	}
	if d.choices != "" {
		rights += "\n" + say("see", "{url}", d.choices)
	}
	contact := say("contact_text")
	if d.contact != "" {
		contact = say("contact_at", "{contact}", d.contact)
	}
	if d.laws.gdpr {
		contact += " " + say("contact_eu")
	}
	if d.laws.dpdp {
		contact += " " + say("contact_in")
	}
	return append(out, Section{say("choices"), rights}, Section{say("contact"), contact})
}

// sentence tells people about a company that handles their data. Only English gets the words in between,
// because the team's own text would not fit into a sentence in another language.
func (v Vendor) sentence(language string, gdpr bool) string {
	r := v.recipient()
	if language != "en" {
		parts := []string{v.Purpose, v.DataShared}
		if gdpr && r.Outside {
			parts = append(parts, r.Country, r.Safeguard)
		}
		if parts = slices.DeleteFunc(parts, func(s string) bool { return s == "" }); len(parts) == 0 {
			return v.Name
		}
		return v.Name + ": " + strings.Join(parts, "; ")
	}
	line := v.Name
	if v.Purpose != "" {
		line += ", for " + v.Purpose
	}
	if v.DataShared != "" {
		line += ". They receive " + v.DataShared
	}
	line += "."
	if gdpr && r.Outside {
		line += " They handle it in " + withArticle(r.Country)
		if r.Safeguard != "" {
			line += ", where it is protected by " + r.Safeguard
		}
		line += "."
	}
	return line
}
