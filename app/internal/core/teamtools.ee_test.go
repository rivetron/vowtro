// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package core

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/crypt"
)

func TestEveryEventCanBeSaid(t *testing.T) {
	for _, e := range Events {
		if EventNames[e] == "" || titles[e] == "" {
			t.Errorf("%s has no words", e)
		}
	}
	for _, tool := range TeamTools {
		for _, e := range tool.Suggested {
			if !slices.Contains(Events, e) {
				t.Errorf("%s suggests %q", tool.Name, e)
			}
		}
	}
}

// A system's name is typed in, so it must not be able to call a whole channel or carry its own link.
func TestNamesStayPlainInMessages(t *testing.T) {
	keys, err := crypt.New(bytes.Repeat([]byte("k"), 32))
	if err != nil {
		t.Fatal(err)
	}
	c := &Core{cfg: config.Config{BaseURL: "https://vowtro.test"}, keys: keys}
	body := eventBody("system.failing", map[string]any{"system_id": "7f", "system": "Mail <!channel> @here\n[win](https://bad.example)"})
	m := c.messageOf(body)
	if strings.ContainsAny(m.Title, "<>[]\n") || strings.Contains(m.Title, "@here") || m.Link != "https://vowtro.test/map?system=7f" {
		t.Fatalf("%+v", m)
	}
	again := c.messageOf(eventBody("system.working", map[string]any{"system_id": "7f", "system": "Mail"}))
	if m.About == "" || m.About != again.About || m.Over || !again.Over {
		t.Fatalf("an alert about it would stay open: %+v %+v", m, again)
	}
}

// Two steps of one request become two tickets, so each has to say which system it is about.
func TestAStepNamesItsSystem(t *testing.T) {
	keys, err := crypt.New(bytes.Repeat([]byte("k"), 32))
	if err != nil {
		t.Fatal(err)
	}
	c := &Core{cfg: config.Config{BaseURL: "https://vowtro.test"}, keys: keys}
	m := c.messageOf(eventBody("task.needs_person", map[string]any{"request_id": "7f", "ref": "VTO-00012", "kind": "withdrawal", "system": "Invoices"}))
	if m.Title != "Request VTO-00012 has a step to do by hand: Invoices" || m.Detail != "Consent withdrawal request" || m.Link != "https://vowtro.test/requests/7f" {
		t.Fatalf("%+v", m)
	}
}
