package demo

import (
	"cmp"
	"context"
	_ "embed" // for assistant.html
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The page an assistant's user would have. No AI model runs here: each question asks Vowtro what an assistant
// would ask, over the same endpoint, and the reply is put into a sentence by the code below.

//go:embed assistant.html
var assistantHTML string

var assistantPage = template.Must(template.New("").Parse(assistantHTML))

type question struct {
	Text   string
	answer func(context.Context, *talk) (reply, error)
}

type reply struct {
	Text   string   `json:"text"`
	Points []string `json:"points"`
}

var questions = []question{
	{"What needs our attention today?", attention},
	{"Where do we keep email addresses?", emailAddresses},
	{"Which tools does our shop send data to?", shopSendsTo},
	{"Which requests are still open?", openRequests},
	{"How far is the newest request?", newestRequest},
	{"Who sent that request?", whoSent},
	{"Approve the deletion.", approve},
}

func (t *Tools) assistantRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /assistant", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		assistantPage.Execute(w, map[string]any{"Vowtro": t.VowtroURL, "Key": t.AssistantKey, "Questions": questions})
	})
	mux.HandleFunc("POST /assistant/{question}", func(w http.ResponseWriter, r *http.Request) {
		i, err := strconv.Atoi(r.PathValue("question"))
		if err != nil || i < 0 || i >= len(questions) {
			http.NotFound(w, r)
			return
		}
		session, err := mcp.NewClient(&mcp.Implementation{Name: "pretend-assistant", Version: "1"}, nil).Connect(r.Context(),
			&mcp.StreamableClientTransport{Endpoint: t.VowtroAPI + "/mcp", DisableStandaloneSSE: true,
				HTTPClient: &http.Client{Transport: withKey(t.AssistantKey), Timeout: 10 * time.Second}}, nil)
		if err != nil {
			http.Error(w, "Vowtro did not let the assistant in: "+err.Error(), http.StatusBadGateway)
			return
		}
		defer session.Close()
		to := &talk{session: session}
		said, err := questions[i].answer(r.Context(), to)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		answer(w, map[string]any{"answer": said, "calls": to.calls})
	})
}

type withKey string

func (k withKey) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(k))
	return http.DefaultTransport.RoundTrip(r)
}

// talk keeps what was asked and answered, so the page can show it.
type talk struct {
	session *mcp.ClientSession
	calls   []toolCall
}

type toolCall struct {
	Tool   string         `json:"tool"`
	Input  map[string]any `json:"input"`
	Output any            `json:"output"`
	Took   int64          `json:"took_ms"`
}

func (t *talk) use(ctx context.Context, tool string, input map[string]any, into any) error {
	began := time.Now()
	res, err := t.session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: input})
	if err != nil {
		return err
	}
	b, err := json.Marshal(res.StructuredContent)
	if err != nil {
		return err
	}
	if res.IsError {
		return fmt.Errorf("%s: %s", tool, b)
	}
	t.calls = append(t.calls, toolCall{tool, input, res.StructuredContent, time.Since(began).Milliseconds()})
	return json.Unmarshal(b, into)
}

type mapped struct {
	Systems []struct {
		Name        string   `json:"name"`
		DataFields  []string `json:"data_fields"`
		SendsDataTo []string `json:"sends_data_to"`
	} `json:"systems"`
}

type openRequest struct {
	Ref    string    `json:"ref"`
	Kind   string    `json:"kind"`
	Status string    `json:"status"`
	DueAt  time.Time `json:"due_at"`
}

func plain(s string) string { return strings.ReplaceAll(s, "_", " ") }

func many(n int, one, more string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, more)
}

func attention(ctx context.Context, t *talk) (reply, error) {
	var o struct {
		Waiting      int `json:"requests_waiting"`
		Overdue      int `json:"overdue"`
		Watching     int `json:"watching"`
		Failing      int `json:"systems_failing"`
		NewDatabases int `json:"databases_not_on_map"`
		NoContract   int `json:"vendors_without_contract"`
		ControlsOpen int `json:"controls_open"`
	}
	if err := t.use(ctx, "overview", map[string]any{}, &o); err != nil {
		return reply{}, err
	}
	late := "Nothing is late."
	if o.Overdue > 0 {
		late = many(o.Overdue, "request is late.", "requests are late.")
	}
	out := reply{Text: many(o.Waiting, "request waits", "requests wait") + " for a person. " + late}
	for _, p := range []struct {
		n         int
		one, more string
	}{
		{o.Failing, "system does not answer", "systems do not answer"},
		{o.NewDatabases, "database is not on the data map yet", "databases are not on the data map yet"},
		{o.NoContract, "vendor has no signed contract", "vendors have no signed contract"},
		{o.ControlsOpen, "SOC 2 control still needs someone", "SOC 2 controls still need someone"},
		{o.Watching, "finished deletion is being checked again", "finished deletions are being checked again"},
	} {
		if p.n > 0 {
			out.Points = append(out.Points, many(p.n, p.one, p.more))
		}
	}
	return out, nil
}

func emailAddresses(ctx context.Context, t *talk) (reply, error) {
	var m mapped
	if err := t.use(ctx, "data_map", map[string]any{}, &m); err != nil {
		return reply{}, err
	}
	out := reply{}
	for _, s := range m.Systems {
		if slices.ContainsFunc(s.DataFields, func(f string) bool { return strings.Contains(strings.ToLower(f), "email") }) {
			out.Points = append(out.Points, s.Name)
		}
	}
	out.Text = fmt.Sprintf("In %d of the %d systems on your data map. I can see which systems hold them, not the addresses.", len(out.Points), len(m.Systems))
	return out, nil
}

func shopSendsTo(ctx context.Context, t *talk) (reply, error) {
	var m mapped
	if err := t.use(ctx, "data_map", map[string]any{}, &m); err != nil {
		return reply{}, err
	}
	for _, s := range m.Systems {
		if s.Name == "Shop database" {
			return reply{"The shop database sends data to " + many(len(s.SendsDataTo), "other system.", "other systems."), s.SendsDataTo}, nil
		}
	}
	return reply{Text: "The shop database is not on your data map."}, nil
}

func latest(ctx context.Context, t *talk, openOnly bool) ([]openRequest, error) {
	var list struct{ Requests []openRequest }
	err := t.use(ctx, "list_requests", map[string]any{"open_only": openOnly}, &list)
	return list.Requests, err
}

func openRequests(ctx context.Context, t *talk) (reply, error) {
	list, err := latest(ctx, t, true)
	if err != nil || len(list) == 0 {
		return reply{Text: "None. Every request is finished."}, err
	}
	slices.SortStableFunc(list, func(a, b openRequest) int { return a.DueAt.Compare(b.DueAt) })
	out := reply{Text: many(len(list), "request is open.", "requests are open. The one due first is on top.")}
	for _, r := range list[:min(5, len(list))] {
		out.Points = append(out.Points, fmt.Sprintf("%s: %s, %s, due on %s", r.Ref, plain(r.Kind), plain(r.Status), r.DueAt.Format("2 January")))
	}
	if more := len(list) - 5; more > 0 {
		out.Points = append(out.Points, fmt.Sprintf("and %d more", more))
	}
	return out, nil
}

type progress struct {
	openRequest
	Steps []struct {
		System  string `json:"system"`
		Action  string `json:"action"`
		When    string `json:"when"`
		Status  string `json:"status"`
		Records *int   `json:"records"`
	} `json:"steps"`
}

func newest(ctx context.Context, t *talk) (progress, error) {
	var p progress
	list, err := latest(ctx, t, false)
	if err != nil || len(list) == 0 {
		return p, err
	}
	return p, t.use(ctx, "request_steps", map[string]any{"ref": list[0].Ref}, &p)
}

const noRequests = "There are no requests yet."

func newestRequest(ctx context.Context, t *talk) (reply, error) {
	p, err := newest(ctx, t)
	if err != nil || p.Ref == "" {
		return reply{Text: noRequests}, err
	}
	out := reply{Text: fmt.Sprintf("%s (%s) is %s, and due on %s.", p.Ref, plain(p.Kind), plain(p.Status), p.DueAt.Format("2 January"))}
	for _, s := range p.Steps {
		line := s.System + ": " + cmp.Or(actions[s.Action], plain(s.Action)) + ", " + cmp.Or(states[s.Status], plain(s.Status))
		if s.Records != nil {
			line += ", " + many(*s.Records, "record", "records")
		}
		// A check that is planned more than once is one line.
		if !slices.Contains(out.Points, line) {
			out.Points = append(out.Points, line)
		}
	}
	return out, nil
}

var actions = map[string]string{"stop": "stop using the data", "preview": "find the data", "delete": "delete it", "recheck": "check that it is gone",
	"recheck_use": "check that the use stays stopped"}

var states = map[string]string{"pending": "planned"}

func whoSent(ctx context.Context, t *talk) (reply, error) {
	p, err := newest(ctx, t)
	if err != nil || p.Ref == "" {
		return reply{Text: noRequests}, err
	}
	return reply{Text: "I cannot tell you. This is all Vowtro says about " + p.Ref + ", and there is no name, address or message in it. Someone on your team can look it up in Vowtro."}, nil
}

func approve(ctx context.Context, t *talk) (reply, error) {
	began := time.Now()
	list, err := t.session.ListTools(ctx, nil)
	if err != nil {
		return reply{}, err
	}
	type tool struct {
		Name     string `json:"name"`
		ReadOnly bool   `json:"read_only"`
	}
	tools := []tool{}
	out := reply{Text: "I cannot do that. These are all the tools Vowtro gives me, and none of them changes anything. A person approves it in Vowtro."}
	for _, f := range list.Tools {
		tools = append(tools, tool{f.Name, f.Annotations.ReadOnlyHint})
		out.Points = append(out.Points, f.Name+": "+strings.ToLower(f.Description[:1])+f.Description[1:])
	}
	t.calls = append(t.calls, toolCall{"tools/list", map[string]any{}, tools, time.Since(began).Milliseconds()})
	return out, nil
}
