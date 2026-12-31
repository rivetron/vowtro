package demo

import (
	_ "embed"
	"encoding/json"
	"html/template"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Post is one thing Vowtro put in a tool of the pretend company's team.
type Post struct {
	Tool, Host, Path, Key string
	Title, Detail, Link   string
	At                    time.Time
	Raw                   string
}

// The keys that open the pretend tools. Anyone who has the demo has them.
const (
	SlackAddress = "https://hooks.slack.com/services/T0PRETEND/B0PRIVACY/demoonly"
	JiraSite     = "https://pretend.atlassian.net"
	JiraEmail    = "vowtro@demo.example"
	JiraToken    = "demo-jira-token"
)

//go:embed team.html
var teamHTML string
var teamPage = template.Must(template.New("").Parse(teamHTML))

// teamRoutes play Slack, Jira and the others, each reading the message where the real one looks for it.
func (t *Tools) teamRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/{host}/{path...}", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<16))
		var body any
		if err != nil || json.Unmarshal(b, &body) != nil {
			http.Error(w, "invalid_payload", http.StatusBadRequest)
			return
		}
		p := Post{Host: r.PathValue("host"), Path: r.PathValue("path"), Key: r.Header.Get("Authorization"), At: time.Now(), Raw: string(b)}
		status := http.StatusOK
		var reply any = "ok"
		at := func(path ...any) string { return dig(body, path...) }
		switch host := p.Host; {
		case host == "hooks.slack.com":
			p.Tool = "Slack"
			plain := strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace
			p.Title, p.Link = plain(at("text")), at("blocks", 1, "elements", 0, "url")
			_, p.Detail, _ = strings.Cut(plain(at("blocks", 0, "text", "text")), "\n")
		case host == "discord.com":
			p.Tool, status = "Discord", http.StatusNoContent
			p.Title, p.Detail, p.Link = at("embeds", 0, "title"), at("embeds", 0, "description"), at("embeds", 0, "url")
		case strings.HasPrefix(host, "events.") && strings.HasSuffix(host, "pagerduty.com"):
			p.Tool, status = "PagerDuty", http.StatusAccepted
			p.Title, p.Detail, p.Link = at("payload", "summary"), at("event_action"), at("links", 0, "href")
		case strings.HasSuffix(host, ".atlassian.net"):
			p.Tool, status = "Jira", http.StatusCreated
			p.Title, p.Detail = at("fields", "summary"), at("fields", "description", "content", 0, "content", 0, "text")
			p.Link = at("fields", "description", "content", 1, "content", 0, "marks", 0, "attrs", "href")
		case host == "api.linear.app":
			p.Tool, reply = "Linear", map[string]any{"data": map[string]any{"issueCreate": map[string]bool{"success": p.Key != "refused-key"}}}
			p.Title = at("variables", "input", "title")
			p.Detail, p.Link = split(at("variables", "input", "description"))
		case host == "app.asana.com":
			p.Tool, status = "Asana", http.StatusCreated
			p.Title = at("data", "name")
			p.Detail, p.Link = split(at("data", "notes"))
		case at("attachments", 0, "contentType") != "":
			p.Tool, status = "Microsoft Teams", http.StatusAccepted
			p.Title, p.Detail = at("attachments", 0, "content", "body", 0, "text"), at("attachments", 0, "content", "body", 1, "text")
			p.Link = at("attachments", 0, "content", "actions", 0, "url")
		default:
			p.Tool = map[string]string{"chat.googleapis.com": "Google Chat"}[host]
			if strings.HasPrefix(host, "cliq.") {
				p.Tool = "Zoho Cliq"
			} else if p.Tool == "" {
				p.Tool = "Mattermost"
			}
			var rest string
			p.Title, rest, _ = strings.Cut(at("text"), "\n")
			p.Title = strings.Trim(p.Title, "*")
			p.Detail, p.Link = split(rest)
		}
		if p.Title == "" || p.Link == "" {
			http.Error(w, "no_text", http.StatusBadRequest)
			return
		}
		t.mu.Lock()
		t.posts = append(t.posts, p)
		t.mu.Unlock()
		w.WriteHeader(status)
		if status != http.StatusNoContent {
			json.NewEncoder(w).Encode(reply)
		}
	})
	mux.HandleFunc("GET /team", func(w http.ResponseWriter, _ *http.Request) {
		type tool struct {
			Name, Where string
			Posts       []Post
		}
		var tools []tool
		for _, p := range slices.Backward(t.Posts()) {
			i := slices.IndexFunc(tools, func(o tool) bool { return o.Name == p.Tool })
			if i < 0 {
				where := map[string]string{"Slack": "The channel for privacy", "Jira": "New issues", "PagerDuty": "Alerts"}[p.Tool]
				tools, i = append(tools, tool{Name: p.Tool, Where: where}), len(tools)
			}
			if len(tools[i].Posts) < 30 {
				tools[i].Posts = append(tools[i].Posts, p)
			}
		}
		slices.SortFunc(tools, func(a, b tool) int { return strings.Compare(b.Name, a.Name) })
		teamPage.Execute(w, map[string]any{"Tools": tools})
	})
}

// Posts are in the order they came in.
func (t *Tools) Posts() []Post {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.posts)
}

// split takes the link off the end of a text.
func split(s string) (detail, link string) {
	i := strings.LastIndex(s, "\n")
	link = s[i+1:]
	if at := strings.Index(link, "http"); at >= 0 {
		link = strings.TrimRight(link[at:], ")>")
	}
	link, _, _ = strings.Cut(link, "|")
	return strings.TrimSpace(s[:max(i, 0)]), link
}

// dig follows keys and positions into parsed JSON. It is empty when there is no text at the end.
func dig(v any, path ...any) string {
	for _, step := range path {
		switch k := step.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			l, _ := v.([]any)
			if k >= len(l) {
				return ""
			}
			v = l[k]
		}
	}
	s, _ := v.(string)
	return s
}
