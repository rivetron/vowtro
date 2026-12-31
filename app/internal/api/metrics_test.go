package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/metrics"
)

func TestNumbersForPrometheus(t *testing.T) {
	a := start(t, nil).connect()
	m := metrics.New(a.core, "1.2.3")
	server := httptest.NewServer(m.Handler())
	defer server.Close()
	numbers := func() string {
		res, err := http.Get(server.URL + "/metrics")
		must(t, err)
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		must(t, err)
		if res.StatusCode != 200 {
			t.Fatalf("%d %s", res.StatusCode, b)
		}
		return string(b)
	}
	a.open("erasure", "asha@example.com", nil)
	a.admin.ok("PUT", "/deletions/pause", map[string]any{"reason": "Moving"})
	a.set(`update requests set due_at = now() - interval '1 day'`)
	a.set(`insert into jobs (kind, status, payload) values ('mail', 'failed', '{}')`)
	must(t, a.core.SaveBackup(context.Background(), core.Backup{At: time.Now(), Error: "no room"}))
	a.set(`insert into evidence_stamps (seq, hash, at, signer, trusted, token) values (1, 'x', to_timestamp(1700000000), 'x', false, '')`)
	m.Count(http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	all := numbers()
	for _, want := range []string{
		`vowtro_requests{status="`, `vowtro_requests_overdue 1`, `vowtro_deletions_paused 1`, `vowtro_jobs_failed{kind="mail"} 1`, `vowtro_backup_ok 0`,
		`vowtro_backup_success 0`, `vowtro_evidence_stamped 1.7e+09`, `vowtro_systems{health="`, `vowtro_database_up 1`, `vowtro_build_info{version="1.2.3"} 1`,
		`vowtro_http_request_seconds_count{code="404",method="get"} 1`, `vowtro_steps_failed 0`, `vowtro_steps_by_hand 0`, `vowtro_data_returned 0`, `vowtro_work_waits 0`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("%s is missing", want)
		}
	}
	if strings.Contains(all, "asha") {
		t.Error("a person is in the numbers")
	}
	// The alert rules only ask for numbers that exist.
	rules, err := os.ReadFile("../../../deploy/monitoring/alerts.yaml")
	must(t, err)
	for _, name := range regexp.MustCompile(`vowtro_[a-z_]+`).FindAllString(string(rules), -1) {
		if !strings.Contains(all, "\n"+name) {
			t.Errorf("the alerts use %s, which is not a number of Vowtro", name)
		}
	}
	// The web app itself does not show them.
	if status, b := a.admin.raw("GET", "/metrics", nil); strings.Contains(string(b), "vowtro_requests") {
		t.Fatalf("%d: the numbers are on the public address", status)
	}
	a.small.Close()
	if all := numbers(); !strings.Contains(all, "vowtro_database_up 0") {
		t.Error("nobody hears that the database is away")
	}
}
