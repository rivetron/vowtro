package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/crypt"
)

// Single sign-on, by OpenID Connect. The company's provider says who someone is. Who is on the team, and with which
// role, is still decided here.

const (
	ssoCallback = "/api/v1/sso/callback"
	// ssoWait is how long someone may take at the provider, and then for Vowtro's own code.
	ssoWait = 10 * time.Minute
	// ssoLife limits a session, because nobody tells Vowtro when an account is closed at the provider.
	ssoLife = 12 * time.Hour
	// ssoFresh is how long a sign-in at the provider stands in for typing a password again.
	ssoFresh = 15 * time.Minute

	googleIssuer = "https://accounts.google.com"
	// microsoftPersonal is where everyone with a private Microsoft account signs in.
	microsoftPersonal = "9188040d-6c67-4c5b-b112-36a304b66dad"
)

type ssoSettings struct {
	// Name is what the button says, such as Google.
	Name     string `json:"name"`
	Issuer   string `json:"issuer"`
	ClientID string `json:"client_id"`
	Secret   []byte `json:"secret_enc"`
	// SecondStep says that the provider asks everyone for a second step, so Vowtro does not have to.
	SecondStep bool `json:"second_step"`
	// Only stops people from signing in with a password.
	Only bool `json:"only"`
}

type SSOStatus struct {
	On         bool   `json:"on"`
	Name       string `json:"name"`
	Issuer     string `json:"issuer"`
	ClientID   string `json:"client_id"`
	SecondStep bool   `json:"second_step"`
	Only       bool   `json:"only"`
	// RedirectURL goes into the provider's settings.
	RedirectURL string `json:"redirect_url"`
	// WithoutPassword is how many people could not sign in without the provider.
	WithoutPassword int `json:"without_password"`
}

type SSOInput struct {
	Name     string `json:"name"`
	Issuer   string `json:"issuer"`
	ClientID string `json:"client_id"`
	// Secret can be left out later to keep the one that is stored.
	Secret     string `json:"secret"`
	SecondStep bool   `json:"second_step"`
	Only       bool   `json:"only"`
}

// SSODoor is what the sign-in page shows.
type SSODoor struct {
	Name string `json:"name"`
	Only bool   `json:"only"`
}

// Reasons why nobody was signed in. The code picks the words on the sign-in page.
var (
	ErrSSOExpired = &Error{Status: http.StatusBadRequest, Message: "this sign-in took too long or began in another browser", Code: "expired"}
	ErrSSOFailed  = &Error{Status: http.StatusBadGateway, Message: "the sign-in provider did not confirm who you are", Code: "failed"}
	ErrSSOTeam    = &Error{Status: http.StatusForbidden, Message: "this account is not on the Vowtro team", Code: "team"}
	ErrSSOEmail   = &Error{Status: http.StatusForbidden, Message: "the provider does not vouch for this email address", Code: "email"}
	ErrSSOChanged = &Error{Status: http.StatusForbidden, Message: "another account signed in with this email address before", Code: "changed"}

	errSSOOff    = &Error{Status: http.StatusNotFound, Message: "single sign-on is not set up"}
	errUseSSO    = &Error{Status: http.StatusForbidden, Message: "passwords are switched off; use your company's sign-in"}
	errSSOLinked = &Error{Status: http.StatusForbidden, Message: "use your company's sign-in; for your role, a password alone is not enough"}
	errStale     = &Error{Status: http.StatusForbidden, Message: "sign out and in again first, so that we know it is you"}
)

func (c *Core) ssoSettings(ctx context.Context) (ssoSettings, error) {
	return getSetting(ctx, c, "sso", ssoSettings{})
}

func (c *Core) GetSSO(ctx context.Context) (SSOStatus, error) {
	s, err := c.ssoSettings(ctx)
	if err != nil {
		return SSOStatus{}, err
	}
	out := SSOStatus{On: s.Issuer != "", Name: s.Name, Issuer: s.Issuer, ClientID: s.ClientID, SecondStep: s.SecondStep, Only: s.Only,
		RedirectURL: c.cfg.BaseURL + ssoCallback}
	err = c.db.QueryRow(ctx, `select count(*) from users where password_hash is null and not disabled`).Scan(&out.WithoutPassword)
	return out, err
}

func (c *Core) SSODoor(ctx context.Context) (*SSODoor, error) {
	s, err := c.ssoSettings(ctx)
	if err != nil || s.Issuer == "" {
		return nil, err
	}
	return &SSODoor{Name: s.Name, Only: s.Only}, nil
}

// SetSSO asks the provider for its details first, so a typing mistake shows here and not at the next sign-in.
func (c *Core) SetSSO(ctx context.Context, actor Actor, token string, in SSOInput) (SSOStatus, error) {
	in.Name, in.ClientID, in.Secret = strings.TrimSpace(in.Name), strings.TrimSpace(in.ClientID), strings.TrimSpace(in.Secret)
	in.Issuer = strings.TrimSuffix(strings.TrimSpace(in.Issuer), "/.well-known/openid-configuration")
	if err := required("name", in.Name, 40); err != nil {
		return SSOStatus{}, err
	}
	if err := required("client ID", in.ClientID, 300); err != nil {
		return SSOStatus{}, err
	}
	if err := connector.CheckTarget(in.Issuer, c.cfg.AllowPrivateNetworks); err != nil {
		return SSOStatus{}, invalid("the provider's address %s", err)
	}
	if strings.Contains(in.Issuer, microsoftPersonal) {
		return SSOStatus{}, invalid("this address lets in every private Microsoft account; use the one with your own tenant's ID")
	}
	old, err := c.ssoSettings(ctx)
	if err != nil {
		return SSOStatus{}, err
	}
	s := ssoSettings{Name: in.Name, Issuer: in.Issuer, ClientID: in.ClientID, Secret: old.Secret, SecondStep: in.SecondStep, Only: in.Only}
	moved := s.Issuer != old.Issuer || s.ClientID != old.ClientID
	switch {
	case in.Secret != "" && len(in.Secret) <= 1000:
		s.Secret = c.keys.Seal("sso", []byte(in.Secret))
	case in.Secret != "" || old.Secret == nil:
		return SSOStatus{}, invalid("the client secret is needed")
	case moved:
		// Otherwise the stored secret would go to whoever runs the new address.
		return SSOStatus{}, invalid("enter the client secret again when the address or the client ID changes")
	}
	if _, _, err := c.provider(ctx, s); err != nil {
		return SSOStatus{}, invalid("this provider cannot be used: %s", err)
	}
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		// First, because this waits for a sign-in that is just being finished. What follows then ends that one too.
		if err := putSetting(ctx, tx, "sso", s); err != nil {
			return err
		}
		if s.Only {
			// Whoever closes the other door has to have come in through this one.
			var came bool
			if err := tx.QueryRow(ctx, `select exists (select from sessions where token_hash = $1 and sso)`, crypt.Hash(token)).Scan(&came); err != nil {
				return err
			}
			if moved || !came {
				return invalid("sign in with %s yourself first, so that we know it works; then switch passwords off", s.Name)
			}
			if _, err := tx.Exec(ctx, `delete from sessions where key_id is null and not sso`); err != nil {
				return err
			}
		}
		if moved {
			if err := forgetSSO(ctx, tx); err != nil {
				return err
			}
		}
		return c.record(ctx, tx, actor, "", "sso.changed", "Single sign-on with "+s.Name+" saved",
			map[string]any{"issuer": s.Issuer, "second_step": s.SecondStep, "only": s.Only})
	})
	if err != nil {
		return SSOStatus{}, err
	}
	return c.GetSSO(ctx)
}

func (c *Core) RemoveSSO(ctx context.Context, actor Actor) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var admins int
		if err := tx.QueryRow(ctx, `select count(*) from users where role = 'admin' and not disabled and password_hash is not null`).Scan(&admins); err != nil {
			return err
		}
		if admins == 0 {
			return conflict("give at least one admin a password first, under Settings, Your account")
		}
		if err := putSetting(ctx, tx, "sso", ssoSettings{}); err != nil {
			return err
		}
		if err := forgetSSO(ctx, tx); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "sso.changed", "Single sign-on switched off", nil)
	})
}

// forgetSSO ends every session from the provider, and the ties to its accounts.
func forgetSSO(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `delete from sessions where sso`); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `update users set sso_subject = null where sso_subject is not null`)
	return err
}

// UnlinkSSO is for an email address that now belongs to someone else, or to a new account of the same person.
func (c *Core) UnlinkSSO(ctx context.Context, actor Actor, id string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(ctx, `update users set sso_subject = null where id = $1 and sso_subject is not null returning name`, id).Scan(&name); err != nil {
			return known(err, "")
		}
		if _, err := tx.Exec(ctx, `delete from sessions where user_id = $1 and sso`, id); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "user.changed", name+" can use another account for single sign-on", nil)
	})
}

// provider reads the provider's public details. The returned context carries the client that keeps Vowtro away from
// addresses it must not call.
func (c *Core) provider(ctx context.Context, s ssoSettings) (context.Context, *oidc.Provider, error) {
	ctx = oidc.ClientContext(ctx, c.http)
	p, err := oidc.NewProvider(ctx, s.Issuer)
	if err != nil {
		return ctx, nil, err
	}
	var more struct {
		Keys string `json:"jwks_uri"`
	}
	if err := p.Claims(&more); err != nil {
		return ctx, nil, err
	}
	// A provider with an encrypted address may not move the rest of the conversation to a plain one.
	plain := strings.HasPrefix(s.Issuer, "http://")
	for _, address := range []string{p.Endpoint().AuthURL, p.Endpoint().TokenURL, more.Keys} {
		if err := connector.CheckTarget(address, plain); err != nil {
			return ctx, nil, err
		}
	}
	return ctx, p, nil
}

func (c *Core) ssoClient(s ssoSettings, p *oidc.Provider) (oauth2.Config, error) {
	secret, err := c.keys.Open("sso", s.Secret)
	return oauth2.Config{ClientID: s.ClientID, ClientSecret: string(secret), Endpoint: p.Endpoint(), RedirectURL: c.cfg.BaseURL + ssoCallback,
		Scopes: []string{oidc.ScopeOpenID, "email", "profile"}}, err
}

// ssoTrip is what the browser carries, sealed, while the person is at the provider.
type ssoTrip struct {
	State, Nonce, Verifier, To string
	Until                      time.Time
}

// StartSSO returns the provider's address to send the browser to, and the trip to keep in a cookie.
func (c *Core) StartSSO(ctx context.Context, to string) (address, trip string, err error) {
	s, err := c.ssoSettings(ctx)
	if err != nil {
		return "", "", err
	}
	if s.Issuer == "" {
		return "", "", errSSOOff
	}
	_, p, err := c.provider(ctx, s)
	if err != nil {
		c.log.Warn("the sign-in provider does not answer", "error", err)
		return "", "", ErrSSOFailed
	}
	client, err := c.ssoClient(s, p)
	if err != nil {
		return "", "", err
	}
	t := ssoTrip{State: crypt.Token(""), Nonce: crypt.Token(""), Verifier: oauth2.GenerateVerifier(), To: localPath(to), Until: time.Now().Add(ssoWait)}
	b, err := json.Marshal(t)
	if err != nil {
		return "", "", err
	}
	return client.AuthCodeURL(t.State, oidc.Nonce(t.Nonce), oauth2.S256ChallengeOption(t.Verifier)), base64.RawURLEncoding.EncodeToString(c.keys.Seal("sso-trip", b)), nil
}

// localPath keeps a link on this site. Anything else becomes the first page.
func localPath(to string) string {
	u, err := url.Parse(to)
	if err != nil || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, `\`) {
		return "/"
	}
	return (&url.URL{Path: u.Path, RawQuery: u.RawQuery}).String()
}

// SSOSession is what a sign-in at the provider leads to.
type SSOSession struct {
	Token string
	User  User
	// Waiting is true when Vowtro still needs a code from the person's own app.
	Waiting bool
	// Life is how long the browser should keep the token.
	Life time.Duration
	// To is the page the person wanted.
	To string
}

// FinishSSO checks what the provider says and finds the person on the team.
func (c *Core) FinishSSO(ctx context.Context, trip, state, code string) (SSOSession, error) {
	out := SSOSession{To: "/"}
	var t ssoTrip
	sealed, err := base64.RawURLEncoding.DecodeString(trip)
	if err != nil {
		return out, ErrSSOExpired
	}
	b, err := c.keys.Open("sso-trip", sealed)
	if err != nil || json.Unmarshal(b, &t) != nil || time.Now().After(t.Until) || !crypt.Equal(state, t.State) {
		return out, ErrSSOExpired
	}
	out.To = t.To
	if code == "" {
		return out, ErrSSOFailed
	}
	s, err := c.ssoSettings(ctx)
	if err != nil {
		return out, err
	}
	if s.Issuer == "" {
		return out, errSSOOff
	}
	who, err := c.askProvider(ctx, s, t, code)
	if err != nil {
		c.log.Warn("single sign-on failed", "error", err)
		return out, ErrSSOFailed
	}
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) (err error) {
		// The provider may have taken its time. An admin who has replaced it since then does not want its answer.
		if _, err := tx.Exec(ctx, `select from settings where key = 'sso' for share`); err != nil {
			return err
		}
		now, err := readSetting(ctx, tx, "sso", ssoSettings{})
		if err != nil {
			return err
		}
		if now.Issuer != s.Issuer || now.ClientID != s.ClientID {
			return ErrSSOExpired
		}
		if out.User, err = c.ssoUser(ctx, tx, s, who); err != nil {
			return err
		}
		out.Waiting = out.User.TwoStep && !now.SecondStep
		out.Token, out.Life = crypt.Token(""), min(c.cfg.SessionLength, ssoLife)
		if out.Waiting {
			out.Life = ssoWait
		}
		_, err = tx.Exec(ctx, `insert into sessions (token_hash, user_id, expires_at, sso, waiting) values ($1, $2, now() + $3, true, $4)`,
			crypt.Hash(out.Token), out.User.ID, out.Life, out.Waiting)
		return err
	})
	return out, err
}

type ssoClaims struct {
	Subject string `json:"-"`
	Email   string `json:"email"`
	// Verified is a text at some providers.
	Verified any    `json:"email_verified"`
	Domain   string `json:"hd"`
	Username string `json:"preferred_username"`
}

func (c *Core) askProvider(ctx context.Context, s ssoSettings, t ssoTrip, code string) (ssoClaims, error) {
	var who ssoClaims
	ctx, p, err := c.provider(ctx, s)
	if err != nil {
		return who, err
	}
	client, err := c.ssoClient(s, p)
	if err != nil {
		return who, err
	}
	answer, err := client.Exchange(ctx, code, oauth2.VerifierOption(t.Verifier))
	if err != nil {
		return who, err
	}
	raw, _ := answer.Extra("id_token").(string)
	token, err := p.Verifier(&oidc.Config{ClientID: s.ClientID}).Verify(ctx, raw)
	if err != nil {
		return who, err
	}
	if token.Subject == "" || !crypt.Equal(token.Nonce, t.Nonce) {
		return who, &Error{Message: "the token was not made for this sign-in"}
	}
	who.Subject = token.Subject
	err = token.Claims(&who)
	return who, err
}

// address is the email address that the provider vouches for, or nothing. It only matters at the first sign-in.
func (w ssoClaims) address(issuer string) string {
	email := strings.ToLower(strings.TrimSpace(w.Email))
	verified := w.Verified == true || w.Verified == "true"
	u, err := url.Parse(issuer)
	switch {
	case err != nil:
		return ""
	case issuer == googleIssuer:
		// Anyone can open a Google account with an address from elsewhere and keep it after losing that address.
		// Google only vouches for its own mailboxes and for Workspace.
		if !verified || w.Domain == "" && !strings.HasSuffix(email, "@gmail.com") {
			return ""
		}
	case slices.Contains([]string{"login.microsoftonline.com", "login.microsoftonline.us", "login.partner.microsoftonline.cn"}, u.Host):
		// Microsoft never says whether an address is verified. The company's own tenant decides on it, and the setup
		// refuses the addresses that every Microsoft account can use.
		if w.Verified != nil && !verified {
			return ""
		}
		if email == "" {
			email = strings.ToLower(strings.TrimSpace(w.Username))
		}
	case !verified:
		return ""
	}
	return email
}

// ssoUser finds someone by their account at the provider. The first time, it goes by email address and ties the two.
func (c *Core) ssoUser(ctx context.Context, tx pgx.Tx, s ssoSettings, who ssoClaims) (User, error) {
	u, err := one[User](ctx, tx, `select `+userColumns+` from users where sso_subject = $1`, who.Subject)
	if err == nil && u.Disabled {
		return u, ErrSSOTeam
	}
	if known(err, "") != ErrNotFound {
		return u, err
	}
	email := who.address(s.Issuer)
	if email == "" {
		return u, ErrSSOEmail
	}
	u, err = one[User](ctx, tx, `select `+userColumns+` from users where email = $1 and not disabled for update`, email)
	if known(err, "") == ErrNotFound {
		return u, ErrSSOTeam
	}
	if err != nil {
		return u, err
	}
	if u.SSO {
		return u, ErrSSOChanged
	}
	if _, err := tx.Exec(ctx, `update users set sso_subject = $2 where id = $1`, u.ID, who.Subject); err != nil {
		return u, err
	}
	u.SSO = true
	return u, c.record(ctx, tx, Actor{u.ID, u.Name}, "", "user.changed", u.Name+" signed in with "+s.Name+" for the first time", nil)
}

// WaitingUser is who has come from the provider and still owes a code.
func (c *Core) WaitingUser(ctx context.Context, token string) (User, error) {
	u, err := one[User](ctx, c.db, `select `+userColumns+` from users where not disabled
		and id = (select user_id from sessions where token_hash = $1 and waiting and expires_at > now())`, crypt.Hash(token))
	return u, known(err, "")
}

// FinishWaiting swaps the token of a session that opened nothing for one that does.
func (c *Core) FinishWaiting(ctx context.Context, u User, token, code string) (SSOSession, error) {
	out := SSOSession{Token: crypt.Token(""), User: u, Life: min(c.cfg.SessionLength, ssoLife)}
	if err := c.useCode(ctx, u.ID, code); err != nil {
		return out, err
	}
	tag, err := c.db.Exec(ctx, `update sessions set token_hash = $2, waiting = false, created_at = now(), expires_at = now() + $3
		where token_hash = $1 and waiting`, crypt.Hash(token), crypt.Hash(out.Token), out.Life)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrSSOExpired
	}
	return out, err
}

// proveOwner asks for the password before someone changes how they sign in. Coming from the provider a moment ago
// counts too, because some people have no password here.
func (c *Core) proveOwner(ctx context.Context, userID, token, password string) error {
	var hash *string
	var fresh bool
	err := c.db.QueryRow(ctx, `select password_hash, exists (select from sessions s where s.user_id = u.id and s.token_hash = $2 and s.sso
		and not s.waiting and s.created_at > now() - $3::interval) from users u where id = $1`, userID, crypt.Hash(token), ssoFresh).Scan(&hash, &fresh)
	switch {
	case err != nil:
		return known(err, "")
	case fresh || hash != nil && password != "" && crypt.CheckPassword(password, *hash):
		return nil
	case password == "":
		return errStale
	}
	return invalid("the current password is wrong")
}
