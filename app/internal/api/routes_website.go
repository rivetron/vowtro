package api

import (
	"net/http"
	"slices"

	"github.com/rivetron/vowtro/internal/core"
)

const choicesPath = "/api/v1/public/banner/choices"

// websiteRoutes serve what the customer's own visitors see: the cookie banner and the privacy notice.
func (a *api) websiteRoutes(mux *http.ServeMux) {
	c := a.core
	viewer, admin := access{role: "viewer", module: "cookies"}, access{role: "admin", module: "cookies"}

	// These two answer other origins. BannerFor and SaveChoice refuse the ones that are not on the list.
	crossOrigin := func(w http.ResponseWriter, r *http.Request, answer func(origin string) (any, error)) {
		origin := r.Header.Get("Origin")
		w.Header().Set("Vary", "Origin")
		err := a.moduleOn(r.Context(), "cookies")
		var out any
		if err == nil {
			out, err = answer(origin)
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}
		a.reply(w, http.StatusOK, out)
	}
	mux.HandleFunc("GET /api/v1/public/banner", func(w http.ResponseWriter, r *http.Request) {
		crossOrigin(w, r, func(origin string) (any, error) { return c.BannerFor(r.Context(), origin, r.FormValue("lang")) })
	})
	mux.HandleFunc("POST "+choicesPath, func(w http.ResponseWriter, r *http.Request) {
		crossOrigin(w, r, func(origin string) (any, error) {
			if !a.choices.allow(a.clientIP(r)) {
				return nil, errTooMany
			}
			in, err := read[core.BannerChoice](r)
			if err != nil {
				return nil, err
			}
			return nil, c.SaveChoice(r.Context(), origin, in)
		})
	})

	a.handle(mux, "GET /api/v1/languages", access{role: "viewer"}, func(r *http.Request, _ caller) (any, error) { return c.GetLanguages(r.Context()) })
	a.handle(mux, "PUT /api/v1/languages", access{role: "admin"}, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.Languages](r)
		if err != nil {
			return nil, err
		}
		if err := c.SetLanguages(r.Context(), who.actor(), in); err != nil {
			return nil, err
		}
		return c.GetLanguages(r.Context())
	})

	a.handle(mux, "GET /api/v1/banner", viewer, func(r *http.Request, _ caller) (any, error) {
		b, err := c.GetBanner(r.Context())
		if err != nil {
			return nil, err
		}
		counts, err := c.CountChoices(r.Context())
		if err != nil {
			return nil, err
		}
		languages, err := c.GetLanguages(r.Context())
		if err != nil {
			return nil, err
		}
		shown, err := c.BannerFor(r.Context(), "", languages.Own)
		// Visitors do not get the banner in these until the team translates what it changed.
		unfinished := []string{}
		for _, l := range languages.On {
			if !slices.Contains(shown.Languages, l.Code) {
				unfinished = append(unfinished, l.Code)
			}
		}
		return map[string]any{"banner": b, "counts": counts, "shown": shown, "unfinished": unfinished}, err
	})
	a.handle(mux, "PUT /api/v1/banner", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.BannerInput](r)
		if err != nil {
			return nil, err
		}
		return c.SetBanner(r.Context(), who.actor(), in)
	})
	a.handle(mux, "GET /api/v1/banner/choices", viewer, func(r *http.Request, _ caller) (any, error) {
		return c.ListChoices(r.Context(), r.FormValue("visitor"))
	})

	mux.HandleFunc("GET /api/v1/public/notice", func(w http.ResponseWriter, r *http.Request) {
		err := a.moduleOn(r.Context(), "notice")
		var out core.PublicNotice
		if err == nil {
			out, err = c.PublicNotice(r.Context(), r.FormValue("lang"))
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		a.reply(w, http.StatusOK, out)
	})
	viewer.module, admin.module = "notice", "notice"
	a.handle(mux, "GET /api/v1/notice", viewer, func(r *http.Request, _ caller) (any, error) { return c.GetNotice(r.Context()) })
	a.handle(mux, "POST /api/v1/notice", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Sections     []core.Section            `json:"sections"`
			Translations map[string][]core.Section `json:"translations"`
		}](r)
		if err != nil {
			return nil, err
		}
		return c.PublishNotice(r.Context(), who.actor(), in.Sections, in.Translations)
	})
}
