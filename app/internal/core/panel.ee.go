// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package core

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/crypt"
)

const panelLife = time.Hour

type PanelSettings struct {
	// Sites are the origins that may show the panel, such as https://crm.example.com.
	Sites []string `json:"sites"`
}

func (c *Core) GetPanel(ctx context.Context) (PanelSettings, error) {
	return getSetting(ctx, c, "panel", PanelSettings{Sites: []string{}})
}

func (c *Core) SavePanel(ctx context.Context, actor Actor, p PanelSettings) error {
	var err error
	if p.Sites, err = origins(p.Sites); err != nil {
		return err
	}
	// Whoever can change a page on its way to the browser could trick people into pressing buttons in the panel.
	if c.cfg.SecureCookies && slices.ContainsFunc(p.Sites, func(s string) bool { return strings.HasPrefix(s, "http://") }) {
		return invalid("a platform that shows the panel needs https://")
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if err := putSetting(ctx, tx, "panel", p); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "panel.changed", "Platforms that may show the panel changed", map[string]any{"sites": p.Sites})
	})
}

// PanelSites are the sites that may show the panel now. There are none while the module is off.
func (c *Core) PanelSites(ctx context.Context) ([]string, error) {
	on, err := c.ModuleOn(ctx, "panel")
	if err != nil || !on {
		return nil, err
	}
	p, err := c.GetPanel(ctx)
	return p.Sites, err
}

type OpenedPanel struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	UserID    string    `json:"-"`
}

// OpenPanel starts a session for a team member whom the customer's own server has signed in. With a person, the session is
// only good for that person's card.
func (c *Core) OpenPanel(ctx context.Context, key APIKey, email string, person *Subject) (OpenedPanel, error) {
	out := OpenedPanel{Token: crypt.Token(panelPrefix)}
	var sealed []byte
	if person != nil {
		s, err := checkSubject(*person)
		if err != nil {
			return OpenedPanel{}, err
		}
		b, err := json.Marshal(s)
		if err != nil {
			return OpenedPanel{}, err
		}
		sealed = c.keys.Seal(panelPersonLabel, b)
	}
	err := c.db.QueryRow(ctx, `insert into sessions (token_hash, user_id, expires_at, key_id, person_enc)
		select $1, id, now() + $2, $3, $5 from users where email = $4 and not disabled returning expires_at, user_id::text`,
		crypt.Hash(out.Token), panelLife, key.ID, strings.ToLower(strings.TrimSpace(email)), sealed).Scan(&out.ExpiresAt, &out.UserID)
	if err == pgx.ErrNoRows {
		return OpenedPanel{}, &Error{Status: http.StatusForbidden, Message: "this email address is not on the Vowtro team; an admin can add it in Vowtro under Settings, Team"}
	}
	return out, err
}

// PanelUser returns who is using the panel, with the role that counts there. It is never admin, so the setup of Vowtro
// stays out of reach.
func (c *Core) PanelUser(ctx context.Context, token string) (User, PanelSession, error) {
	row, err := one[struct {
		User
		PanelSession
	}](ctx, c.db, `select u.*, k.name platform, u.role own_role, s.confirmed, s.person_enc, s.person_enc is not null about_person
		from sessions s join (select `+userColumns+` from users) u on u.id = s.user_id::text join api_keys k on k.id = s.key_id
		where s.token_hash = $1 and s.expires_at > now() and not u.disabled and k.revoked_at is null`, crypt.Hash(token))
	if err != nil {
		return User{}, PanelSession{}, known(err, "")
	}
	if row.Role = "viewer"; row.Confirmed && RoleAtLeast(row.OwnRole, "approver") {
		row.Role = "approver"
	}
	return row.User, row.PanelSession, nil
}

// ConfirmPanel lets an approver act in the panel after a code from their own authenticator app. It gives a new token,
// because the page around the panel knows the old one.
func (c *Core) ConfirmPanel(ctx context.Context, u User, s PanelSession, token, code string) (OpenedPanel, error) {
	out := OpenedPanel{Token: crypt.Token(panelPrefix)}
	if !RoleAtLeast(s.OwnRole, "approver") {
		return OpenedPanel{}, &Error{Status: http.StatusForbidden, Message: "your role in Vowtro only lets you look"}
	}
	if !u.TwoStep {
		return OpenedPanel{}, ErrTwoStepMissing
	}
	if err := c.useCode(ctx, u.ID, code); err != nil {
		if err == ErrCodeWrong {
			// Not a 401: the session is fine.
			err = &Error{Status: http.StatusBadRequest, Message: ErrCodeWrong.Message, Code: ErrCodeWrong.Code}
		}
		return OpenedPanel{}, err
	}
	err := c.db.QueryRow(ctx, `update sessions set token_hash = $2, expires_at = now() + $3, confirmed = true
		where token_hash = $1 returning expires_at`, crypt.Hash(token), crypt.Hash(out.Token), panelLife).Scan(&out.ExpiresAt)
	return out, known(err, "")
}
