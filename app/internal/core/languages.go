package core

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Language is one that people can read the public pages in.
type Language struct {
	Code string `json:"code"`
	// Words and Uses are the company's own. What they leave out comes from Vowtro, where Vowtro has it.
	Words map[string]string  `json:"words"`
	Uses  map[string]UseText `json:"uses"`
}

type Languages struct {
	// Own is what the team writes in: the purposes, the cookie banner and the first version of the notice.
	Own string `json:"own"`
	// On lists the languages in the order people see them. The first is used when someone has not chosen.
	On []Language `json:"on"`
}

func defaultLanguages() Languages { return Languages{Own: "en", On: []Language{{Code: "en"}}} }

func (l Languages) codes() []string {
	var out []string
	for _, x := range l.On {
		out = append(out, x.Code)
	}
	return out
}

func (c *Core) languages(ctx context.Context) (Languages, error) {
	return getSetting(ctx, c, "languages", defaultLanguages())
}

var languageCode = regexp.MustCompile(`^[a-z]{2,3}$`)

// wordLimits are for words that WhatsApp cuts off or refuses. Others may have 600 characters.
var wordLimits = map[string]int{"wa_yes": 20, "wa_no": 20, "wa_stop": 20, "wa_language": 20}

const wordLimit = 600

// The pages that people read. A language is offered on each one that it has all the words for.
const (
	partConsent = "consent"
	partForm    = "form"
	partCookies = "cookies"
	partNotice  = "policy"
	partDraft   = "draft"
	partFile    = "file"
)

// partOf says which page needs a word. An empty answer means all of them.
func partOf(key string) string {
	if slices.Contains([]string{"email", "notice", "language", "too_many", "failed"}, key) {
		return ""
	}
	prefix, _, _ := strings.Cut(key, "_")
	if slices.Contains([]string{partForm, partCookies, partNotice, partDraft, partFile}, prefix) {
		return prefix
	}
	return partConsent
}

// texts is all that the public pages need to speak.
type texts struct {
	Languages
	company    string
	purposes   []Purpose
	categories []string
	// written holds what the team changed on other screens, in its own language. Vowtro's translations no longer
	// say the same as those.
	written map[string]string
}

func (c *Core) texts(ctx context.Context) (texts, error) {
	t := texts{written: map[string]string{}}
	var err error
	if t.Languages, err = c.languages(ctx); err != nil {
		return t, err
	}
	if t.purposes, err = c.ListPurposes(ctx); err != nil {
		return t, err
	}
	theme, err := c.GetTheme(ctx)
	if err != nil {
		return t, err
	}
	b, err := c.GetBanner(ctx)
	if err != nil {
		return t, err
	}
	put := func(key, text string) {
		if text != builtInWords["en"][key] {
			t.written[key] = text
		}
	}
	t.company = theme.Name
	put("form_intro", theme.FormIntro)
	put("cookies_title", b.Title)
	put("cookies_text", b.Text)
	for _, cat := range b.Categories {
		t.categories = append(t.categories, cat.Key)
		put("cookies_"+cat.Key, cat.Name)
		put("cookies_"+cat.Key+"_text", cat.Description)
	}
	return t, nil
}

// needs says whether a page cannot do without a word.
func (t texts) needs(part, key string) bool {
	if p := partOf(key); p != part && p != "" {
		return false
	}
	cat := strings.TrimSuffix(strings.TrimPrefix(key, "cookies_"), "_text")
	return !slices.Contains(bannerKeys, cat) || slices.Contains(t.categories, cat)
}

// in puts the words of a language together, and lists what is still missing to show a page about these uses.
func (t texts) in(l Language, part string, uses []string) (speech, []string) {
	s := speech{Language: l.Code, Words: map[string]string{}}
	var missing []string
	for key := range builtInWords["en"] {
		text := builtInWords[l.Code][key]
		written, changed := t.written[key]
		switch own := strings.TrimSpace(l.Words[key]); {
		case changed && (l.Code == t.Own || written == ""):
			s.Words[key] = written
			continue
		case own != "":
			text = own
		case changed && key != "form_intro":
			// Our introduction to the form is true for every company. The rest may say something else by now.
			text = ""
		}
		s.Words[key] = strings.ReplaceAll(text, "{company}", t.company)
		if text == "" && t.needs(part, key) {
			missing = append(missing, key)
		}
	}
	for _, key := range uses {
		i := slices.IndexFunc(t.purposes, func(p Purpose) bool { return p.Key == key })
		if i < 0 {
			continue
		}
		p, u := t.purposes[i], l.Uses[key]
		u.Key = key
		if l.Code != t.Own && (strings.TrimSpace(u.Name) == "" || strings.TrimSpace(u.Description) == "" && part == partConsent) {
			missing = append(missing, "use:"+key)
		}
		if strings.TrimSpace(u.Name) == "" {
			u.Name = p.Name
		}
		if strings.TrimSpace(u.Description) == "" {
			u.Description = p.Description
		}
		s.Uses = append(s.Uses, u)
	}
	slices.Sort(missing)
	return s, missing
}

// pick finds the words for a page, and lists the languages that have all of them. If none has, it falls back to
// English, because taking consent back must never depend on a translation.
func (t texts) pick(language, part string, uses []string) (speech, []string) {
	var out speech
	language = mainCode(language)
	offered := []string{}
	for _, l := range t.On {
		s, missing := t.in(l, part, uses)
		if part == partForm {
			// A purpose that has no name in this language yet must not keep people from asking for their data.
			missing = slices.DeleteFunc(missing, func(k string) bool { return strings.HasPrefix(k, "use:") })
		}
		if len(missing) > 0 {
			continue
		}
		if len(offered) == 0 || l.Code == language {
			out = s
		}
		offered = append(offered, l.Code)
	}
	if len(offered) > 0 {
		return out, offered
	}
	return t.whole("en", part, uses), []string{"en"}
}

// whole fills what a language lacks with English, for pages that are worth reading all the same.
func (t texts) whole(language, part string, uses []string) speech {
	l := Language{Code: language}
	if i := slices.Index(t.codes(), language); i >= 0 {
		l = t.On[i]
	}
	s, _ := t.in(l, part, uses)
	for key, text := range s.Words {
		if text != "" {
			continue
		}
		if text = t.written[key]; text == "" {
			text = strings.ReplaceAll(builtInWords["en"][key], "{company}", t.company)
		}
		s.Words[key] = text
	}
	return s
}

// mainCode turns en-GB into en.
func mainCode(language string) string {
	code, _, _ := strings.Cut(strings.ToLower(language), "-")
	return code
}

// speak finds what the consent page, its emails and WhatsApp say about some uses.
func (c *Core) speak(ctx context.Context, language string, uses []string) (speech, []string, error) {
	t, err := c.texts(ctx)
	if err != nil {
		return speech{}, nil, err
	}
	s, offered := t.pick(language, partConsent, uses)
	return s, offered, nil
}

// LanguagesStatus is what the team sees while setting the languages up.
type LanguagesStatus struct {
	Languages
	// BuiltIn holds the words that come with Vowtro, for English and the languages that are on.
	BuiltIn map[string]map[string]string `json:"built_in"`
	// Ready lists every language that comes with Vowtro.
	Ready   []string          `json:"ready"`
	Written map[string]string `json:"written"`
	// Missing lists what each page lacks in each language. A use is written as use:marketing.
	Missing map[string]map[string][]string `json:"missing"`
	// Notice lists the languages that the published notice can be read in.
	Notice []string `json:"notice"`
}

func (c *Core) GetLanguages(ctx context.Context) (LanguagesStatus, error) {
	out := LanguagesStatus{BuiltIn: map[string]map[string]string{"en": builtInWords["en"]}, Missing: map[string]map[string][]string{}, Notice: []string{}}
	t, err := c.texts(ctx)
	if err != nil {
		return out, err
	}
	page, err := c.consentPage(ctx)
	if err != nil {
		return out, err
	}
	n, _, err := c.latestNotice(ctx)
	if err != nil {
		return out, err
	}
	if n != nil {
		out.Notice = n.languages()
	}
	out.Languages, out.Written = t.Languages, t.written
	for code := range builtInWords {
		out.Ready = append(out.Ready, code)
	}
	slices.Sort(out.Ready)
	var all []string
	for _, p := range t.purposes {
		all = append(all, p.Key)
	}
	for _, l := range t.On {
		if words, ok := builtInWords[l.Code]; ok {
			out.BuiltIn[l.Code] = words
		}
		parts := map[string][]string{}
		for part, uses := range map[string][]string{partConsent: page.Purposes, partForm: all, partCookies: nil, partNotice: nil} {
			if _, missing := t.in(l, part, uses); len(missing) > 0 {
				parts[part] = missing
			}
		}
		out.Missing[l.Code] = parts
	}
	return out, nil
}

func (c *Core) SetLanguages(ctx context.Context, actor Actor, in Languages) error {
	if len(in.On) == 0 || len(in.On) > 40 {
		return invalid("choose 1 to 40 languages")
	}
	for i, l := range in.On {
		if !languageCode.MatchString(l.Code) || slices.Contains(in.codes()[:i], l.Code) {
			return invalid("each language needs a code of its own, such as hi")
		}
		for key, text := range l.Words {
			if _, ok := builtInWords["en"][key]; !ok {
				return invalid("unknown text %q", key)
			}
			limit := wordLimit
			if n, ok := wordLimits[key]; ok {
				limit = n
			}
			if utf8.RuneCountInString(text) > limit {
				return invalid("“%s” is too long; %d characters are allowed", builtInWords["en"][key], limit)
			}
		}
		for _, u := range l.Uses {
			if utf8.RuneCountInString(u.Name) > 100 || utf8.RuneCountInString(u.Description) > 400 {
				return invalid("the name or description of a use is too long")
			}
		}
	}
	if !slices.Contains(in.codes(), in.Own) {
		return invalid("the language your team writes in has to be one of them")
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if err := putSetting(ctx, tx, "languages", in); err != nil {
			return err
		}
		// The whole text goes into the evidence, so an answer can be matched to what the person read.
		return c.record(ctx, tx, actor, "", "languages.changed", "Languages saved: "+strings.Join(in.codes(), ", "), map[string]any{"languages": in})
	})
}

// RequestForm is what the public request form says.
type RequestForm struct {
	Language  string            `json:"language"`
	Languages []string          `json:"languages"`
	Words     map[string]string `json:"words"`
	Purposes  []UseName         `json:"purposes"`
	NoticeURL string            `json:"notice_url"`
}

// UseName leaves out everything the form does not show. The legal notes are for the team.
type UseName struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

func (c *Core) GetRequestForm(ctx context.Context, language string) (RequestForm, error) {
	out := RequestForm{Purposes: []UseName{}}
	t, err := c.texts(ctx)
	if err != nil {
		return out, err
	}
	var all []string
	for _, p := range t.purposes {
		all = append(all, p.Key)
	}
	s, offered := t.pick(language, partForm, all)
	for _, u := range s.Uses {
		out.Purposes = append(out.Purposes, UseName{u.Key, u.Name})
	}
	out.Language, out.Languages, out.Words = s.Language, offered, s.only(partForm)
	out.NoticeURL, err = c.noticeIn(ctx, s.Language)
	return out, err
}
