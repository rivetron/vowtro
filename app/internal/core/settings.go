package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/crypt"
	"github.com/rivetron/vowtro/internal/store"
)

// Module is a part of Vowtro that an instance can switch off.
type Module struct {
	// Code is the part number. Never reuse one.
	Code        string `json:"code"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	// Locked says that the plan does not include it. It is then off, whatever was chosen before.
	Locked bool `json:"locked"`
}

var errNotInPlan = &Error{Status: http.StatusForbidden, Message: "the panel comes with the Growth and Enterprise plans"}
var errToolsNotInPlan = &Error{Status: http.StatusForbidden, Message: "team tools come with the Growth and Enterprise plans, or as an add-on to Starter"}

// Modules is the registry. The data map, requests and evidence are always on, because every other
// part depends on them.
var Modules = []Module{
	{Code: "VTO-02.1", Key: "consent", Name: "Consent", Description: "Record what people agreed to and act when they withdraw it", Enabled: true},
	{Code: "VTO-02.2", Key: "public_form", Name: "Public request form", Description: "Let people send requests from a page in your colours", Enabled: true},
	{Code: "VTO-02.3", Key: "suggestions", Name: "Map suggestions", Description: "Look at table structure daily, suggest personal data fields you missed and ask what a deletion does to them", Enabled: true},
	{Code: "VTO-02.4", Key: "vendors", Name: "Vendors", Description: "Track who you share personal data with and their contracts", Enabled: true},
	{Code: "VTO-02.5", Key: "incidents", Name: "Incidents", Description: "Follow the steps and deadlines after a data breach", Enabled: true},
	{Code: "VTO-02.6", Key: "flags", Name: "Feature flags", Description: "Switch features on for some users of your own product", Enabled: false},
	{Code: "VTO-02.7", Key: "ai", Name: "AI assistant access", Description: "Let Claude or another assistant read the map and request status, never personal data", Enabled: false},
	{Code: "VTO-02.8", Key: "usage", Name: "Usage analytics", Description: "Count product actions, without personal data", Enabled: false},
	{Code: "VTO-02.9", Key: "cookies", Name: "Cookie banner", Description: "Ask visitors of your websites before cookies are set, and keep proof of what they chose", Enabled: true},
	{Code: "VTO-02.10", Key: "notice", Name: "Privacy notice", Description: "Write a privacy notice from the data map, and say when it is out of date", Enabled: true},
	{Code: "VTO-02.11", Key: "dpdp", Name: "India (DPDP)", Description: "Naming someone to act for you, steps for reporting a breach to the Data Protection Board of India, and its place in your notice", Enabled: true},
	{Code: "VTO-02.12", Key: "gdpr", Name: "Europe and the UK (GDPR)", Description: "One-month deadlines, more rights, records of processing, transfers, and telling your authority within 72 hours", Enabled: false},
	{Code: "VTO-02.13", Key: "soc2", Name: "SOC 2 readiness", Description: "Controls to have in place before an audit. Vowtro checks some every day and reminds people about the rest", Enabled: false},
	{Code: "VTO-02.14", Key: "panel", Name: "Panel", Description: "Show Vowtro inside your own CRM or internal tool, in its colours, font and icons", Enabled: false},
}

func getSetting[T any](ctx context.Context, c *Core, key string, def T) (T, error) {
	return readSetting(ctx, c.db, key, def)
}

func readSetting[T any](ctx context.Context, db store.DB, key string, def T) (T, error) {
	var raw []byte
	err := db.QueryRow(ctx, `select value from settings where key = $1`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	return def, json.Unmarshal(raw, &def)
}

func putSetting(ctx context.Context, tx pgx.Tx, key string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into settings (key, value) values ($1, $2)
		on conflict (key) do update set value = excluded.value`, key, b)
	return err
}

func (c *Core) ListModules(ctx context.Context) ([]Module, error) {
	saved, err := getSetting(ctx, c, "modules", map[string]bool{})
	if err != nil {
		return nil, err
	}
	status, err := c.GetPlan(ctx)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(Modules)
	for i := range out {
		m := &out[i]
		if on, ok := saved[m.Key]; ok {
			m.Enabled = on
		}
		m.Locked = m.Key == "panel" && !status.Plan.Panel
		m.Enabled = m.Enabled && !m.Locked
	}
	return out, nil
}

func (c *Core) ModuleOn(ctx context.Context, key string) (bool, error) {
	err := c.CheckModule(ctx, key)
	if err == errModuleOff || err == errNotInPlan {
		return false, nil
	}
	return err == nil, err
}

var errModuleOff = &Error{Status: http.StatusNotFound, Message: "this module is switched off"}

// CheckModule gives an error that says why a module cannot be used.
func (c *Core) CheckModule(ctx context.Context, key string) error {
	modules, err := c.ListModules(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(modules, func(m Module) bool { return m.Key == key })
	switch {
	case i < 0 || !modules[i].Enabled && !modules[i].Locked:
		return errModuleOff
	case modules[i].Locked:
		return errNotInPlan
	}
	return nil
}

func (c *Core) SetModule(ctx context.Context, actor Actor, key string, on bool) error {
	i := slices.IndexFunc(Modules, func(m Module) bool { return m.Key == key })
	if i < 0 {
		return ErrNotFound
	}
	if on {
		if err := c.CheckModule(ctx, key); err == errNotInPlan {
			return err
		}
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `insert into settings (key, value) values ('modules', jsonb_build_object($1::text, $2::boolean))
			on conflict (key) do update set value = settings.value || excluded.value`, key, on); err != nil {
			return err
		}
		state := "off"
		if on {
			state = "on"
			if key == "soc2" {
				if err := enqueue(ctx, tx, jobControls, struct{}{}, time.Now()); err != nil {
					return err
				}
			}
		}
		return c.record(ctx, tx, actor, "", "module.changed", Modules[i].Name+" turned "+state, nil)
	})
}

// Theme makes the app, the request form and reports look like the company running them.
type Theme struct {
	Name       string `json:"name"`
	Logo       string `json:"logo"`
	Accent     string `json:"accent"`
	Ink        string `json:"ink"`
	Paper      string `json:"paper"`
	Radius     int    `json:"radius"`
	Font       string `json:"font"`
	PrivacyURL string `json:"privacy_url"`
	Contact    string `json:"contact"`
	FormIntro  string `json:"form_intro"`
}

var DefaultTheme = Theme{
	Name: "Vowtro", Accent: "#6f32d2", Ink: "#1f1230", Paper: "#f2eee7", Radius: 14, Font: "brand",
	FormIntro: builtInWords["en"]["form_intro"],
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
var logoData = regexp.MustCompile(`^data:image/(png|jpeg|webp|svg\+xml);base64,[A-Za-z0-9+/=]+$`)

func (c *Core) GetTheme(ctx context.Context) (Theme, error) {
	return getSetting(ctx, c, "theme", DefaultTheme)
}

func (c *Core) SetTheme(ctx context.Context, actor Actor, t Theme) error {
	if err := required("name", t.Name, 60); err != nil {
		return err
	}
	for _, color := range []string{t.Accent, t.Ink, t.Paper} {
		if !hexColor.MatchString(color) {
			return invalid("colours must look like #6f32d2")
		}
	}
	if t.Radius < 0 || t.Radius > 32 {
		return invalid("corner radius must be between 0 and 32")
	}
	if !slices.Contains([]string{"brand", "system", "serif"}, t.Font) {
		return invalid("font must be brand, system or serif")
	}
	if t.Logo != "" && (!logoData.MatchString(t.Logo) || len(t.Logo) > 300_000) {
		return invalid("the logo must be a PNG, JPEG, WebP or SVG under 200 KB")
	}
	if t.PrivacyURL != "" && connector.CheckURL(t.PrivacyURL) != nil {
		return invalid("the privacy notice must be a full web address")
	}
	if len(t.FormIntro) > 500 || len(t.Contact) > 200 {
		return invalid("the introduction or contact is too long")
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if err := putSetting(ctx, tx, "theme", t); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "theme.changed", "Appearance changed", nil)
	})
}

// InstanceID tells instances apart in usage analytics without naming the company.
func (c *Core) InstanceID(ctx context.Context) (string, error) {
	var id string
	err := c.db.QueryRow(ctx, `insert into settings (key, value) values ('instance_id', to_jsonb($1::text))
		on conflict (key) do update set value = settings.value returning value #>> '{}'`,
		strings.TrimPrefix(crypt.Token(""), "-")[:16]).Scan(&id)
	return id, err
}
