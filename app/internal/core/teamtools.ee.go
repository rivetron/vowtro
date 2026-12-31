// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package core

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/rivetron/vowtro/internal/connector"
)

// TeamTool is a tool the team already works in, where Vowtro can post what happens. The bodies follow each
// vendor's documentation as read on 2026-12-28.
type TeamTool struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	// Does says what one event turns into over there.
	Does string `json:"does"`
	// Setup says where to find what the fields ask for.
	Setup  string      `json:"setup"`
	Fields []ToolField `json:"fields"`
	// Suggested are the events that suit this tool.
	Suggested []string `json:"suggested"`

	call func(f map[string]string, m toolMessage) toolCall
}

type ToolField struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Hint    string   `json:"hint"`
	Secret  bool     `json:"secret"`
	Options []string `json:"options"`

	shape *regexp.Regexp
	wrong string
}

// toolMessage never carries personal data, because these tools are outside Vowtro's control.
type toolMessage struct {
	Title, Detail, Link string
	// About is the same for every event about one thing, so that an alert can be closed again. Over says it is.
	About string
	Over  bool
}

type toolCall struct {
	URL    string
	Header map[string]string
	Body   any
	// Check looks for a refusal inside a good answer.
	Check func([]byte) error
}

var (
	forChats  = []string{"request.needs_review", "request.needs_approval", "request.due_soon", "task.failed", "task.needs_person", "data.returned", "use.resumed", "incident.opened", "incident.due_soon", "control.failed", "system.failing", "system.working", "backup.failed"}
	forAlerts = []string{"request.due_soon", "request.completed", "request.closed", "incident.opened", "incident.due_soon", "system.failing", "system.working"}
	forTasks  = []string{"request.needs_review", "request.needs_approval", "task.failed", "task.needs_person", "data.returned", "incident.opened", "control.failed", "system.failing"}
)

type js = map[string]any

const secretHint = "Whoever has it can post there, so it is stored encrypted and never shown again."

// chat is a tool that gives out an address to post to. The address is the key.
func chat(key, name, setup, shape, wrong string, body func(toolMessage) any) TeamTool {
	return TeamTool{Key: key, Name: name, Does: "Posts a message with a link to Vowtro.", Setup: setup, Suggested: forChats,
		Fields: []ToolField{{Key: "url", Label: "Webhook address", Hint: secretHint, Secret: true, shape: regexp.MustCompile(shape), wrong: wrong}},
		call:   func(f map[string]string, m toolMessage) toolCall { return toolCall{URL: f["url"], Body: body(m)} }}
}

// lines puts a message in the simple marks that most chat tools read.
func lines(mark string, m toolMessage, link string) string {
	return mark + m.Title + mark + "\n" + m.Detail + "\n" + link
}

const (
	openIn = "Open in Vowtro"
	// tokenShape leaves no room for a line break, which could add a header.
	tokenShape = `^[!-~]{8,1000}$`
)

var TeamTools = []TeamTool{
	chat("slack", "Slack",
		"In Slack, create an app for your workspace, switch on Incoming Webhooks, add one for the channel and copy its address.",
		`^https://hooks\.slack\.com/services/[A-Za-z0-9/]+$`, "a Slack address starts with https://hooks.slack.com/services/",
		func(m toolMessage) any {
			// Slack asks for these three to be escaped, and for nothing else.
			esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
			return js{"text": esc(m.Title), "blocks": []js{
				{"type": "section", "text": js{"type": "mrkdwn", "text": "*" + esc(m.Title) + "*\n" + esc(m.Detail)}},
				{"type": "actions", "elements": []js{{"type": "button", "text": js{"type": "plain_text", "text": openIn}, "url": m.Link}}},
			}}
		}),
	chat("teams", "Microsoft Teams",
		"In Teams, open the channel's Workflows, pick the template that posts to a channel when a webhook request is received, and copy the address it gives you. The older Incoming Webhook connector was switched off by Microsoft in May 2026.",
		`^https://\S+$`, "a Teams address starts with https://",
		func(m toolMessage) any {
			return js{"type": "message", "attachments": []js{{"contentType": "application/vnd.microsoft.card.adaptive", "contentUrl": nil, "content": js{
				"$schema": "http://adaptivecards.io/schemas/adaptive-card.json", "type": "AdaptiveCard", "version": "1.2",
				"body": []js{
					{"type": "TextBlock", "text": m.Title, "weight": "Bolder", "size": "Medium", "wrap": true},
					{"type": "TextBlock", "text": m.Detail, "isSubtle": true, "wrap": true},
				},
				"actions": []js{{"type": "Action.OpenUrl", "title": openIn, "url": m.Link}},
			}}}}
		}),
	chat("google_chat", "Google Chat",
		"In Google Chat, open the space's Apps and integrations, add a webhook and copy its address.",
		`^https://chat\.googleapis\.com/v1/spaces/\S+$`, "a Google Chat address starts with https://chat.googleapis.com/v1/spaces/",
		func(m toolMessage) any { return js{"text": lines("*", m, "<"+m.Link+"|"+openIn+">")} }),
	chat("mattermost", "Mattermost",
		"In Mattermost, open Integrations, Incoming Webhooks, add one for the channel and copy its address.",
		`^https?://\S+/hooks/\S+$`, "a Mattermost address looks like https://chat.example.com/hooks/…",
		func(m toolMessage) any { return js{"text": lines("**", m, "["+openIn+"]("+m.Link+")")} }),
	chat("discord", "Discord",
		"In Discord, open the channel's settings, Integrations, Webhooks, add one and copy its address.",
		`^https://(discord|discordapp)\.com/api/webhooks/\S+$`, "a Discord address starts with https://discord.com/api/webhooks/",
		func(m toolMessage) any {
			return js{"embeds": []js{{"title": m.Title, "description": m.Detail, "url": m.Link}}, "allowed_mentions": js{"parse": []string{}}}
		}),
	chat("zoho_cliq", "Zoho Cliq",
		"In Zoho Cliq, create a webhook token, then write the channel's message address with the token at the end: https://cliq.zoho.com/api/v2/channelsbyname/privacy/message?zapikey=…",
		`^https://cliq\.(zoho\.[a-z]{2,3}(\.[a-z]{2})?|zohocloud\.ca)/api/v[0-9]/\S+[?&]zapikey=\S+$`, "a Zoho Cliq address starts with https://cliq.zoho. and ends with zapikey= and your token",
		func(m toolMessage) any { return js{"text": lines("*", m, m.Link)} }),
	{
		Key: "pagerduty", Name: "PagerDuty", Suggested: forAlerts,
		Does:  "Opens an alert, and closes it when the system works again or the request ends.",
		Setup: "In PagerDuty, open the service, Integrations, add Events API v2 and copy its integration key. A test opens an alert that you close there yourself.",
		Fields: []ToolField{
			{Key: "key", Label: "Integration key", Hint: secretHint, Secret: true, shape: regexp.MustCompile(`^[A-Za-z0-9]{32}$`), wrong: "an integration key has 32 letters and numbers"},
			{Key: "region", Label: "Service region", Options: []string{"US", "EU"}},
		},
		call: func(f map[string]string, m toolMessage) toolCall {
			action, host := "trigger", "https://events.pagerduty.com"
			if m.Over {
				action = "resolve"
			}
			if f["region"] == "EU" {
				host = "https://events.eu.pagerduty.com"
			}
			return toolCall{URL: host + "/v2/enqueue", Body: js{"routing_key": f["key"], "event_action": action, "dedup_key": m.About,
				"payload": js{"summary": m.Title, "source": "Vowtro", "severity": "warning"},
				"links":   []js{{"href": m.Link, "text": openIn}}}}
		},
	},
	{
		Key: "jira", Name: "Jira", Suggested: forTasks,
		Does:  "Creates an issue. Closing it there changes nothing in Vowtro.",
		Setup: "In your Atlassian account, open Security and create an API token. Use an account that may create issues in one project only.",
		Fields: []ToolField{
			{Key: "site", Label: "Jira address", Hint: "Such as https://yourcompany.atlassian.net", shape: regexp.MustCompile(`^https://[a-z0-9-]+\.atlassian\.net$`), wrong: "a Jira address looks like https://yourcompany.atlassian.net"},
			{Key: "email", Label: "Account email", shape: regexp.MustCompile(`^[^\s:@]+@[^\s:@]+$`), wrong: "write the email address of the account"},
			{Key: "token", Label: "API token", Hint: secretHint, Secret: true, shape: regexp.MustCompile(tokenShape), wrong: "that is not an API token"},
			{Key: "project", Label: "Project key", Hint: "The letters before the number of an issue, such as PRIV.", shape: regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,49}$`), wrong: "a project key is in capital letters, such as PRIV"},
			{Key: "type", Label: "Issue type", Hint: "Such as Task.", shape: regexp.MustCompile(`^\S.{0,59}$`), wrong: "write the name of an issue type, such as Task"},
		},
		call: func(f map[string]string, m toolMessage) toolCall {
			text := func(s string, marks ...js) js {
				t := js{"type": "text", "text": s}
				if len(marks) > 0 {
					t["marks"] = marks
				}
				return js{"type": "paragraph", "content": []js{t}}
			}
			return toolCall{URL: f["site"] + "/rest/api/3/issue",
				Header: map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(f["email"]+":"+f["token"]))},
				Body: js{"fields": js{"project": js{"key": f["project"]}, "issuetype": js{"name": f["type"]}, "summary": m.Title,
					"description": js{"type": "doc", "version": 1, "content": []js{text(m.Detail), text(openIn, js{"type": "link", "attrs": js{"href": m.Link}})}}}}}
		},
	},
	{
		Key: "linear", Name: "Linear", Suggested: forTasks,
		Does:  "Creates an issue. Closing it there changes nothing in Vowtro.",
		Setup: "In Linear, open Settings, Security & access and create a personal API key that may create issues.",
		Fields: []ToolField{
			{Key: "key", Label: "API key", Hint: secretHint, Secret: true, shape: regexp.MustCompile(tokenShape), wrong: "that is not an API key"},
			{Key: "team", Label: "Team ID", Hint: "In Linear, open the team and choose Copy model UUID from the command menu.", shape: regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`), wrong: "a team ID looks like 9cfb482a-81e3-4154-b5b9-2c805e70a02d"},
		},
		call: func(f map[string]string, m toolMessage) toolCall {
			return toolCall{URL: "https://api.linear.app/graphql", Header: map[string]string{"Authorization": f["key"]},
				Body: js{"query": "mutation($input: IssueCreateInput!) { issueCreate(input: $input) { success } }",
					"variables": js{"input": js{"teamId": f["team"], "title": m.Title, "description": m.Detail + "\n\n[" + openIn + "](" + m.Link + ")"}}},
				// GraphQL answers 200 to a call it refused.
				Check: func(b []byte) error {
					var out struct {
						Data struct {
							IssueCreate struct{ Success bool }
						}
					}
					if json.Unmarshal(b, &out) != nil || !out.Data.IssueCreate.Success {
						return errors.New("it did not create the issue; check the key and the team ID")
					}
					return nil
				}}
		},
	},
	{
		Key: "asana", Name: "Asana", Suggested: forTasks,
		Does:  "Creates a task. Finishing it there changes nothing in Vowtro.",
		Setup: "In Asana's developer console, create a personal access token.",
		Fields: []ToolField{
			{Key: "token", Label: "Access token", Hint: secretHint, Secret: true, shape: regexp.MustCompile(tokenShape), wrong: "that is not an access token"},
			{Key: "project", Label: "Project ID", Hint: "The long number in the project's address.", shape: regexp.MustCompile(`^[0-9]{6,30}$`), wrong: "a project ID is a long number"},
		},
		call: func(f map[string]string, m toolMessage) toolCall {
			return toolCall{URL: "https://app.asana.com/api/1.0/tasks", Header: map[string]string{"Authorization": "Bearer " + f["token"]},
				Body: js{"data": js{"name": m.Title, "notes": m.Detail + "\n" + m.Link, "projects": []string{f["project"]}}}}
		},
	},
}

// toolName is empty for anything that is not a team tool.
func toolName(kind string) string {
	tool, _ := teamTool(kind)
	return tool.Name
}

func teamTool(key string) (TeamTool, bool) {
	i := slices.IndexFunc(TeamTools, func(t TeamTool) bool { return t.Key == key })
	if i < 0 {
		return TeamTool{}, false
	}
	return TeamTools[i], true
}

// titles say an event in a message. A name in curly brackets is replaced by that part of the event.
var titles = map[string]string{
	"request.received":       "New request {ref}",
	"request.needs_review":   "Request {ref} needs an answer",
	"request.needs_approval": "Request {ref} is ready for your approval",
	"request.due_soon":       "Request {ref} is due soon",
	"request.completed":      "Request {ref} is completed",
	"request.closed":         "Request {ref} is closed",
	"task.failed":            "A step failed in request {ref}",
	"task.needs_person":      "Request {ref} has a step to do by hand",
	"data.returned":          "Deleted data came back in request {ref}",
	"use.resumed":            "Stopped use started again in request {ref}",
	"consent.granted":        "Someone gave consent for {purpose}",
	"consent.withdrawn":      "Someone withdrew consent, request {ref}",
	"incident.opened":        "A data incident was reported",
	"incident.due_soon":      "A data incident has a report due within a day",
	"control.failed":         "Control {control} stopped working",
	"system.failing":         "{system} cannot be reached, so requests about it will fail",
	"system.working":         "{system} works again",
	"backup.failed":          "The backup of Vowtro failed",
	"evidence.stamped":       "The evidence has a new timestamp",
	evidenceEvent:            "The evidence has a new entry",
	"test":                   "This is a test from Vowtro",
}

// harmless takes the meaning out of characters that would make a link, a tag or a mention for a whole channel.
var harmless = strings.NewReplacer("<", "‹", ">", "›", "[", "(", "]", ")", "@", "@\u200b")

// messageOf turns an event into words. body is what eventBody made, after a trip through the job queue.
func (c *Core) messageOf(body map[string]any) toolMessage {
	event, _ := body["event"].(string)
	data, _ := body["data"].(map[string]any)
	part := func(key string) string {
		s, _ := data[key].(string)
		return harmless.Replace(strings.Join(strings.Fields(s), " "))
	}
	m := toolMessage{Title: titles[event], Detail: "Open Vowtro for the details", Link: c.cfg.BaseURL + "/"}
	for _, key := range []string{"ref", "purpose", "control", "system"} {
		m.Title = strings.ReplaceAll(m.Title, "{"+key+"}", part(key))
	}
	id := func(kind, key, page string) {
		if v := part(key); v != "" {
			m.About, m.Link = "vowtro-"+c.keys.Install()+"-"+kind+"-"+v, c.cfg.BaseURL+page
		}
	}
	id("system", "system_id", "/map?system="+url.QueryEscape(part("system_id")))
	id("control", "control", "/controls")
	id("incident", "incident_id", "/incidents")
	id("request", "request_id", "/requests/"+url.PathEscape(part("request_id")))
	if kind := kindNames[part("kind")]; kind != "" {
		m.Detail = kind + " request"
		// Several steps of one request would look the same without this.
		if system := part("system"); system != "" {
			m.Title += ": " + system
		}
	}
	if r := []rune(m.Title); len(r) > 200 {
		m.Title = string(r[:199]) + "…"
	}
	m.Over = event == "system.working" || event == "request.completed" || event == "request.closed"
	return m
}

// AddTeamTool keeps everything that opens the tool encrypted. Only the host is stored in the clear.
func (c *Core) AddTeamTool(ctx context.Context, actor Actor, kind, name string, fields map[string]string, events []string) (Endpoint, error) {
	var out Endpoint
	tool, ok := teamTool(kind)
	if !ok {
		return out, invalid("unknown tool %q", kind)
	}
	if err := c.checkTools(ctx); err != nil {
		return out, err
	}
	if err := required("the name", name, 80); err != nil {
		return out, err
	}
	if slices.Contains(events, evidenceEvent) {
		return out, invalid("every entry of the evidence is too much for a chat; send it to a webhook")
	}
	clean := map[string]string{}
	for _, f := range tool.Fields {
		v := strings.TrimSpace(fields[f.Key])
		if err := required("the "+strings.ToLower(f.Label), v, 2000); err != nil {
			return out, err
		}
		if f.shape != nil && !f.shape.MatchString(v) {
			return out, invalid("%s", f.wrong)
		}
		if f.Options != nil && !slices.Contains(f.Options, v) {
			return out, invalid("choose the %s", strings.ToLower(f.Label))
		}
		clean[f.Key] = v
	}
	if address := cmp.Or(clean["url"], clean["site"]); address != "" {
		if err := connector.CheckTarget(address, c.cfg.AllowPrivateNetworks); err != nil {
			return out, invalid("the address %s", err)
		}
	}
	target, err := url.Parse(tool.call(clean, toolMessage{}).URL)
	if err != nil {
		return out, invalid("the address is not valid")
	}
	if h := strings.ToLower(target.Hostname()); kind == "teams" && (h == "outlook.office.com" || strings.HasSuffix(h, ".webhook.office.com")) {
		return out, invalid("Microsoft switched off this kind of address in May 2026; make a new one with Workflows in the channel")
	}
	secret, err := json.Marshal(clean)
	if err != nil {
		return out, err
	}
	return c.addEndpoint(ctx, actor, Endpoint{Kind: kind, Name: strings.TrimSpace(name), URL: target.Host, Events: events}, secret, tool.Name+" connected")
}

func (c *Core) checkTools(ctx context.Context) error {
	plan, err := c.GetPlan(ctx)
	if err == nil && !plan.Plan.Tools {
		err = errToolsNotInPlan
	}
	return err
}

// callTeamTool posts one event the way the tool wants it.
func (c *Core) callTeamTool(ctx context.Context, kind string, secret []byte, body map[string]any) error {
	tool, ok := teamTool(kind)
	if !ok {
		return fmt.Errorf("unknown tool %q", kind)
	}
	if err := c.checkTools(ctx); err != nil {
		return err
	}
	var fields map[string]string
	if err := json.Unmarshal(secret, &fields); err != nil {
		return err
	}
	call := tool.call(fields, c.messageOf(body))
	b, err := json.Marshal(call.Body)
	if err != nil {
		return err
	}
	target := call.URL
	if c.cfg.TeamToolsURL != "" {
		target = c.cfg.TeamToolsURL + "/" + strings.TrimPrefix(strings.TrimPrefix(target, "https://"), "http://")
	}
	header := http.Header{}
	for k, v := range call.Header {
		header.Set(k, v)
	}
	status, answer, err := connector.PostJSON(ctx, c.http, target, header, b)
	if err != nil {
		return errors.New(tool.Name + " cannot be reached from this server")
	}
	// What it answered stays out of the message: some of these addresses are typed in, and could be anything.
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Errorf("%s refused the key; it may be wrong or withdrawn (status %d)", tool.Name, status)
	case status == http.StatusNotFound || status == http.StatusGone:
		return fmt.Errorf("%s does not know this address any more (status %d)", tool.Name, status)
	case status == http.StatusTooManyRequests:
		return fmt.Errorf("%s asked for a pause (status %d)", tool.Name, status)
	case status < 200 || status > 299:
		return fmt.Errorf("%s did not take the message (status %d)", tool.Name, status)
	case call.Check != nil:
		if err := call.Check(answer); err != nil {
			return fmt.Errorf("%s: %w", tool.Name, err)
		}
	}
	return nil
}
