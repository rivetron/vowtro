package api

import (
	"io"
	"net/http"
	"strings"

	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/crypt"
)

// mayMail keeps strangers from filling someone's inbox. It counts known and unknown addresses alike.
func (a *api) mayMail(email string) bool {
	return a.mails.allow(string(crypt.Hash(strings.ToLower(strings.TrimSpace(email)))))
}

// consentRoutes serve the consent page, what the team does with it, and WhatsApp.
func (a *api) consentRoutes(mux *http.ServeMux) {
	c := a.core
	viewer := access{role: "viewer", module: "consent"}
	approver := access{role: "approver", module: "consent"}
	admin := access{role: "admin", module: "consent"}
	write := access{role: "approver", scope: "consent:write", module: "consent"}

	// Open to everyone.
	open := func(pattern string, answer func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			err := a.moduleOn(r.Context(), "consent")
			var out any
			if err == nil {
				out, err = answer(r)
			}
			// Any website may ask for the questions. They are the same for everyone.
			if r.Method == http.MethodGet {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}
			if err != nil {
				a.fail(w, err)
				return
			}
			a.reply(w, http.StatusOK, out)
		})
	}
	mayMail := func(r *http.Request, email string) error {
		if !a.consents.allow(a.clientIP(r)) || !a.mayMail(email) {
			return errTooMany
		}
		return nil
	}
	open("GET /api/v1/public/consent", func(r *http.Request) (any, error) { return c.OpenPage(r.Context(), r.FormValue("lang")) })
	open("GET /api/v1/public/consent/words", func(r *http.Request) (any, error) { return c.OpenWords(r.Context(), r.FormValue("lang")) })
	open("POST /api/v1/public/consent", func(r *http.Request) (any, error) {
		in, err := read[core.OpenAnswer](r)
		if err == nil {
			err = mayMail(r, in.Email)
		}
		if err != nil {
			return nil, err
		}
		return nil, c.AnswerOpenly(r.Context(), in)
	})
	open("POST /api/v1/public/consent/link", func(r *http.Request) (any, error) {
		in, err := read[struct {
			Email    string `json:"email"`
			Language string `json:"language"`
		}](r)
		if err == nil {
			err = mayMail(r, in.Email)
		}
		if err != nil {
			return nil, err
		}
		return nil, c.SendChoicesLink(r.Context(), in.Email, in.Language)
	})
	// The link travels in the body, so that it is in no log.
	open("POST /api/v1/public/consent/open", func(r *http.Request) (any, error) {
		in, err := read[struct {
			Token    string `json:"token"`
			Language string `json:"language"`
		}](r)
		if err != nil {
			return nil, err
		}
		return c.OpenPrivatePage(r.Context(), in.Token, in.Language)
	})
	open("POST /api/v1/public/consent/answer", func(r *http.Request) (any, error) {
		in, err := read[core.PrivateAnswer](r)
		if err != nil {
			return nil, err
		}
		return nil, c.AnswerPrivately(r.Context(), in)
	})
	mux.HandleFunc("GET /api/v1/public/whatsapp", func(w http.ResponseWriter, r *http.Request) {
		if err := c.CheckWhatsAppCallback(r.Context(), r.FormValue("hub.verify_token")); err != nil {
			a.fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, r.FormValue("hub.challenge"))
	})
	open("POST /api/v1/public/whatsapp", func(r *http.Request) (any, error) {
		// Meta sends up to 1000 updates in one call.
		body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 4<<20))
		if err != nil {
			return nil, errTooLong
		}
		return nil, c.ReceiveWhatsApp(r.Context(), body, r.Header.Get("X-Hub-Signature-256"))
	})

	// Records.
	a.handle(mux, "GET /api/v1/consents", viewer, func(r *http.Request, _ caller) (any, error) {
		return c.ListConsents(r.Context(), r.FormValue("unproven") == "true", 200)
	})
	a.handle(mux, "POST /api/v1/consents", write, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.ConsentInput](r)
		if err != nil {
			return nil, err
		}
		channel := "staff"
		if who.key != nil {
			channel = "api"
		}
		return c.GrantConsent(r.Context(), who.actor(), channel, in)
	})
	// The person travels in the body, so their email never reaches an access log.
	a.handle(mux, "POST /api/v1/consents/lookup", write, func(r *http.Request, _ caller) (any, error) {
		in, err := read[core.Subject](r)
		if err != nil {
			return nil, err
		}
		return c.ConsentsOf(r.Context(), in)
	})
	a.handle(mux, "GET /api/v1/consents/{id}/proof", viewer, func(r *http.Request, _ caller) (any, error) {
		return c.ProofOf(r.Context(), r.PathValue("id"))
	})
	a.handle(mux, "POST /api/v1/consents/import", approver, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.ImportInput](r)
		if err != nil {
			return nil, err
		}
		return c.ImportConsents(r.Context(), who.actor(), in)
	})

	// Asking.
	a.handle(mux, "GET /api/v1/asks", viewer, func(r *http.Request, _ caller) (any, error) { return c.ListAsks(r.Context()) })
	a.handle(mux, "POST /api/v1/asks", write, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.AskInput](r)
		if err != nil {
			return nil, err
		}
		return c.Ask(r.Context(), who.actor(), in)
	})
	a.handle(mux, "GET /api/v1/consent-page", viewer, func(r *http.Request, _ caller) (any, error) { return c.GetConsentPage(r.Context()) })
	a.handle(mux, "PUT /api/v1/consent-page", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.ConsentPage](r)
		if err != nil {
			return nil, err
		}
		if err := c.SetConsentPage(r.Context(), who.actor(), in); err != nil {
			return nil, err
		}
		return c.GetConsentPage(r.Context())
	})
	a.handle(mux, "GET /api/v1/whatsapp", admin, func(r *http.Request, _ caller) (any, error) { return c.GetWhatsApp(r.Context()) })
	a.handle(mux, "PUT /api/v1/whatsapp", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.WhatsAppInput](r)
		if err != nil {
			return nil, err
		}
		return c.SetWhatsApp(r.Context(), who.actor(), in)
	})
	a.handle(mux, "DELETE /api/v1/whatsapp", admin, func(r *http.Request, who caller) (any, error) {
		return nil, c.RemoveWhatsApp(r.Context(), who.actor())
	})
}
