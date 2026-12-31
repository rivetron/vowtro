// Package mcpserver lets an AI assistant read the data map and request progress. It has no tool that
// changes anything, and it leaves out people's details, masked labels and notes typed by staff.
package mcpserver

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rivetron/vowtro/internal/core"
)

type none struct{}

type system struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	DataFields  []string `json:"data_fields"`
	Purposes    []string `json:"purposes"`
	SendsDataTo []string `json:"sends_data_to"`
	Retention   string   `json:"retention"`
	OnHold      bool     `json:"on_hold"`
	CanDelete   bool     `json:"deletion_switched_on"`
	Health      string   `json:"health"`
}

type systems struct {
	Systems []system `json:"systems"`
}

type request struct {
	Ref       string    `json:"ref"`
	Kind      string    `json:"kind"`
	Status    string    `json:"status"`
	Attention bool      `json:"needs_help"`
	CreatedAt time.Time `json:"created_at"`
	DueAt     time.Time `json:"due_at"`
}

type listInput struct {
	OpenOnly bool `json:"open_only,omitempty" jsonschema:"leave out finished requests"`
}

type requests struct {
	Requests []request `json:"requests"`
}

type refInput struct {
	Ref string `json:"ref" jsonschema:"the request reference, such as VTO-00012"`
}

type step struct {
	System   string     `json:"system"`
	Round    int        `json:"round"`
	Action   string     `json:"action"`
	When     string     `json:"when,omitempty"`
	Status   string     `json:"status"`
	Records  *int       `json:"records,omitempty"`
	RunAt    time.Time  `json:"run_at"`
	Finished *time.Time `json:"finished_at,omitempty"`
}

type requestSteps struct {
	request
	Steps      []step   `json:"steps"`
	NotCovered []string `json:"systems_not_included"`
}

func Handler(c *core.Core, version string) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "vowtro", Title: "Vowtro", Version: version}, &mcp.ServerOptions{
		Instructions: "Read-only view of this company's personal data map and privacy requests. " +
			"It never includes the people concerned. Approving a deletion can only be done by a person in Vowtro.",
	})
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)}

	mcp.AddTool(s, &mcp.Tool{Name: "overview", Description: "Count what needs attention now", Annotations: readOnly},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ none) (*mcp.CallToolResult, core.Overview, error) {
			o, err := c.GetOverview(ctx)
			return nil, o, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "data_map", Description: "List each system that holds personal data, why, and where it sends data", Annotations: readOnly},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ none) (*mcp.CallToolResult, systems, error) {
			rows, err := c.ListSystems(ctx)
			names := map[string]string{}
			for _, r := range rows {
				names[r.ID] = r.Name
			}
			out := systems{Systems: []system{}}
			for _, r := range rows {
				to := []string{}
				for _, id := range r.LinksTo {
					to = append(to, names[id])
				}
				out.Systems = append(out.Systems, system{ID: r.ID, Name: r.Name, Kind: r.Kind, DataFields: r.DataFields, Purposes: r.Purposes,
					SendsDataTo: to, Retention: r.Retention, OnHold: r.HoldReason != "", CanDelete: r.AllowDelete, Health: r.Health})
			}
			return nil, out, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "list_requests", Description: "List the latest 100 privacy requests with their status and due date", Annotations: readOnly},
		func(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, requests, error) {
			rows, err := c.ListRequests(ctx, in.OpenOnly, 100)
			out := requests{Requests: []request{}}
			for _, r := range rows {
				out.Requests = append(out.Requests, summary(r))
			}
			return nil, out, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "request_steps", Description: "Show each step of one privacy request, system by system", Annotations: readOnly},
		func(ctx context.Context, _ *mcp.CallToolRequest, in refInput) (*mcp.CallToolResult, requestSteps, error) {
			var out requestSteps
			id, err := c.RequestID(ctx, in.Ref)
			if err != nil {
				return nil, out, err
			}
			d, err := c.GetRequest(ctx, id, false)
			if err != nil {
				return nil, out, err
			}
			out = requestSteps{request: summary(d.Request), Steps: []step{}, NotCovered: slices.Concat([]string{}, d.Missing)}
			for _, t := range d.Tasks {
				out.Steps = append(out.Steps, step{System: t.System, Round: t.Round, Action: t.Action, When: t.Label, Status: t.Status,
					Records: t.Found, RunAt: t.RunAt, Finished: t.FinishedAt})
			}
			return nil, out, nil
		})

	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

func summary(r core.Request) request {
	return request{Ref: r.Ref, Kind: r.Kind, Status: r.Status, Attention: r.Attention, CreatedAt: r.CreatedAt, DueAt: r.DueAt}
}
