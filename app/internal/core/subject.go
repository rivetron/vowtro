package core

import (
	"encoding/json"
	"net/mail"
	"strings"

	"github.com/rivetron/vowtro/internal/connector"
)

type Subject = connector.Subject

var identities = []string{"email", "phone", "external_id"}

func checkSubject(s Subject) (Subject, error) {
	s = s.Normalize()
	if s == (Subject{}) {
		return s, invalid("give at least one of email, phone or external_id")
	}
	if s.Email != "" {
		if a, err := mail.ParseAddress(s.Email); err != nil || a.Address != s.Email || len(s.Email) > 254 {
			return s, invalid("the email address is not valid")
		}
	}
	if s.Phone != "" && (len(s.Phone) < 6 || len(s.Phone) > 20) {
		return s, invalid("the phone number is not valid")
	}
	if len(s.ExternalID) > 200 {
		return s, invalid("external_id is too long")
	}
	return s, nil
}

func (c *Core) subjectHashes(s Subject) [][]byte {
	var out [][]byte
	for _, id := range identities {
		if v := s.Get(id); v != "" {
			out = append(out, c.keys.SubjectHash(id+":"+v))
		}
	}
	return out
}

// mask keeps enough for a colleague to recognise the request and too little to identify the person.
func mask(s Subject) string {
	switch {
	case s.Email != "":
		name, domain, _ := strings.Cut(s.Email, "@")
		return string([]rune(name)[:1]) + "***@" + domain
	case s.Phone != "":
		return "***" + s.Phone[len(s.Phone)-3:]
	}
	r := []rune(s.ExternalID)
	return "ID " + string(r[:min(2, len(r))]) + "***"
}

func (c *Core) sealSubject(s Subject) []byte {
	b, _ := json.Marshal(s)
	return c.keys.Seal("subject", b)
}

func (c *Core) openSubject(sealed []byte) (Subject, error) {
	b, err := c.keys.Open("subject", sealed)
	if err != nil {
		return Subject{}, err
	}
	return readSubject(b)
}

func readSubject(b []byte) (Subject, error) {
	var s Subject
	err := json.Unmarshal(b, &s)
	return s, err
}

// scrub removes the person's identifiers from text that will be stored, such as a database error.
func scrub(text string, s Subject) string {
	for _, id := range identities {
		if v := s.Get(id); v != "" {
			text = replaceFold(text, v)
		}
	}
	if r := []rune(text); len(r) > 300 {
		text = string(r[:300]) + "…"
	}
	return text
}

func replaceFold(text, value string) string {
	lower := strings.ToLower(text)
	value = strings.ToLower(value)
	// Lowercasing can change byte lengths for some letters, which would cut in the wrong place.
	if len(lower) != len(text) {
		text = lower
	}
	var b strings.Builder
	for {
		i := strings.Index(lower, value)
		if i < 0 {
			return b.String() + text
		}
		b.WriteString(text[:i] + "[person]")
		text, lower = text[i+len(value):], lower[i+len(value):]
	}
}
