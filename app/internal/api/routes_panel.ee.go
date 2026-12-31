// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package api

import (
	"net/http"

	"github.com/rivetron/vowtro/internal/core"
)

func (a *api) panelRoutes(mux *http.ServeMux) {
	c := a.core
	admin := access{role: "admin"}
	a.handle(mux, "GET /api/v1/panel", admin, func(r *http.Request, _ caller) (any, error) { return c.GetPanel(r.Context()) })
	a.handle(mux, "PUT /api/v1/panel", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.PanelSettings](r)
		if err != nil {
			return nil, err
		}
		return nil, c.SavePanel(r.Context(), who.actor(), in)
	})

	// The customer's server calls this for someone who is signed in there.
	a.handle(mux, "POST /api/v1/panel/sessions", access{scope: "panel:open", module: "panel"}, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Email string `json:"email"`
			// Person is the customer that the card is about.
			Person *core.Subject `json:"person"`
		}](r)
		if err != nil {
			return nil, err
		}
		out, err := c.OpenPanel(r.Context(), *who.key, in.Email, in.Person)
		if err == nil {
			a.log.Info("panel opened", "user", out.UserID, "platform", who.key.Name)
		}
		return out, err
	})
	a.handle(mux, "GET /api/v1/panel/person", access{panel: true, person: true}, func(r *http.Request, who caller) (any, error) {
		return c.GetPersonCard(r.Context(), *who.panel)
	})
	a.handle(mux, "POST /api/v1/panel/confirm", access{panel: true}, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Code string `json:"code"`
		}](r)
		if err != nil {
			return nil, err
		}
		// Shared with the sign-in page, so that this is not a second place to guess codes.
		if !a.codes.allow(who.user.Email) {
			return nil, errTooMany
		}
		out, err := c.ConfirmPanel(r.Context(), *who.user, *who.panel, who.token, in.Code)
		if err != nil {
			a.log.Warn("panel not confirmed", "address", a.clientIP(r), "user", who.user.ID, "reason", err.Error())
			return nil, err
		}
		a.log.Info("panel confirmed", "address", a.clientIP(r), "user", who.user.ID, "platform", who.panel.Platform)
		return out, nil
	})
}
