//go:build !ee

package api

import (
	"testing"

	"github.com/rivetron/vowtro/internal/config"
)

func trustDemo(*config.Config) {}

// panels gives none, because this edition cannot open one.
func (a *app) panels() (looking, confirmed *client) { return nil, nil }

// The community edition does everything that Vowtro promises. What it leaves out says so, and the mark stays.
func TestCommunityEdition(t *testing.T) {
	a := start(t, nil)
	p := a.admin.ok("GET", "/plan", nil)
	if p["edition"] != "community" || p["plan"].(map[string]any)["key"] != "free" {
		t.Fatal(p)
	}
	a.admin.refused(400, "takes no licence key", "PUT", "/plan", map[string]any{"licence": "vtl_anything"})
	// Nor does one that a commercial edition left in the database.
	_, err := a.db.Exec(t.Context(), `insert into settings (key, value) values ('licence', '"vtl_anything"'), ('modules', '{"panel": true}')
		on conflict (key) do update set value = excluded.value`)
	must(t, err)
	if s := a.admin.ok("GET", "/session", nil); s["mark"] != true || s["consent_mark"] != true || s["edition"] != "community" || s["modules"].(map[string]any)["panel"] != false {
		t.Fatal(s)
	}
	a.admin.refused(403, "Growth and Enterprise", "PUT", "/modules/panel", map[string]any{"enabled": true})
	a.admin.refused(404, "", "GET", "/panel", nil)
	a.admin.refused(403, "Growth and Enterprise", "POST", "/endpoints", map[string]any{"kind": "slack", "name": "#x", "events": []string{"request.received"}})

	// A tool that was connected before is paused, and can still be taken away.
	var id string
	must(t, a.db.QueryRow(t.Context(), `insert into event_endpoints (kind, name, url, events, secret_enc) select 'slack', '#privacy', 'hooks.slack.com', '{request.received}', ''::bytea returning id::text`).Scan(&id))
	a.admin.ok("DELETE", "/endpoints/"+id, nil)
	a.admin.ok("POST", "/endpoints", map[string]any{"url": a.toolsU + "/events", "events": []string{"request.received"}})
	b := a.banner()
	b["sites"] = []string{"https://one.example", "https://two.example"}
	a.admin.refused(400, "the Free plan covers 1 website", "PUT", "/banner", b)
}
