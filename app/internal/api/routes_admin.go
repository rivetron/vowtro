package api

import (
	"io"
	"net/http"
	"time"

	"github.com/rivetron/vowtro/internal/core"
)

func (a *api) extraRoutes(mux *http.ServeMux) {
	c := a.core
	id := func(r *http.Request) string { return r.PathValue("id") }
	at := func(role, module string) access { return access{role: role, module: module} }

	a.handle(mux, "GET /api/v1/vendors", at("viewer", "vendors"), func(r *http.Request, _ caller) (any, error) { return c.ListVendors(r.Context()) })
	a.handle(mux, "PUT /api/v1/vendors", at("approver", "vendors"), func(r *http.Request, who caller) (any, error) {
		in, err := read[core.Vendor](r)
		if err != nil {
			return nil, err
		}
		return c.SaveVendor(r.Context(), who.actor(), in)
	})
	a.handle(mux, "DELETE /api/v1/vendors/{id}", at("approver", "vendors"), func(r *http.Request, who caller) (any, error) {
		return nil, c.RemoveVendor(r.Context(), who.actor(), id(r))
	})

	a.handle(mux, "GET /api/v1/incidents", at("viewer", "incidents"), func(r *http.Request, _ caller) (any, error) { return c.ListIncidents(r.Context()) })
	a.handle(mux, "PUT /api/v1/incidents", at("approver", "incidents"), func(r *http.Request, who caller) (any, error) {
		in, err := read[core.Incident](r)
		if err != nil {
			return nil, err
		}
		return c.SaveIncident(r.Context(), who.actor(), in)
	})
	a.handle(mux, "POST /api/v1/incidents/{id}/risk", at("approver", "gdpr"), func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Risk   string `json:"risk"`
			Reason string `json:"reason"`
		}](r)
		if err != nil {
			return nil, err
		}
		return c.DecideRisk(r.Context(), who.actor(), id(r), in.Risk, in.Reason)
	})
	a.handle(mux, "POST /api/v1/incidents/{id}/{step}", at("approver", "incidents"), func(r *http.Request, who caller) (any, error) {
		in, err := read[noteInput](r)
		if err != nil {
			return nil, err
		}
		return c.MarkIncident(r.Context(), who.actor(), id(r), r.PathValue("step"), in.Note)
	})

	a.handle(mux, "GET /api/v1/flags", at("viewer", "flags"), func(r *http.Request, _ caller) (any, error) { return c.ListFlags(r.Context()) })
	a.handle(mux, "PUT /api/v1/flags", at("approver", "flags"), func(r *http.Request, who caller) (any, error) {
		in, err := read[core.Flag](r)
		if err != nil {
			return nil, err
		}
		return c.SaveFlag(r.Context(), who.actor(), in)
	})
	a.handle(mux, "DELETE /api/v1/flags/{id}", at("approver", "flags"), func(r *http.Request, who caller) (any, error) {
		return nil, c.RemoveFlag(r.Context(), who.actor(), id(r))
	})
	a.handle(mux, "POST /api/v1/flags/evaluate", access{role: "viewer", scope: "flags:read", module: "flags"}, func(r *http.Request, _ caller) (any, error) {
		in, err := read[struct {
			UserID     string            `json:"user_id"`
			Attributes map[string]string `json:"attributes"`
		}](r)
		if err != nil {
			return nil, err
		}
		flags, err := c.EvaluateFlags(r.Context(), in.UserID, in.Attributes)
		return map[string]any{"flags": flags}, err
	})
}

// lawRoutes serve the GDPR records and the SOC 2 controls.
func (a *api) lawRoutes(mux *http.ServeMux) {
	c := a.core
	at := func(role, module string) access { return access{role: role, module: module} }

	a.handle(mux, "POST /api/v1/requests/{id}/extend", at("approver", "gdpr"), func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Months int    `json:"months"`
			Reason string `json:"reason"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, c.Extend(r.Context(), who.actor(), r.PathValue("id"), in.Months, in.Reason)
	})
	a.handle(mux, "GET /api/v1/records", at("viewer", "gdpr"), func(r *http.Request, _ caller) (any, error) { return c.GetRecords(r.Context()) })
	a.handle(mux, "PUT /api/v1/records/controller", at("admin", "gdpr"), func(r *http.Request, who caller) (any, error) {
		in, err := read[core.Controller](r)
		if err != nil {
			return nil, err
		}
		return c.SetController(r.Context(), who.actor(), in)
	})
	a.download(mux, "GET /api/v1/records/export", at("viewer", "gdpr"), "vowtro-processing-records.csv", func(r *http.Request, w io.Writer) error {
		return c.ExportRecords(r.Context(), w)
	})

	a.handle(mux, "GET /api/v1/controls", at("viewer", "soc2"), func(r *http.Request, _ caller) (any, error) { return c.ListControls(r.Context()) })
	a.handle(mux, "PUT /api/v1/controls/scope", at("admin", "soc2"), func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Scope []string `json:"scope"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, c.SetControlScope(r.Context(), who.actor(), in.Scope)
	})
	a.handle(mux, "POST /api/v1/controls/check", at("approver", "soc2"), func(r *http.Request, who caller) (any, error) {
		return nil, c.CheckControls(r.Context(), who.actor())
	})
	a.handle(mux, "GET /api/v1/controls/{key}", at("viewer", "soc2"), func(r *http.Request, _ caller) (any, error) {
		return c.ControlHistory(r.Context(), r.PathValue("key"))
	})
	a.handle(mux, "POST /api/v1/controls/{key}/review", at("approver", "soc2"), func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			State string `json:"state"`
			Owner string `json:"owner"`
			Note  string `json:"note"`
			Link  string `json:"link"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, c.ReviewControl(r.Context(), who.actor(), r.PathValue("key"), core.Review{State: in.State, Owner: in.Owner, Note: in.Note, Link: in.Link})
	})
	a.download(mux, "GET /api/v1/controls/export", at("viewer", "soc2"), "vowtro-controls.csv", func(r *http.Request, w io.Writer) error {
		from, err := time.Parse(time.DateOnly, r.FormValue("from"))
		if err != nil {
			return &core.Error{Status: http.StatusBadRequest, Message: "from must be a date such as 2026-07-01"}
		}
		to, err := time.Parse(time.DateOnly, r.FormValue("to"))
		if err != nil {
			return &core.Error{Status: http.StatusBadRequest, Message: "to must be a date such as 2026-12-31"}
		}
		// The last day counts too.
		return c.ExportControls(r.Context(), w, from, to.AddDate(0, 0, 1))
	})
}

func (a *api) settingsRoutes(mux *http.ServeMux) {
	c := a.core
	admin := access{role: "admin"}
	id := func(r *http.Request) string { return r.PathValue("id") }

	a.handle(mux, "GET /api/v1/modules", admin, func(r *http.Request, _ caller) (any, error) { return c.ListModules(r.Context()) })
	a.handle(mux, "PUT /api/v1/modules/{key}", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Enabled bool `json:"enabled"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, c.SetModule(r.Context(), who.actor(), r.PathValue("key"), in.Enabled)
	})
	a.handle(mux, "PUT /api/v1/theme", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.Theme](r)
		if err != nil {
			return nil, err
		}
		return in, c.SetTheme(r.Context(), who.actor(), in)
	})

	a.handle(mux, "GET /api/v1/plan", admin, func(r *http.Request, _ caller) (any, error) { return c.GetPlan(r.Context()) })
	a.handle(mux, "PUT /api/v1/plan", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Licence string `json:"licence"`
		}](r)
		if err != nil {
			return nil, err
		}
		return c.SetLicence(r.Context(), who.actor(), in.Licence)
	})

	a.handle(mux, "GET /api/v1/users", admin, func(r *http.Request, _ caller) (any, error) { return c.ListUsers(r.Context()) })
	a.handle(mux, "POST /api/v1/users", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[core.NewUser](r)
		if err != nil {
			return nil, err
		}
		return c.AddUser(r.Context(), who.actor(), in)
	})
	a.handle(mux, "PUT /api/v1/users/{id}", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Role     string `json:"role"`
			Disabled bool   `json:"disabled"`
		}](r)
		if err != nil {
			return nil, err
		}
		return c.UpdateUser(r.Context(), who.actor(), id(r), in.Role, in.Disabled)
	})

	a.handle(mux, "DELETE /api/v1/users/{id}/two-step", admin, func(r *http.Request, who caller) (any, error) {
		return nil, c.ResetTwoStep(r.Context(), who.actor(), id(r))
	})

	a.handle(mux, "GET /api/v1/keys", admin, func(r *http.Request, _ caller) (any, error) {
		keys, err := c.ListKeys(r.Context())
		return map[string]any{"keys": keys, "scopes": core.Scopes}, err
	})
	a.handle(mux, "POST /api/v1/keys", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			Name   string   `json:"name"`
			Scopes []string `json:"scopes"`
		}](r)
		if err != nil {
			return nil, err
		}
		secret, key, err := c.AddKey(r.Context(), who.actor(), in.Name, in.Scopes)
		return map[string]any{"secret": secret, "key": key}, err
	})
	a.handle(mux, "DELETE /api/v1/keys/{id}", admin, func(r *http.Request, who caller) (any, error) {
		return nil, c.RevokeKey(r.Context(), who.actor(), id(r))
	})

	a.handle(mux, "GET /api/v1/endpoints", admin, func(r *http.Request, _ caller) (any, error) {
		endpoints, err := c.ListEndpoints(r.Context())
		if err != nil {
			return nil, err
		}
		plan, err := c.GetPlan(r.Context())
		return map[string]any{"endpoints": endpoints, "events": core.Events, "event_names": core.EventNames, "tools": core.TeamTools, "tools_in_plan": plan.Plan.Tools}, err
	})
	a.handle(mux, "POST /api/v1/endpoints", admin, func(r *http.Request, who caller) (any, error) {
		in, err := read[struct {
			URL    string   `json:"url"`
			Events []string `json:"events"`
			// Kind is one of the team tools. Without it, this is a webhook.
			Kind   string            `json:"kind"`
			Name   string            `json:"name"`
			Fields map[string]string `json:"fields"`
		}](r)
		if err != nil {
			return nil, err
		}
		if in.Kind != "" {
			endpoint, err := c.AddTeamTool(r.Context(), who.actor(), in.Kind, in.Name, in.Fields, in.Events)
			return map[string]any{"endpoint": endpoint}, err
		}
		secret, endpoint, err := c.AddEndpoint(r.Context(), who.actor(), in.URL, in.Events)
		return map[string]any{"secret": secret, "endpoint": endpoint}, err
	})
	a.handle(mux, "POST /api/v1/endpoints/{id}/test", admin, func(r *http.Request, _ caller) (any, error) {
		return nil, c.TestEndpoint(r.Context(), id(r))
	})
	a.handle(mux, "GET /api/v1/email", admin, func(r *http.Request, _ caller) (any, error) { return c.GetEmail(r.Context()) })
	a.handle(mux, "POST /api/v1/email/test", admin, func(r *http.Request, who caller) (any, error) {
		return nil, c.SendTestEmail(r.Context(), who.user.Email)
	})
	a.handle(mux, "DELETE /api/v1/endpoints/{id}", admin, func(r *http.Request, who caller) (any, error) {
		return nil, c.RemoveEndpoint(r.Context(), who.actor(), id(r))
	})
}
