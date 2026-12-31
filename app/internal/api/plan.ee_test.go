// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package api

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/demo"
	"github.com/rivetron/vowtro/internal/licence"
)

func trustDemo(cfg *config.Config) { cfg.LicenceKey = licence.DemoKey }

// on puts the installation on a paid plan.
func (a *app) on(plan string) *app {
	a.t.Helper()
	now, err := a.core.GetPlan(a.t.Context())
	must(a.t, err)
	key, err := licence.Sign(demo.LicenceKey(), licence.Licence{Company: "Test", Install: now.Install, Plan: plan, Expires: time.Now().Add(time.Hour)})
	must(a.t, err)
	_, err = a.core.SetLicence(a.t.Context(), core.Actor{Name: "Mira Admin"}, key)
	must(a.t, err)
	return a
}

// panels opens Vowtro inside another platform for the admin, before and after the code from their phone.
func (a *app) panels() (looking, confirmed *client) {
	a.on("enterprise").admin.ok("PUT", "/modules/panel", map[string]any{"enabled": true})
	crm, code := a.keyed("panel:open"), a.twoStep(a.admin)
	return a.panel(crm, "admin@vowtro.test"), a.confirmed(crm, "admin@vowtro.test", code)
}

func TestOnlyEnterpriseRemovesTheMark(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	must(t, err)
	a := start(t, nil, func(c *config.Config) { c.LicenceKey = base64.StdEncoding.EncodeToString(public) })
	install := a.admin.ok("GET", "/plan", nil)["install"].(string)
	key := func(plan string, left time.Duration) string {
		k, err := licence.Sign(private, licence.Licence{Company: "Shopwell", Install: install, Plan: plan, Expires: time.Now().Add(left)})
		must(t, err)
		return k
	}
	mark := func() bool { return a.admin.ok("GET", "/session", nil)["mark"].(bool) }
	asks := func() bool { return a.admin.ok("GET", "/session", nil)["consent_mark"].(bool) }
	if !mark() || !asks() {
		t.Fatal("the free plan carries the mark")
	}
	b := a.banner()
	b["sites"] = []string{"https://one.example", "https://two.example"}
	a.admin.refused(400, "the Free plan covers 1 website", "PUT", "/banner", b)
	a.admin.refused(400, "not valid", "PUT", "/plan", map[string]any{"licence": "vtl_nonsense"})
	a.admin.refused(400, "does not know the plan", "PUT", "/plan", map[string]any{"licence": key("platinum", time.Hour)})
	a.admin.refused(400, "ended on", "PUT", "/plan", map[string]any{"licence": key("starter", -time.Hour)})
	a.signedIn("approver").refused(403, "", "PUT", "/plan", map[string]any{"licence": ""})

	p := a.admin.ok("PUT", "/plan", map[string]any{"licence": key("starter", time.Hour)})
	if p["plan"].(map[string]any)["key"] != "starter" || p["company"] != "Shopwell" || mark() || !asks() {
		t.Fatal(p, mark(), asks())
	}
	a.admin.ok("PUT", "/banner", b)

	expire := func(ago time.Duration) {
		_, err := a.db.Exec(t.Context(), `update settings set value = to_jsonb($1::text) where key = 'licence'`, key("starter", -ago))
		must(t, err)
	}
	if expire(24 * time.Hour); mark() {
		t.Fatal("there is no time to renew")
	}
	if expire(20 * 24 * time.Hour); !mark() {
		t.Fatal("an ended licence still works")
	}
	// Sites that were allowed before keep their banner.
	b["title"] = "Cookies here"
	a.admin.ok("PUT", "/banner", b)
	// But they cannot be exchanged for new ones.
	b["sites"] = []string{"https://one.example", "https://three.example"}
	a.admin.refused(400, "covers 1 website", "PUT", "/banner", b)
	b["sites"] = []string{"https://three.example"}
	a.admin.ok("PUT", "/banner", b)
	if a.admin.ok("PUT", "/plan", map[string]any{"licence": key("growth", time.Hour)}); mark() || !asks() {
		t.Fatal("Growth carries the mark where people are asked, and nowhere else")
	}
	if a.admin.ok("PUT", "/plan", map[string]any{"licence": key("enterprise", time.Hour)}); mark() || asks() {
		t.Fatal("Enterprise still carries the mark")
	}
}

// A paid key is worth nothing to a company it was not made for, however it gets there.
func TestLicenceWorksOnOneInstallationOnly(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	must(t, err)
	a := start(t, nil, func(c *config.Config) { c.LicenceKey = base64.StdEncoding.EncodeToString(public) })
	sign := func(by ed25519.PrivateKey, l licence.Licence) string {
		k, err := licence.Sign(by, l)
		must(t, err)
		return k
	}
	install := a.admin.ok("GET", "/plan", nil)["install"].(string)
	year := time.Now().AddDate(1, 0, 0)
	starter := sign(private, licence.Licence{Company: "Shopwell", Install: install, Plan: "starter", Expires: year})
	a.admin.ok("PUT", "/plan", map[string]any{"licence": starter})

	_, stranger, _ := ed25519.GenerateKey(nil)
	body, signature, _ := strings.Cut(starter, ".")
	upgraded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(body, "vtl_"))
	must(t, err)
	edited := "vtl_" + base64.RawURLEncoding.EncodeToString([]byte(strings.Replace(string(upgraded), "starter", "growth", 1))) + "." + signature
	for name, k := range map[string]string{
		"another company's key": sign(private, licence.Licence{Company: "Rival", Install: "0123456789ABCDEF", Plan: "growth", Expires: year}),
		"a key for anyone":      sign(private, licence.Licence{Company: "Shopwell", Plan: "growth", Expires: year}),
		"a home-made key":       sign(stranger, licence.Licence{Company: "Shopwell", Install: install, Plan: "growth", Expires: year}),
		"an edited key":         edited,
	} {
		if status, b := a.admin.raw("PUT", "/api/v1/plan", map[string]any{"licence": k}); status != 400 {
			t.Errorf("%s was accepted: %d %s", name, status, b)
		}
		// Writing it straight into the database does not help either.
		_, err := a.db.Exec(t.Context(), `update settings set value = to_jsonb($1::text) where key = 'licence'`, k)
		must(t, err)
		if p := a.admin.ok("GET", "/plan", nil)["plan"].(map[string]any)["key"]; p != "free" {
			t.Errorf("%s in the database gave the %v plan", name, p)
		}
	}
	// Nor does asking for a plan by name.
	a.admin.refused(400, "unknown field", "PUT", "/plan", map[string]any{"licence": starter, "plan": "growth"})
}
