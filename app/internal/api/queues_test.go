package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/core"
)

// queue stands in for a broker that is reached over HTTP. It keeps what it is sent.
type queue struct {
	mu   sync.Mutex
	sent []map[string]any
}

func (q *queue) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/admin/") {
		io.WriteString(w, `{"partitions":1}`)
		return
	}
	var in struct {
		Messages []struct{ Payload string }
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, m := range in.Messages {
		var event map[string]any
		if json.Unmarshal([]byte(m.Payload), &event) == nil {
			q.sent = append(q.sent, event)
		}
	}
	io.WriteString(w, `{"messagePublishResults":[{"messageId":"1"}]}`)
}

func (q *queue) of(action string) []map[string]any {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []map[string]any
	for _, e := range q.sent {
		if e["action"] == action {
			out = append(out, e)
		}
	}
	return out
}

func TestAQueueIsAskedAndItsReaderConfirms(t *testing.T) {
	a := start(t, nil)
	q := &queue{}
	broker := httptest.NewServer(q)
	defer broker.Close()
	a.admin.ok("PUT", "/purposes", map[string]any{"key": "marketing", "name": "Marketing"})
	in := map[string]any{"name": "Events", "kind": "pulsar", "identity": "email", "allow_delete": true, "purposes": []string{"marketing"},
		"config": map[string]any{"dsn": strings.Replace(broker.URL, "http", "pulsar", 1), "topic": "privacy", "secret": "a secret of its own"}}
	system := a.admin.ok("POST", "/systems", in)["id"].(string)
	if s := a.admin.ok("POST", "/systems/"+system+"/test", nil); s["health"] != "ok" {
		t.Fatal(s)
	}
	if cfg := a.admin.ok("GET", "/systems/"+system+"/config", nil); cfg["secret"] != "••••••••" || cfg["dsn"] != "••••••••" {
		t.Fatalf("shown: %v", cfg)
	}

	id := a.open("withdrawal", "neha@example.com", map[string]any{"purposes": []string{"marketing"}})
	d := a.waitStatus(id, "awaiting_approval")
	stop := find(d, "Events", "stop", 1)
	if stop.Status != "needs_person" || !strings.Contains(stop.Detail, "sent a message") {
		t.Fatalf("%+v", stop)
	}
	if asked := q.of("stop"); len(asked) != 1 || asked[0]["id"] != stop.ID {
		t.Fatalf("asked %v", asked)
	}
	key := a.keyed("steps:confirm")
	a.keyed("restores:write").refused(403, "steps:confirm", "POST", "/tasks/"+stop.ID+"/confirm", map[string]any{})
	key.ok("POST", "/tasks/"+stop.ID+"/confirm", map[string]any{"note": "Stopped 2 lists"})
	key.ok("POST", "/tasks/"+stop.ID+"/confirm", map[string]any{})
	if s := find(a.request(id), "Events", "stop", 1); s.Status != "done" || s.Detail != "Stopped 2 lists" {
		t.Fatalf("%+v", s)
	}
	// Nobody can ask a queue what it did, so the look before a deletion is not something a key can settle.
	key.refused(409, "asked for with a message", "POST", "/tasks/"+find(d, "Events", "preview", 1).ID+"/confirm", map[string]any{})

	a.approve(id, func(core.RequestDetail) []core.Choice { return []core.Choice{{SystemID: system, Delete: true}} })
	eventually(t, "the message about the deletion", func() bool { return len(q.of("delete")) == 1 })
	key.ok("POST", "/tasks/"+q.of("delete")[0]["id"].(string)+"/confirm", map[string]any{})
	d = a.waitStatus(id, "completed")
	if strings.Contains(d.Outcome, "still gone") || !strings.Contains(d.Outcome, "Deleted from 1 system") {
		t.Fatalf("it says more than it knows: %s", d.Outcome)
	}
	if n := len(q.of("stop")); n != 1 {
		t.Fatalf("asked to stop %d times", n)
	}

	// A service that had nothing says so. There is still no queue to look into afterwards.
	id = a.open("erasure", "stranger@example.com", nil)
	a.approve(id, func(core.RequestDetail) []core.Choice { return []core.Choice{{SystemID: system, Delete: true}} })
	eventually(t, "the second message", func() bool { return len(q.of("delete")) == 2 })
	key.ok("POST", "/tasks/"+q.of("delete")[1]["id"].(string)+"/confirm", map[string]any{"nothing": true})
	d = a.waitStatus(id, "completed")
	if d.Outcome != "Nothing was found about this person" || find(d, "Events", "recheck", 1).ID != "" {
		t.Fatalf("%s %+v", d.Outcome, d.Tasks)
	}
}

func TestAKeyConfirmsNothingElse(t *testing.T) {
	a := start(t, nil).connect()
	id := a.open("erasure", "neha@example.com", nil)
	a.approveAll(id)
	eventually(t, "the step by hand", func() bool { return find(a.request(id), "Accounts", "delete", 1).Status == "needs_person" })
	a.keyed("steps:confirm").refused(409, "asked for with a message", "POST", "/tasks/"+find(a.request(id), "Accounts", "delete", 1).ID+"/confirm", map[string]any{"note": "x"})
}

func TestEveryKindIsListed(t *testing.T) {
	a := start(t, nil)
	seen := map[string]bool{}
	for _, k := range a.admin.list("/kinds") {
		id := k["id"].(string)
		if seen[id] || k["name"] == "" || k["group"] == "" || k["form"] == "" {
			t.Errorf("%v", k)
		}
		seen[id] = true
	}
	if len(seen) != len(connector.Kinds()) || len(seen) < 80 {
		t.Errorf("%d kinds", len(seen))
	}
	a.admin.refused(400, "no kind of system", "POST", "/systems", map[string]any{"name": "X", "kind": "abacus", "identity": "email"})
}
