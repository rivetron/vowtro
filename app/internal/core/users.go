package core

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/crypt"
)

type User struct {
	ID        string    `json:"id" db:"id"`
	Email     string    `json:"email" db:"email"`
	Name      string    `json:"name" db:"name"`
	Role      string    `json:"role" db:"role"`
	Disabled  bool      `json:"disabled" db:"disabled"`
	TwoStep   bool      `json:"two_step" db:"two_step"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	// HasPassword is false for someone who only signs in with the company's provider. SSO says that they have done so.
	HasPassword bool `json:"has_password" db:"has_password"`
	SSO         bool `json:"sso" db:"sso"`

	// BySSO is about this session. ProviderStep means that the provider has asked for the second step.
	BySSO        bool `json:"by_sso" db:"-"`
	ProviderStep bool `json:"-" db:"-"`
}

const userColumns = `id::text, email, name, role, disabled, two_step, created_at,
	password_hash is not null has_password, sso_subject is not null sso`

var roles = []string{"viewer", "approver", "admin"}

// RoleAtLeast ranks viewer, approver, admin. Only approvers and admins can approve deletions.
func RoleAtLeast(have, want string) bool {
	return slices.Index(roles, have) >= slices.Index(roles, want)
}

type NewUser struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Password string `json:"password"`
	// noPassword allows an empty one, for people who come from the company's provider.
	noPassword bool
}

func (u *NewUser) check() error {
	s, err := checkSubject(Subject{Email: u.Email})
	if err != nil || s.Email == "" {
		return invalid("the email address is not valid")
	}
	u.Email = s.Email
	if err := required("name", u.Name, 100); err != nil {
		return err
	}
	if !slices.Contains(roles, u.Role) {
		return invalid("role must be admin, approver or viewer")
	}
	if u.Password == "" && u.noPassword {
		return nil
	}
	return checkPassword(u.Password)
}

func checkPassword(p string) error {
	if len(p) < 12 || len(p) > 200 {
		return invalid("the password needs at least 12 characters")
	}
	return nil
}

func insertUser(ctx context.Context, tx pgx.Tx, u NewUser) (User, error) {
	var hash *string
	if u.Password != "" {
		hash = new(crypt.HashPassword(u.Password))
	}
	out, err := one[User](ctx, tx, `insert into users (email, name, role, password_hash) values ($1, $2, $3, $4)
		returning `+userColumns, u.Email, strings.TrimSpace(u.Name), u.Role, hash)
	return out, known(err, "someone with this email already exists")
}

func (c *Core) NeedsSetup(ctx context.Context) (bool, error) {
	var none bool
	err := c.db.QueryRow(ctx, `select not exists (select from users)`).Scan(&none)
	return none, err
}

func (c *Core) SetupToken() string { return c.keys.SetupToken() }

// Setup creates the first admin. The token from the server log proves the caller runs the server.
// The company's name goes on everything its customers read, so it is asked for at once.
func (c *Core) Setup(ctx context.Context, token, company string, u NewUser) (User, error) {
	var out User
	if !crypt.Equal(token, c.keys.SetupToken()) {
		return out, &Error{Status: http.StatusForbidden, Message: "the setup code is wrong; find it in the server log"}
	}
	u.Role = "admin"
	if err := u.check(); err != nil {
		return out, err
	}
	company = strings.TrimSpace(company)
	if err := required("the company's name", company, 60); err != nil {
		return out, err
	}
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `lock table users in exclusive mode`); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `select exists (select from users)`).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return conflict("setup is already done")
		}
		var err error
		if out, err = insertUser(ctx, tx, u); err != nil {
			return err
		}
		theme := DefaultTheme
		theme.Name = company
		if err := putSetting(ctx, tx, "theme", theme); err != nil {
			return err
		}
		return c.record(ctx, tx, Actor{out.ID, out.Name}, "", "user.added", out.Name+" set up this instance", nil)
	})
	return out, err
}

var errLogin = &Error{Status: http.StatusUnauthorized, Message: "the email or password is wrong"}

var unusableHash = crypt.HashPassword(crypt.Token(""))

// Login gives ErrCodeNeeded when the password is right and the person uses two-step sign-in.
func (c *Core) Login(ctx context.Context, email, password, code string) (string, User, error) {
	var hash string
	var u User
	email = strings.ToLower(strings.TrimSpace(email))
	err := c.db.QueryRow(ctx, `select id::text, email, name, role, two_step, sso_subject is not null, password_hash is not null, coalesce(password_hash, $2)
		from users where email = $1 and not disabled`, email, unusableHash).Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.TwoStep, &u.SSO, &u.HasPassword, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		// Spend the same time as a real check, so response time does not reveal who has an account.
		crypt.CheckPassword(password, unusableHash)
		return "", u, errLogin
	}
	if err != nil {
		return "", u, err
	}
	if !crypt.CheckPassword(password, hash) {
		return "", u, errLogin
	}
	sso, err := c.ssoSettings(ctx)
	if err != nil {
		return "", u, err
	}
	if sso.Only {
		return "", u, errUseSSO
	}
	// Otherwise someone who found an old password could set up the second step in this person's place.
	if u.SSO && !u.TwoStep && c.NeedsTwoStep(u) {
		return "", u, errSSOLinked
	}
	if u.TwoStep {
		if strings.TrimSpace(code) == "" {
			return "", u, ErrCodeNeeded
		}
		if err := c.useCode(ctx, u.ID, code); err != nil {
			return "", u, err
		}
	}
	token := crypt.Token("")
	_, err = c.db.Exec(ctx, `insert into sessions (token_hash, user_id, expires_at) values ($1, $2, now() + $3)`,
		crypt.Hash(token), u.ID, c.cfg.SessionLength)
	return token, u, err
}

func (c *Core) Logout(ctx context.Context, token string) error {
	_, err := c.db.Exec(ctx, `delete from sessions where token_hash = $1`, crypt.Hash(token))
	return err
}

// SessionUser does not accept a session from the panel, which allows less, or one that waits for a code.
func (c *Core) SessionUser(ctx context.Context, token string) (User, error) {
	u, err := one[struct {
		User
		Came bool `db:"came"`
	}](ctx, c.db, `select u.*, s.sso came from sessions s join (select `+userColumns+` from users) u on u.id = s.user_id::text
		where s.token_hash = $1 and s.key_id is null and not s.waiting and s.expires_at > now() and not u.disabled`, crypt.Hash(token))
	if err != nil || !u.Came {
		return u.User, known(err, "")
	}
	sso, err := c.ssoSettings(ctx)
	u.BySSO, u.ProviderStep = true, sso.SecondStep
	return u.User, err
}

func (c *Core) ListUsers(ctx context.Context) ([]User, error) {
	return many[User](ctx, c.db, `select `+userColumns+` from users order by created_at`)
}

func (c *Core) AddUser(ctx context.Context, actor Actor, u NewUser) (User, error) {
	var out User
	sso, err := c.ssoSettings(ctx)
	if err != nil {
		return out, err
	}
	u.noPassword = sso.Issuer != ""
	if err := u.check(); err != nil {
		return out, err
	}
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) (err error) {
		if out, err = insertUser(ctx, tx, u); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "user.added", out.Name+" added as "+out.Role, nil)
	})
	return out, err
}

func (c *Core) UpdateUser(ctx context.Context, actor Actor, id, role string, disabled bool) (User, error) {
	var out User
	if !slices.Contains(roles, role) {
		return out, invalid("role must be admin, approver or viewer")
	}
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) (err error) {
		if _, err := tx.Exec(ctx, `lock table users in exclusive mode`); err != nil {
			return err
		}
		out, err = one[User](ctx, tx, `update users set role = $2, disabled = $3 where id = $1 returning `+userColumns, id, role, disabled)
		if err != nil {
			return known(err, "")
		}
		var admins int
		if err := tx.QueryRow(ctx, `select count(*) from users where role = 'admin' and not disabled`).Scan(&admins); err != nil {
			return err
		}
		if admins == 0 {
			return conflict("keep at least one active admin")
		}
		if disabled {
			if _, err := tx.Exec(ctx, `delete from sessions where user_id = $1`, id); err != nil {
				return err
			}
		}
		state := "is now " + role
		if disabled {
			state = "was disabled"
		}
		return c.record(ctx, tx, actor, "", "user.changed", out.Name+" "+state, nil)
	})
	return out, err
}

// ChangePassword also ends the user's other sessions.
func (c *Core) ChangePassword(ctx context.Context, u User, current, next, keepToken string) error {
	if err := checkPassword(next); err != nil {
		return err
	}
	if err := c.proveOwner(ctx, u.ID, keepToken, current); err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `update users set password_hash = $2 where id = $1`, u.ID, crypt.HashPassword(next)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from sessions where user_id = $1 and token_hash <> $2`, u.ID, crypt.Hash(keepToken)); err != nil {
			return err
		}
		return c.record(ctx, tx, Actor{u.ID, u.Name}, "", "user.changed", u.Name+" changed their password", nil)
	})
}

// ResetPassword is for the server's operator, when nobody can sign in. It returns a new password, and lets passwords
// work again if single sign-on had replaced them.
func (c *Core) ResetPassword(ctx context.Context, email string) (string, error) {
	password := crypt.Token("")
	return password, c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var id, name string
		err := tx.QueryRow(ctx, `update users set password_hash = $2, disabled = false where email = $1 returning id::text, name`,
			strings.ToLower(strings.TrimSpace(email)), crypt.HashPassword(password)).Scan(&id, &name)
		if err != nil {
			return known(err, "")
		}
		if _, err := tx.Exec(ctx, `delete from sessions where user_id = $1`, id); err != nil {
			return err
		}
		// Whoever runs the server is the last resort, so this lets someone in who has lost their phone too.
		if _, err := tx.Exec(ctx, clearTwoStep, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update settings set value = value || '{"only": false}' where key = 'sso'`); err != nil {
			return err
		}
		return c.record(ctx, tx, Actor{Name: "Server operator"}, "", "user.changed", name+" had their password reset", nil)
	})
}

type APIKey struct {
	ID         string     `json:"id" db:"id"`
	Name       string     `json:"name" db:"name"`
	Hint       string     `json:"hint" db:"hint"`
	Scopes     []string   `json:"scopes" db:"scopes"`
	CreatedAt  time.Time  `json:"created_at" db:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at" db:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at" db:"revoked_at"`
}

const keyColumns = `id::text, name, hint, scopes, created_at, last_used_at, revoked_at`

// Scopes an API key can hold. None of them can approve a deletion.
var Scopes = []string{"consent:write", "requests:write", "requests:read", "restores:write", "steps:confirm", "flags:read", "ai:read", "panel:open"}

func (c *Core) ListKeys(ctx context.Context) ([]APIKey, error) {
	return many[APIKey](ctx, c.db, `select `+keyColumns+` from api_keys order by created_at desc`)
}

// AddKey returns the key itself once. Only its hash is stored.
func (c *Core) AddKey(ctx context.Context, actor Actor, name string, scopes []string) (string, APIKey, error) {
	var out APIKey
	if err := required("name", name, 100); err != nil {
		return "", out, err
	}
	if len(scopes) == 0 {
		return "", out, invalid("choose at least one permission")
	}
	for _, s := range scopes {
		if !slices.Contains(Scopes, s) {
			return "", out, invalid("unknown permission %q", s)
		}
	}
	secret := crypt.Token("vto_")
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) (err error) {
		out, err = one[APIKey](ctx, tx, `insert into api_keys (name, hint, key_hash, scopes) values ($1, $2, $3, $4) returning `+keyColumns,
			name, secret[:8]+"…", crypt.Hash(secret), scopes)
		if err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "key.added", "API key "+name+" created", map[string]any{"scopes": scopes})
	})
	return secret, out, err
}

func (c *Core) RevokeKey(ctx context.Context, actor Actor, id string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `update api_keys set revoked_at = now() where id = $1 and revoked_at is null returning name`, id).Scan(&name)
		if err != nil {
			return known(err, "")
		}
		return c.record(ctx, tx, actor, "", "key.revoked", "API key "+name+" revoked", nil)
	})
}

func (c *Core) FindKey(ctx context.Context, secret string) (APIKey, error) {
	k, err := one[APIKey](ctx, c.db, `update api_keys set last_used_at = now()
		where key_hash = $1 and revoked_at is null returning `+keyColumns, crypt.Hash(secret))
	return k, known(err, "")
}
