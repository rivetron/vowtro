package core

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// A text that is missing, too long or without its placeholder would only show up on a page in a language
// that few of us read.
func TestBuiltInWords(t *testing.T) {
	blank := regexp.MustCompile(`\{\w+\}`)
	blanks := func(s string) []string { out := blank.FindAllString(s, -1); slices.Sort(out); return out }
	english := builtInWords["en"]
	if len(builtInWords) != 20 {
		t.Errorf("%d languages", len(builtInWords))
	}
	for code, words := range builtInWords {
		if len(words) != len(english) {
			t.Errorf("%s has %d texts, English has %d", code, len(words), len(english))
		}
		for key, text := range english {
			own, limit := words[key], wordLimit
			if n, ok := wordLimits[key]; ok {
				limit = n
			}
			switch {
			case strings.TrimSpace(own) == "":
				t.Errorf("%s: %s is missing", code, key)
			case !slices.Equal(blanks(own), blanks(text)):
				t.Errorf("%s: %s has other placeholders: %q", code, key, own)
			case utf8.RuneCountInString(own) > limit:
				t.Errorf("%s: %s is longer than %d", code, key, limit)
			}
		}
		if !strings.Contains(words["wa_saved"], "STOP") {
			t.Errorf("%s: does not say which word takes everything back", code)
		}
		if !strings.Contains(words["pick_one"], words["none"]) {
			t.Errorf("%s: names another button than the one on the page", code)
		}
	}
}
