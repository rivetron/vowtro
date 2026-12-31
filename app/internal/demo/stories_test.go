package demo

import "testing"

func TestStories(t *testing.T) {
	const (
		took     = `{"id":"1","event":"consent.withdrawn","at":"2026-12-27T13:00:01Z","data":{"purposes":["marketing"],"ref":"VTO-00020","request_id":"a"}}`
		returned = `{"id":"2","event":"data.returned","at":"2026-12-27T13:00:02Z","data":{"kind":"withdrawal","ref":"VTO-00020","request_id":"a","status":"awaiting_approval"}}`
		agreed   = `{"id":"3","event":"consent.granted","at":"2026-12-27T13:00:03Z","data":{"purpose":"reminders"}}`
		done     = `{"id":"4","event":"request.completed","at":"2026-12-27T13:00:04Z","data":{"kind":"withdrawal","ref":"VTO-00020","request_id":"a","status":"completed"}}`
	)
	// The first two came in the wrong order, one came twice, and one is not from Vowtro.
	got := stories([]string{returned, took, agreed, took, "nonsense", done}, "https://privacy.example.com")
	if len(got) != 2 {
		t.Fatalf("stories: %+v", got)
	}
	r, c := got[0], got[1]
	if r.Title != "VTO-00020 · Consent taken back" || r.State != "Finished" || r.Link != "https://privacy.example.com/requests/a" {
		t.Errorf("request: %+v", r)
	}
	var steps []string
	for _, s := range r.Steps {
		steps = append(steps, s.Text)
	}
	if want := []string{"Took back consent for marketing", "Deleted data came back", "Request finished"}; len(steps) != 3 || steps[0] != want[0] || steps[1] != want[1] || steps[2] != want[2] {
		t.Errorf("steps: %q", steps)
	}
	if c.Title != "New consent" || c.Steps[0].Text != "Agreed to reminders" || c.Link != "" {
		t.Errorf("consent: %+v", c)
	}
	if got := sentence("request.due_soon"); got != "Request due soon" {
		t.Errorf("sentence: %q", got)
	}
}
