package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rivetron/vowtro/internal/core"
)

func (a *api) ssoRoutes(mux *http.ServeMux) {
	c := a.core
	admin := access{role: "admin"}
	a.handle(mux, "GET /api/v1/sso", admin, func(r *http.Request, _ caller) (any, error) { return c.GetSSO(r.Context()) })
	a.handle(mux, "PUT /api/v1/sso", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.SSOInput](r)
		if err != nil {
			return nil, err
		}
		return c.SetSSO(r.Context(), who.actor(), who.token, in)
	})
	a.handle(mux, "DELETE /api/v1/sso", admin, func(r *http.Request, who caller) (any, error) {
		return nil, c.RemoveSSO(r.Context(), who.actor())
	})
	a.handle(mux, "DELETE /api/v1/users/{id}/sso", admin, func(r *http.Request, who caller) (any, error) {
		return nil, c.UnlinkSSO(r.Context(), who.actor(), r.PathValue("id"))
	})

	// The browser itself opens these two, so they answer with another page and never with JSON.
	mux.HandleFunc("GET /api/v1/sso/start", func(w http.ResponseWriter, r *http.Request) {
		if !a.providers.allow(a.clientIP(r)) {
			a.backToSignIn(w, r, "/", errTooMany)
			return
		}
		address, trip, err := c.StartSSO(r.Context(), r.FormValue("to"))
		if err != nil {
			a.backToSignIn(w, r, "/", err)
			return
		}
		a.setCookie(w, a.tripCookie(), trip, 10*time.Minute)
		a.redirect(w, r, address)
	})
	mux.HandleFunc("GET /api/v1/sso/callback", func(w http.ResponseWriter, r *http.Request) {
		if !a.providers.allow(a.clientIP(r)) {
			a.backToSignIn(w, r, "/", errTooMany)
			return
		}
		trip := ""
		if cookie, err := r.Cookie(a.tripCookie()); err == nil {
			trip = cookie.Value
		}
		a.setCookie(w, a.tripCookie(), "", -time.Second)
		s, err := c.FinishSSO(r.Context(), trip, r.FormValue("state"), r.FormValue("code"))
		if err != nil {
			a.backToSignIn(w, r, s.To, err)
			return
		}
		a.setCookie(w, a.cookieName(), s.Token, s.Life)
		if s.Waiting {
			a.redirect(w, r, withReason(s.To, "code"))
			return
		}
		a.log.Info("signed in", "address", a.clientIP(r), "user", s.User.ID, "by", "sso")
		a.redirect(w, r, s.To)
	})
	mux.HandleFunc("POST /api/v1/sso/code", a.signIn(func(r *http.Request) (string, core.User, time.Duration, error) {
		in, err := read[struct {
			Code string `json:"code"`
		}](r)
		if err != nil {
			return "", core.User{}, 0, err
		}
		cookie, err := r.Cookie(a.cookieName())
		if err != nil {
			return "", core.User{}, 0, core.ErrSSOExpired
		}
		user, err := c.WaitingUser(r.Context(), cookie.Value)
		if errors.Is(err, core.ErrNotFound) {
			err = core.ErrSSOExpired
		}
		if err != nil {
			return "", user, 0, err
		}
		// Wrong codes only count once they were checked. The first limit counts before, so it also stops tries sent all at once.
		if !a.accounts.allow("code:"+user.ID) || a.codes.spent(user.Email) {
			return "", user, 0, errTooMany
		}
		s, err := c.FinishWaiting(r.Context(), user, cookie.Value, in.Code)
		if errors.Is(err, core.ErrCodeWrong) {
			a.codes.allow(user.Email)
		}
		return s.Token, user, s.Life, err
	}))
}

func (a *api) tripCookie() string { return a.cookieName() + "-trip" }

func (a *api) redirect(w http.ResponseWriter, r *http.Request, to string) {
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// backToSignIn shows the sign-in page again, which has words for each reason.
func (a *api) backToSignIn(w http.ResponseWriter, r *http.Request, to string, err error) {
	reason := "failed"
	if e, ok := errors.AsType[*core.Error](err); !ok {
		a.log.Error("single sign-on failed", "error", err)
	} else if a.log.Warn("sign-in refused", "address", a.clientIP(r), "reason", e.Message, "by", "sso"); e == errTooMany {
		reason = "many"
	} else if e.Code != "" {
		reason = e.Code
	}
	a.redirect(w, r, withReason(to, reason))
}

func withReason(to, reason string) string {
	path, query, _ := strings.Cut(to, "?")
	values, _ := url.ParseQuery(query)
	values.Set("sso", reason)
	return path + "?" + values.Encode()
}
