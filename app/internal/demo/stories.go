package demo

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// story is what Vowtro told the company about one request, or a consent on its own.
type story struct {
	Key, Title, Link, State, Tone, Raw string
	Steps                              []storyStep
}

type storyStep struct {
	Text, Tone string
	At         time.Time
}

type message struct {
	ID    string    `json:"id"`
	Event string    `json:"event"`
	At    time.Time `json:"at"`
	Data  struct {
		RequestID string   `json:"request_id"`
		Ref       string   `json:"ref"`
		Kind      string   `json:"kind"`
		Status    string   `json:"status"`
		Purpose   string   `json:"purpose"`
		Purposes  []string `json:"purposes"`
	} `json:"data"`
	raw string
}

var kinds = map[string]string{"withdrawal": "Consent taken back", "erasure": "Deletion", "access": "Copy of their data"}

// step says in words what a message means.
func (m message) step() storyStep {
	switch m.Event {
	case "consent.granted":
		return storyStep{"Agreed to " + m.Data.Purpose, "use", m.At}
	case "consent.withdrawn":
		return storyStep{"Took back consent for " + strings.Join(m.Data.Purposes, ", "), "", m.At}
	case "data.returned":
		return storyStep{"Deleted data came back", "warn", m.At}
	case "use.resumed":
		return storyStep{"Stopped use started again", "warn", m.At}
	case "request.completed":
		return storyStep{"Request finished", "good", m.At}
	}
	return storyStep{sentence(m.Event), "", m.At}
}

// sentence turns request.due_soon into "Request due soon".
func sentence(name string) string {
	name = strings.NewReplacer(".", " ", "_", " ").Replace(name)
	if name == "" {
		return "A message without a name"
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// stories puts the messages of each request together, the newest request first. Vowtro may send a message twice or
// out of order, as every webhook sender does.
func stories(events []string, vowtro string) []story {
	var all []message
	for _, raw := range events {
		var m message
		if json.Unmarshal([]byte(raw), &m) != nil {
			continue
		}
		if m.ID != "" && slices.ContainsFunc(all, func(o message) bool { return o.ID == m.ID }) {
			continue
		}
		var pretty bytes.Buffer
		if json.Indent(&pretty, []byte(raw), "", "  ") == nil {
			m.raw = pretty.String()
		}
		all = append(all, m)
	}
	slices.SortStableFunc(all, func(a, b message) int { return a.At.Compare(b.At) })

	var out []story
	for _, m := range all {
		key := cmp.Or(m.Data.RequestID, m.ID)
		i := slices.IndexFunc(out, func(s story) bool { return s.Key == key })
		s := story{Key: key, Title: cmp.Or(m.Data.Ref, "No request")}
		if m.Event == "consent.granted" {
			s.Title, s.State, s.Tone = "New consent", "Agreed", "use"
		}
		if i >= 0 {
			// It moves to the end, because it has news.
			s = out[i]
			out = slices.Delete(out, i, i+1)
		}
		if m.Data.RequestID != "" {
			if vowtro != "" {
				s.Link = vowtro + "/requests/" + m.Data.RequestID
			}
			if m.Data.Kind != "" {
				s.Title = m.Data.Ref + " · " + cmp.Or(kinds[m.Data.Kind], sentence(m.Data.Kind))
			}
			switch m.Data.Status {
			case "completed":
				s.State, s.Tone = "Finished", "good"
			case "closed":
				s.State, s.Tone = "Closed", ""
			case "awaiting_approval":
				s.State, s.Tone = "Needs approval", "warn"
			default:
				s.State, s.Tone = "In progress", "use"
			}
		}
		s.Steps = append(s.Steps, m.step())
		s.Raw = strings.TrimPrefix(s.Raw+"\n\n"+m.raw, "\n\n")
		out = append(out, s)
	}
	slices.Reverse(out)
	return out
}
