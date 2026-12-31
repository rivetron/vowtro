package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/core"
)

type sessionInfo struct {
	NeedsSetup bool            `json:"needs_setup"`
	User       *core.User      `json:"user"`
	Theme      core.Theme      `json:"theme"`
	Modules    map[string]bool `json:"modules"`
	Version    string          `json:"version"`
	// Edition and SourceURL are for the page behind "Protected by Vowtro", which says what this is and where its source is.
	Edition   string `json:"edition"`
	SourceURL string `json:"source_url"`
	// Mark says whether the request form and the notice carry "Protected by Vowtro". ConsentMark says it for
	// the cookie banner and the consent pages.
	Mark        bool   `json:"mark"`
	ConsentMark bool   `json:"consent_mark"`
	NoticeURL   string `json:"notice_url"`
	// TwoStepNeeded says that this person's role cannot do without two-step sign-in.
	TwoStepNeeded bool `json:"two_step_needed"`
	// SSO is there when people can sign in with the company's own account.
	SSO *core.SSODoor `json:"sso,omitempty"`
	// Panel is only there inside the customer's own platform.
	Panel *core.PanelSession `json:"panel,omitempty"`
}

func (a *api) routes(mux *http.ServeMux) {
	c := a.core
	viewer, approver, admin := access{role: "viewer"}, access{role: "approver"}, access{role: "admin"}
	self := access{role: "viewer", early: true}
	id := func(r *http.Request) string { return r.PathValue("id") }

	// Open to everyone.
	mux.HandleFunc("GET /api/v1/session", func(w http.ResponseWriter, r *http.Request) {
		if secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && core.IsPanelToken(secret) {
			who, err := a.panelCaller(r, secret)
			if err != nil {
				a.fail(w, err)
				return
			}
			a.sendSession(w, r, who.user, who.panel)
			return
		}
		user, _, err := a.session(r)
		if err != nil {
			a.fail(w, err)
			return
		}
		a.sendSession(w, r, user, nil)
	})
	mux.HandleFunc("POST /api/v1/setup", a.signIn(func(r *http.Request) (string, core.User, time.Duration, error) {
		in, err := read[struct {
			Code    string `json:"code"`
			Company string `json:"company"`
			core.NewUser
		}](r)
		if err != nil {
			return "", core.User{}, 0, err
		}
		if _, err := c.Setup(r.Context(), strings.TrimSpace(in.Code), in.Company, in.NewUser); err != nil {
			return "", core.User{}, 0, err
		}
		token, user, err := c.Login(r.Context(), in.Email, in.Password, "")
		return token, user, a.cfg.SessionLength, err
	}))
	mux.HandleFunc("POST /api/v1/login", a.signIn(func(r *http.Request) (string, core.User, time.Duration, error) {
		in, err := read[struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			Code     string `json:"code"`
		}](r)
		if err != nil {
			return "", core.User{}, 0, err
		}
		account := strings.ToLower(strings.TrimSpace(in.Email))
		if len(account) > 254 || !a.accounts.allow("email:"+account) || in.Code != "" && a.codes.spent(account) {
			return "", core.User{}, 0, errTooMany
		}
		token, user, err := c.Login(r.Context(), in.Email, in.Password, in.Code)
		if errors.Is(err, core.ErrCodeWrong) {
			a.codes.allow(account)
		}
		return token, user, a.cfg.SessionLength, err
	}))
	mux.HandleFunc("GET /api/v1/public/form", func(w http.ResponseWriter, r *http.Request) {
		err := a.moduleOn(r.Context(), "public_form")
		var out core.RequestForm
		if err == nil {
			out, err = c.GetRequestForm(r.Context(), r.FormValue("lang"))
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		a.reply(w, http.StatusOK, out)
	})
	mux.HandleFunc("POST /api/v1/public/requests", func(w http.ResponseWriter, r *http.Request) {
		mailed, err := a.publicRequest(r)
		if err != nil {
			a.fail(w, err)
			return
		}
		a.reply(w, http.StatusAccepted, map[string]bool{"mailed": mailed})
	})
	// Switching the form off must not break the links that people already have. The link travels in the body, so that
	// it is in no log.
	mux.HandleFunc("POST /api/v1/public/requests/open", func(w http.ResponseWriter, r *http.Request) {
		in, err := read[struct {
			Token    string `json:"token"`
			Language string `json:"language"`
		}](r)
		var out core.OwnRequest
		if err == nil {
			out, err = c.OpenOwnRequest(r.Context(), in.Token, in.Language)
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		a.reply(w, http.StatusOK, out)
	})
	mux.HandleFunc("POST /api/v1/public/requests/confirm", func(w http.ResponseWriter, r *http.Request) {
		in, err := read[struct {
			Token string `json:"token"`
		}](r)
		if err == nil {
			err = c.ConfirmOwnRequest(r.Context(), in.Token)
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		a.reply(w, http.StatusOK, nil)
	})

	mux.HandleFunc("POST /api/v1/public/requests/file", func(w http.ResponseWriter, r *http.Request) {
		in, err := read[struct {
			Token    string `json:"token"`
			Code     string `json:"code"`
			Language string `json:"language"`
			Format   string `json:"format"`
		}](r)
		var out core.File
		if err == nil {
			out, err = c.CollectFile(r.Context(), in.Token, in.Code, in.Language, in.Format)
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		sendFile(w, out)
	})

	// Signed-in people.
	mux.HandleFunc("POST /api/v1/logout", func(w http.ResponseWriter, r *http.Request) {
		who, err := a.authorize(r, self)
		if err == nil {
			err = c.Logout(r.Context(), who.token)
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		a.setCookie(w, a.cookieName(), "", -time.Second)
		a.reply(w, http.StatusOK, nil)
	})
	a.handle(mux, "POST /api/v1/password", self, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Current string `json:"current"`
			Next    string `json:"next"`
		}](r)
		if err != nil {
			return nil, err
		}
		if !a.accounts.allow("password:" + who.user.ID) {
			return nil, errTooMany
		}
		return nil, c.ChangePassword(r.Context(), *who.user, in.Current, in.Next, who.token)
	})
	a.handle(mux, "POST /api/v1/two-step/start", self, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Password string `json:"password"`
		}](r)
		if err != nil {
			return nil, err
		}
		if !a.accounts.allow("password:" + who.user.ID) {
			return nil, errTooMany
		}
		return c.StartTwoStep(r.Context(), *who.user, in.Password, who.token)
	})
	a.handle(mux, "POST /api/v1/two-step/confirm", self, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Code string `json:"code"`
		}](r)
		if err != nil {
			return nil, err
		}
		if !a.accounts.allow("password:" + who.user.ID) {
			return nil, errTooMany
		}
		codes, err := c.ConfirmTwoStep(r.Context(), *who.user, in.Code, who.token)
		return map[string][]string{"recovery_codes": codes}, err
	})
	a.handle(mux, "POST /api/v1/two-step/off", self, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Password string `json:"password"`
			Code     string `json:"code"`
		}](r)
		if err != nil {
			return nil, err
		}
		if !a.accounts.allow("password:" + who.user.ID) {
			return nil, errTooMany
		}
		return nil, c.StopTwoStep(r.Context(), *who.user, in.Password, in.Code, who.token)
	})
	a.handle(mux, "GET /api/v1/overview", viewer, func(r *http.Request, _ caller) (any, error) { return c.GetOverview(r.Context()) })
	a.handle(mux, "GET /api/v1/activity", viewer, func(r *http.Request, _ caller) (any, error) {
		// Anything that is not a number counts as 0, which is UTC.
		offset, _ := strconv.Atoi(r.FormValue("offset"))
		return c.Daily(r.Context(), offset)
	})
	a.handle(mux, "POST /api/v1/usage/page", viewer, func(r *http.Request, _ caller) (any, error) {
		in, err := read[struct {
			Page string `json:"page"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, c.TrackPage(r.Context(), in.Page)
	})
	a.handle(mux, "GET /api/v1/usage", admin, func(r *http.Request, _ caller) (any, error) { return c.Usage(r.Context()) })

	// Requests.
	a.handle(mux, "GET /api/v1/requests", access{role: "viewer", scope: "requests:read"}, func(r *http.Request, _ caller) (any, error) {
		return c.ListRequests(r.Context(), r.FormValue("open") == "true", 200)
	})
	a.handle(mux, "POST /api/v1/requests", access{role: "approver", scope: "requests:write"}, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.RequestInput](r)
		if err != nil {
			return nil, err
		}
		source := "staff"
		if who.key != nil {
			source = "api"
		}
		return c.OpenRequest(r.Context(), who.actor(), source, in)
	})
	a.handle(mux, "GET /api/v1/requests/{id}", access{role: "viewer", scope: "requests:read"}, func(r *http.Request, who caller) (any, error) {
		// Webhooks and emails name a request by its reference, so that works here too.
		which := id(r)
		if strings.HasPrefix(strings.ToUpper(which), "VTO-") {
			var err error
			if which, err = c.RequestID(r.Context(), which); err != nil {
				return nil, err
			}
		}
		return c.GetRequest(r.Context(), which, who.user != nil && core.RoleAtLeast(who.user.Role, "approver"))
	})
	a.handle(mux, "POST /api/v1/requests/{id}/verify", approver, func(r *http.Request, who caller) (any, error) {
		in, err := read[noteInput](r)
		if err != nil {
			return nil, err
		}
		return nil, c.Verify(r.Context(), who.actor(), id(r), in.Note)
	})
	a.handle(mux, "POST /api/v1/requests/{id}/approve", approver, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Round   int           `json:"round"`
			Choices []core.Choice `json:"choices"`
			Answer  string        `json:"answer"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, c.Approve(r.Context(), who.actor(), id(r), in.Round, in.Choices, in.Answer)
	})
	a.handle(mux, "POST /api/v1/requests/{id}/approve/cancel", approver, func(r *http.Request, who caller) (any, error) {
		return nil, c.CancelDeletion(r.Context(), who.actor(), id(r))
	})
	// The copy that someone who asked for their data gets. Every look at it is noted, so it is not a GET.
	a.handle(mux, "POST /api/v1/requests/{id}/copy", approver, func(r *http.Request, who caller) (any, error) {
		return c.LookAtCopy(r.Context(), who.actor(), id(r))
	})
	a.handle(mux, "POST /api/v1/requests/{id}/copy/again", approver, func(r *http.Request, who caller) (any, error) {
		return nil, c.GatherAgain(r.Context(), who.actor(), id(r))
	})
	a.handle(mux, "POST /api/v1/requests/{id}/copy/file", approver, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Check    string          `json:"check"`
			LeaveOut []core.LeaveOut `json:"leave_out"`
			Format   string          `json:"format"`
		}](r)
		if err != nil {
			return nil, err
		}
		return c.TakeCopy(r.Context(), who.actor(), id(r), in.Check, in.LeaveOut, in.Format)
	})
	a.handle(mux, "POST /api/v1/requests/{id}/copy/send", approver, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Check    string          `json:"check"`
			LeaveOut []core.LeaveOut `json:"leave_out"`
			Answer   string          `json:"answer"`
		}](r)
		if err != nil {
			return nil, err
		}
		return c.SendCopy(r.Context(), who.actor(), id(r), in.Check, in.LeaveOut, in.Answer)
	})
	a.handle(mux, "POST /api/v1/requests/{id}/copy/code", approver, func(r *http.Request, who caller) (any, error) {
		return c.NewFileCode(r.Context(), who.actor(), id(r))
	})
	a.handle(mux, "POST /api/v1/requests/{id}/finish", approver, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Outcome   string `json:"outcome"`
			Answer    string `json:"answer"`
			Answered  bool   `json:"answered"`
			NewSignup bool   `json:"new_signup"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, c.Finish(r.Context(), who.actor(), id(r), in.Outcome, in.Answer, in.Answered, in.NewSignup)
	})
	a.handle(mux, "POST /api/v1/tasks/{id}/retry", approver, func(r *http.Request, who caller) (any, error) {
		return nil, c.RetryTask(r.Context(), who.actor(), id(r))
	})
	a.handle(mux, "POST /api/v1/tasks/{id}/approve", approver, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Rows int `json:"rows"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, c.ApproveMore(r.Context(), who.actor(), id(r), in.Rows)
	})
	a.handle(mux, "PUT /api/v1/deletions/pause", approver, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Reason string `json:"reason"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, c.PauseDeletions(r.Context(), who.actor(), in.Reason)
	})
	a.handle(mux, "DELETE /api/v1/deletions/pause", approver, func(r *http.Request, who caller) (any, error) {
		return nil, c.ResumeDeletions(r.Context(), who.actor())
	})
	a.handle(mux, "POST /api/v1/tasks/{id}/confirm", access{role: "approver", scope: "steps:confirm"}, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.Confirmation](r)
		if err != nil {
			return nil, err
		}
		if who.key != nil {
			return nil, c.ConfirmAsked(r.Context(), who.actor(), id(r), in)
		}
		return nil, c.ConfirmTask(r.Context(), who.actor(), id(r), in)
	})

	// Data map.
	a.handle(mux, "GET /api/v1/purposes", viewer, func(r *http.Request, _ caller) (any, error) { return c.ListPurposes(r.Context()) })
	a.handle(mux, "PUT /api/v1/purposes", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.Purpose](r)
		if err != nil {
			return nil, err
		}
		return c.SavePurpose(r.Context(), who.actor(), in)
	})
	a.handle(mux, "GET /api/v1/kinds", viewer, func(*http.Request, caller) (any, error) { return connector.Kinds(), nil })
	a.handle(mux, "GET /api/v1/systems", viewer, func(r *http.Request, _ caller) (any, error) { return c.ListSystems(r.Context()) })
	saveSystem := func(r *http.Request, who caller) (any, error) {
		in, err := read[core.SystemInput](r)
		if err != nil {
			return nil, err
		}
		return c.SaveSystem(r.Context(), who.actor(), id(r), in)
	}
	a.handle(mux, "POST /api/v1/systems", admin, saveSystem)
	a.handle(mux, "PUT /api/v1/systems/{id}", admin, saveSystem)
	a.handle(mux, "DELETE /api/v1/systems/{id}", admin, func(r *http.Request, who caller) (any, error) {
		return nil, c.ArchiveSystem(r.Context(), who.actor(), id(r))
	})
	a.handle(mux, "GET /api/v1/systems/{id}/config", admin, func(r *http.Request, _ caller) (any, error) {
		return c.SystemConfig(r.Context(), id(r))
	})
	a.handle(mux, "GET /api/v1/systems/{id}/match-key", admin, func(r *http.Request, _ caller) (any, error) {
		key, err := c.MatchKey(r.Context(), id(r))
		return map[string]string{"match_key": key}, err
	})
	a.handle(mux, "POST /api/v1/systems/{id}/test", admin, func(r *http.Request, _ caller) (any, error) {
		return c.TestSystem(r.Context(), id(r))
	})
	a.handle(mux, "POST /api/v1/systems/{id}/restored", access{role: "approver", scope: "restores:write"}, func(r *http.Request, who caller) (any, error) {
		return nil, c.ReportRestore(r.Context(), who.actor(), id(r))
	})
	a.handle(mux, "POST /api/v1/systems/{id}/fields", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.FieldAnswer](r)
		if err != nil {
			return nil, err
		}
		return nil, c.AnswerField(r.Context(), who.actor(), id(r), in)
	})
	a.handle(mux, "POST /api/v1/databases/look", admin, func(r *http.Request, _ caller) (any, error) {
		in, err := read[core.ServerInput](r)
		if err != nil {
			return nil, err
		}
		return c.LookAtServer(r.Context(), in)
	})
	a.handle(mux, "POST /api/v1/databases", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.DatabaseInput](r)
		if err != nil {
			return nil, err
		}
		return c.AddDatabase(r.Context(), who.actor(), in)
	})
	suggestions := access{role: "viewer", module: "suggestions"}
	a.handle(mux, "GET /api/v1/suggestions", suggestions, func(r *http.Request, _ caller) (any, error) { return c.ListSuggestions(r.Context()) })
	suggestions.role = "admin"
	a.handle(mux, "POST /api/v1/suggestions/scan", suggestions, func(r *http.Request, _ caller) (any, error) { return nil, c.ScanNow(r.Context()) })
	a.handle(mux, "POST /api/v1/suggestions/{id}/dismiss", suggestions, func(r *http.Request, who caller) (any, error) {
		return nil, c.DismissSuggestion(r.Context(), who.actor(), id(r))
	})

	// Evidence.
	a.handle(mux, "GET /api/v1/evidence", viewer, func(r *http.Request, _ caller) (any, error) {
		before, _ := strconv.ParseInt(r.FormValue("before"), 10, 64)
		return c.ListEvidence(r.Context(), before, 100)
	})
	a.handle(mux, "GET /api/v1/evidence/verify", viewer, func(r *http.Request, _ caller) (any, error) { return c.VerifyEvidence(r.Context()) })
	mux.HandleFunc("GET /api/v1/evidence/export", a.exportEvidence)
	a.handle(mux, "GET /api/v1/evidence/stamps", viewer, func(r *http.Request, _ caller) (any, error) { return c.ListStamps(r.Context()) })
	a.handle(mux, "POST /api/v1/evidence/stamps", admin, func(r *http.Request, _ caller) (any, error) { return nil, c.StampNow(r.Context()) })
	a.handle(mux, "PUT /api/v1/evidence/stamps/service", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			URL string `json:"url"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, c.SetStampService(r.Context(), who.actor(), in.URL)
	})
	mux.HandleFunc("GET /api/v1/evidence/stamps/{id}/token", func(w http.ResponseWriter, r *http.Request) {
		_, err := a.authorize(r, viewer)
		var token []byte
		if err == nil {
			seq, _ := strconv.ParseInt(id(r), 10, 64)
			token, err = c.StampToken(r.Context(), seq)
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		sendFile(w, core.File{Name: "vowtro-evidence-" + id(r) + ".tst", Type: "application/timestamp-token", Body: token})
	})

	a.extraRoutes(mux)
	a.lawRoutes(mux)
	a.settingsRoutes(mux)
	a.websiteRoutes(mux)
	a.consentRoutes(mux)
	a.panelRoutes(mux)
	a.ssoRoutes(mux)
}

type noteInput struct {
	Note string `json:"note"`
}

func (a *api) sendSession(w http.ResponseWriter, r *http.Request, user *core.User, panel *core.PanelSession) {
	out := sessionInfo{User: user, Panel: panel, Modules: map[string]bool{}, Edition: core.Edition, SourceURL: a.cfg.SourceURL}
	// Strangers have no use for the version, unless they look for an old one.
	if user != nil {
		out.Version = a.version
		out.TwoStepNeeded = a.core.NeedsTwoStep(*user)
	}
	var err error
	if out.NeedsSetup, err = a.core.NeedsSetup(r.Context()); err == nil {
		out.Theme, err = a.core.GetTheme(r.Context())
	}
	if err == nil {
		out.NoticeURL, err = a.core.NoticeURL(r.Context())
	}
	if err == nil {
		var plan core.PlanStatus
		plan, err = a.core.GetPlan(r.Context())
		out.Mark, out.ConsentMark = plan.Plan.Mark, plan.Plan.ConsentMark
	}
	if err == nil {
		out.SSO, err = a.core.SSODoor(r.Context())
	}
	modules, merr := a.core.ListModules(r.Context())
	if err == nil {
		err = merr
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	for _, m := range modules {
		out.Modules[m.Key] = m.Enabled
	}
	a.reply(w, http.StatusOK, out)
}

func (a *api) signIn(login func(*http.Request) (string, core.User, time.Duration, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.signIns.allow(a.clientIP(r)) {
			a.fail(w, errTooMany)
			return
		}
		token, user, life, err := login(r)
		if err != nil {
			if !errors.Is(err, core.ErrCodeNeeded) {
				a.log.Warn("sign-in refused", "address", a.clientIP(r), "user", user.ID, "reason", err.Error())
			}
			a.fail(w, err)
			return
		}
		a.log.Info("signed in", "address", a.clientIP(r), "user", user.ID)
		a.setCookie(w, a.cookieName(), token, life)
		a.sendSession(w, r, &user, nil)
	}
}

// publicRequest always answers the same way, so the form never reveals whether someone is known.
// It says whether an email went out, which does not depend on that either.
func (a *api) publicRequest(r *http.Request) (bool, error) {
	if err := a.moduleOn(r.Context(), "public_form"); err != nil {
		return false, err
	}
	if !a.public.allow(a.clientIP(r)) {
		return false, errTooMany
	}
	in, err := read[struct {
		Kind     string       `json:"kind"`
		Subject  core.Subject `json:"subject"`
		Purposes []string     `json:"purposes"`
		Message  string       `json:"message"`
		Language string       `json:"language"`
	}](r)
	if err != nil {
		return false, err
	}
	// Strangers must not fill someone's inbox. The request itself still counts, and the team checks it by hand.
	quiet := in.Subject.Email != "" && !a.mayMail(in.Subject.Email)
	out, err := a.core.OpenRequest(r.Context(), core.Actor{Name: "Request form"}, "public",
		core.RequestInput{Kind: in.Kind, Subject: in.Subject, Purposes: in.Purposes, Message: in.Message, Language: in.Language, Quiet: quiet})
	return out.Mailed, err
}

// exportEvidence streams every entry, newest first, as one JSON object per line.
func (a *api) exportEvidence(w http.ResponseWriter, r *http.Request) {
	if _, err := a.authorize(r, access{role: "viewer"}); err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="vowtro-evidence.ndjson"`)
	enc := json.NewEncoder(w)
	for before := int64(0); ; {
		rows, err := a.core.ListEvidence(r.Context(), before, 1000)
		if err != nil {
			a.log.Error("exporting evidence", "error", err)
			// Break the connection, so a partial file is not mistaken for a full one.
			panic(http.ErrAbortHandler)
		}
		for _, e := range rows {
			if enc.Encode(e) != nil {
				return
			}
			before = e.Seq
		}
		if len(rows) < 1000 || before == 1 {
			return
		}
	}
}
