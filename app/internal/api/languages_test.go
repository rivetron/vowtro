package api

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/rivetron/vowtro/internal/core"
)

func codes(v any) []string {
	var out []string
	for _, c := range v.([]any) {
		out = append(out, c.(string))
	}
	return out
}

func TestLanguageSettings(t *testing.T) {
	a, _ := asking(t)
	one := func(l map[string]any) map[string]any {
		return map[string]any{"own": "en", "on": []any{map[string]any{"code": "en"}, l}}
	}
	for _, c := range []struct {
		why string
		in  map[string]any
	}{
		{"1 to 40", map[string]any{"own": "en"}},
		{"code of its own", one(map[string]any{"code": "../x"})},
		{"code of its own", one(map[string]any{"code": "en"})},
		{"has to be one of them", map[string]any{"own": "fr", "on": []any{map[string]any{"code": "en"}}}},
		{"unknown text", one(map[string]any{"code": "fr", "words": map[string]string{"nothing": "x"}})},
		{"too long", one(map[string]any{"code": "fr", "words": map[string]string{"wa_yes": strings.Repeat("y", 21)}})},
		{"use is too long", one(map[string]any{"code": "fr", "uses": map[string]any{"marketing": map[string]any{"name": strings.Repeat("y", 101)}}})},
	} {
		a.admin.refused(400, c.why, "PUT", "/languages", c.in)
	}

	// A language is offered where it is finished, and only there.
	s := a.admin.ok("PUT", "/languages", languages(
		map[string]any{"code": "ja", "words": map[string]string{"save": "保存"}},
		map[string]any{"code": "fr"}))
	missing := s["missing"].(map[string]any)
	if ja := missing["ja"].(map[string]any); len(ja["consent"].([]any)) < 40 || len(ja["cookies"].([]any)) < 10 || len(ja["form"].([]any)) < 15 {
		t.Fatalf("missing in Japanese: %v", ja)
	}
	if fr := missing["fr"].(map[string]any); !slices.Equal(codes(fr["consent"]), []string{"use:marketing", "use:support"}) || fr["cookies"] != nil {
		t.Fatalf("missing in French: %v", fr)
	}
	reader := a.client()
	for path, want := range map[string][]string{"/public/consent": {"en", "hi"}, "/public/form": {"en", "hi", "fr"}, "/public/banner": {"en", "hi", "fr"}} {
		q := reader.ok("GET", path+"?lang=ja", nil)
		if q["language"] != "en" || !slices.Equal(codes(q["languages"]), want) {
			t.Errorf("%s offers %v and shows %v", path, q["languages"], q["language"])
		}
	}
	// Browsers and web pages often name the country too.
	if f := reader.ok("GET", "/public/form?lang=fr-CA", nil); f["language"] != "fr" || f["words"].(map[string]any)["form_send"] == "Send request" {
		t.Fatalf("French form: %v", f)
	}
}

// What the team writes itself is not what the ready translations say.
func TestOwnTextsNeedTheirOwnTranslation(t *testing.T) {
	a := start(t, nil).connect()
	on := func(words map[string]string) map[string]any {
		return a.admin.ok("PUT", "/languages", map[string]any{"own": "en", "on": []any{map[string]any{"code": "en"}, map[string]any{"code": "de", "words": words}}})
	}
	on(nil)
	b := a.banner()
	b["title"] = "Biscuits at Shopwell"
	a.admin.ok("PUT", "/banner", b)
	get := func(lang string) map[string]any { return a.client().ok("GET", "/public/banner?lang="+lang, nil) }
	if g := get("de"); g["language"] != "en" || g["title"] != "Biscuits at Shopwell" {
		t.Fatalf("a translation that says something else was shown: %v", g["title"])
	}
	if left := a.admin.ok("GET", "/banner", nil)["unfinished"]; !slices.Equal(codes(left), []string{"de"}) {
		t.Fatalf("the team is not told: %v", left)
	}
	on(map[string]string{"cookies_title": "Kekse bei Shopwell"})
	g := get("de")
	if g["language"] != "de" || g["title"] != "Kekse bei Shopwell" || g["words"].(map[string]any)["cookies_accept"] == "Accept all" {
		t.Fatalf("German banner: %v", g)
	}
	for _, c := range g["categories"].([]any) {
		if c := c.(map[string]any); c["key"] == "necessary" && c["name"] == "Necessary" {
			t.Fatal("the categories are in English")
		}
	}
	// A team that writes in German needs an English version, not the other way round.
	a.admin.ok("PUT", "/languages", map[string]any{"own": "de", "on": []any{map[string]any{"code": "de"}, map[string]any{"code": "en"}}})
	if g := get("en"); g["language"] != "de" || g["title"] != "Biscuits at Shopwell" {
		t.Fatalf("own language: %v", g)
	}
}

func TestNoticeInOtherLanguages(t *testing.T) {
	a, in := asking(t)
	var n core.NoticeStatus
	_, body := a.admin.raw("GET", "/api/v1/notice", nil)
	must(t, json.Unmarshal(body, &n))
	hindi := n.Drafts["hi"]
	if n.Language != "en" || len(hindi) != len(n.Drafts["en"]) || hindi[0].Heading == n.Drafts["en"][0].Heading {
		t.Fatalf("Hindi draft: %+v", hindi)
	}
	if all := string(mustJSON(t, hindi)); !strings.Contains(all, "ऑफ़र: ईमेल से ऑफ़र") || strings.Contains(all, "We use") || strings.Contains(all, "{url}") {
		t.Fatalf("Hindi draft: %s", all)
	}
	publish := func(translations map[string]any) map[string]any {
		return map[string]any{"sections": n.Drafts["en"], "translations": translations}
	}
	a.admin.refused(400, "but its translation", "POST", "/notice", publish(map[string]any{"hi": hindi[1:]}))
	a.admin.refused(400, "under Languages", "POST", "/notice", publish(map[string]any{"ta": hindi}))
	a.admin.ok("POST", "/notice", publish(map[string]any{"hi": hindi}))
	reader := a.client()
	p := reader.ok("GET", "/public/notice?lang=hi", nil)
	if p["language"] != "hi" || p["sections"].([]any)[0].(map[string]any)["heading"] != hindi[0].Heading || !slices.Equal(codes(p["languages"]), []string{"en", "hi"}) {
		t.Fatalf("Hindi notice: %v", p)
	}
	if p := reader.ok("GET", "/public/notice?lang=ta", nil); p["language"] != "en" {
		t.Fatalf("Tamil reader got %v", p["language"])
	}
	// Everything that points at the notice opens it in the reader's language.
	q := reader.ok("GET", "/public/consent?lang=hi", nil)
	if q["notice_url"] != "http://vowtro.test/notice?lang=hi" {
		t.Fatalf("link: %v", q["notice_url"])
	}
	reader.ok("POST", "/public/consent", map[string]any{"email": "hina@example.com", "wording": q["wording"], "yes": []string{"marketing"}, "adult": true})
	token := in.token(t, "hina@example.com", 1)
	if p := a.client().ok("POST", "/public/consent/open", map[string]any{"token": token}); p["language"] != "hi" {
		t.Fatalf("the private link opened in %v", p["language"])
	}
}

func TestBannerChoiceKeepsTheLanguage(t *testing.T) {
	a := start(t, nil).connect()
	b := a.banner()
	b["sites"] = []string{"https://shop.example"}
	a.admin.ok("PUT", "/banner", b)
	for _, lang := range []string{"hi", "<script>"} {
		c := string(mustJSON(t, map[string]any{"visitor": visitor, "action": "accept", "allowed": []string{"analytics"}, "version": 1, "language": lang}))
		if status, _, _ := a.from("https://shop.example", "POST", "/api/v1/public/banner/choices", c); status != 200 {
			t.Fatalf("%s: status %d", lang, status)
		}
	}
	if l := a.admin.list("/banner/choices"); len(l) != 2 || l[0]["language"] != "" || l[1]["language"] != "hi" {
		t.Fatalf("choices: %v", l)
	}
}
