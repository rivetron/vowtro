package core

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/crypt"
)

const (
	codeLife      = 30
	recoveryCodes = 8
)

var (
	// ErrCodeNeeded and ErrCodeWrong are only given after the right password.
	ErrCodeNeeded = &Error{Status: http.StatusUnauthorized, Message: "enter the code from your authenticator app", Code: "two_step"}
	ErrCodeWrong  = &Error{Status: http.StatusUnauthorized, Message: "that code is wrong or was already used", Code: "two_step"}
	// ErrTwoStepMissing goes to someone signed in with only a password, whose role needs more.
	ErrTwoStepMissing = &Error{Status: http.StatusForbidden, Message: "set up two-step sign-in first; everyone who can approve deletions needs it", Code: "two_step_missing"}
)

// TOTP is the code an authenticator app shows during one 30-second step (RFC 6238). Those apps expect SHA-1,
// and its known weakness does not matter for a keyed hash.
func TOTP(secret []byte, step int64) string {
	m := hmac.New(sha1.New, secret)
	binary.Write(m, binary.BigEndian, step)
	h := m.Sum(nil)
	at := h[len(h)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(h[at:])&0x7fffffff)%1_000_000)
}

// useCode accepts a current code from the app or a recovery code. Either works once.
func (c *Core) useCode(ctx context.Context, userID, code string) error {
	var sealed []byte
	if err := c.db.QueryRow(ctx, `select totp_enc from users where id = $1`, userID).Scan(&sealed); err != nil {
		return known(err, "")
	}
	if sealed == nil {
		return ErrCodeWrong
	}
	secret, err := c.keys.Open("totp:"+userID, sealed)
	if err != nil {
		return err
	}
	code = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(code))
	// The step before and after are fine too, for a phone whose clock is a little off.
	now := time.Now().Unix() / codeLife
	for step := now - 1; step <= now+1; step++ {
		if !crypt.Equal(code, TOTP(secret, step)) {
			continue
		}
		tag, err := c.db.Exec(ctx, `update users set totp_step = $2 where id = $1 and totp_step < $2`, userID, step)
		if err != nil || tag.RowsAffected() == 1 {
			return err
		}
		return ErrCodeWrong
	}
	tag, err := c.db.Exec(ctx, `update users set recovery_hashes = array_remove(recovery_hashes, $2) where id = $1 and $2 = any(recovery_hashes)`,
		userID, crypt.Hash(code))
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	return ErrCodeWrong
}

// NeedsTwoStep is true for everyone who can approve deletions, unless the company's provider has asked already.
func (c *Core) NeedsTwoStep(u User) bool {
	return !c.cfg.TwoStepOptional && !u.ProviderStep && RoleAtLeast(u.Role, "approver")
}

// TwoStepStart is what a person puts into their authenticator app: the picture, or the secret by hand.
type TwoStepStart struct {
	Secret string `json:"secret"`
	QR     string `json:"qr"`
}

// StartTwoStep makes a new secret. Nothing changes at sign-in until ConfirmTwoStep.
func (c *Core) StartTwoStep(ctx context.Context, u User, password, token string) (TwoStepStart, error) {
	var out TwoStepStart
	if err := c.proveOwner(ctx, u.ID, token, password); err != nil {
		return out, err
	}
	secret := make([]byte, 20)
	rand.Read(secret)
	tag, err := c.db.Exec(ctx, `update users set totp_enc = $2, totp_step = 0 where id = $1 and not two_step`, u.ID, c.keys.Seal("totp:"+u.ID, secret))
	if err != nil {
		return out, err
	}
	if tag.RowsAffected() == 0 {
		return out, conflict("two-step sign-in is already on; switch it off first")
	}
	out.Secret = base32.StdEncoding.EncodeToString(secret)
	out.QR, err = qrImage("otpauth://totp/" + url.PathEscape("Vowtro:"+u.Email) + "?issuer=Vowtro&secret=" + out.Secret)
	return out, err
}

// ConfirmTwoStep switches it on once a code proves that the app works. It returns the recovery codes, once.
func (c *Core) ConfirmTwoStep(ctx context.Context, u User, code, keepToken string) ([]string, error) {
	if u.TwoStep {
		return nil, conflict("two-step sign-in is already on; switch it off first")
	}
	if err := c.useCode(ctx, u.ID, code); err != nil {
		if err == ErrCodeWrong {
			// Not a 401: the person is signed in.
			return nil, invalid("%s", ErrCodeWrong.Message)
		}
		return nil, err
	}
	codes, hashes := make([]string, recoveryCodes), make([][]byte, recoveryCodes)
	for i := range codes {
		b := make([]byte, 10)
		rand.Read(b)
		s := base32.StdEncoding.EncodeToString(b)
		codes[i], hashes[i] = s[:4]+"-"+s[4:8]+"-"+s[8:12]+"-"+s[12:], crypt.Hash(s)
	}
	return codes, c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `update users set two_step = true, recovery_hashes = $2 where id = $1`, u.ID, hashes); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from sessions where user_id = $1 and token_hash <> $2`, u.ID, crypt.Hash(keepToken)); err != nil {
			return err
		}
		return c.record(ctx, tx, Actor{u.ID, u.Name}, "", "user.changed", u.Name+" switched two-step sign-in on", nil)
	})
}

const clearTwoStep = `update users set two_step = false, totp_enc = null, totp_step = 0, recovery_hashes = '{}' where id = $1 and two_step returning name`

// StopTwoStep needs both steps again, so a browser left open is not enough to switch it off.
func (c *Core) StopTwoStep(ctx context.Context, u User, password, code, token string) error {
	if err := c.proveOwner(ctx, u.ID, token, password); err != nil {
		return err
	}
	if err := c.useCode(ctx, u.ID, code); err != nil {
		if err == ErrCodeWrong {
			return invalid("%s", ErrCodeWrong.Message)
		}
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, clearTwoStep, u.ID); err != nil {
			return err
		}
		return c.record(ctx, tx, Actor{u.ID, u.Name}, "", "user.changed", u.Name+" switched two-step sign-in off", nil)
	})
}

// ResetTwoStep lets an admin help someone who lost their phone and their recovery codes.
func (c *Core) ResetTwoStep(ctx context.Context, actor Actor, id string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(ctx, clearTwoStep, id).Scan(&name); err != nil {
			return known(err, "")
		}
		if _, err := tx.Exec(ctx, `delete from sessions where user_id = $1`, id); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "user.changed", name+" had two-step sign-in reset", nil)
	})
}
