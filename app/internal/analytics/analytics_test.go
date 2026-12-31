package analytics

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/core"
)

var events = []core.UsageEvent{
	{ID: "e1", At: time.Now(), Name: "request_opened", Props: json.RawMessage(`{"kind":"erasure"}`), Instance: "i1"},
	{ID: "e2", At: time.Now(), Name: "page_viewed", Props: json.RawMessage(`{"page":"map"}`), Instance: "i1"},
}

func TestWebhookIsSigned(t *testing.T) {
	var ok bool
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		ok = connector.Verify("s", r.Header.Get(connector.SignatureHeader), b, time.Now()) && strings.Contains(string(b), `"batch_id":"b1"`)
	}))
	defer server.Close()
	sink, err := Open(context.Background(), config.Config{AnalyticsSink: "webhook", AnalyticsWebhookURL: server.URL, AnalyticsSecret: "s", AllowPrivateNetworks: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := sink.Send(context.Background(), "b1", events); err != nil || !ok {
		t.Fatal(err, ok)
	}
}

func TestBigQueryAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		upload int
		job    string
		ok     bool
	}{
		"loaded":        {200, `{"status":{"state":"DONE"}}`, true},
		"already there": {409, `{"status":{"state":"DONE"}}`, true},
		"load failed":   {200, `{"status":{"state":"DONE","errorResult":{"message":"bad rows"}}}`, false},
		"no permission": {403, ``, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "POST" {
				w.WriteHeader(tc.upload)
				return
			}
			w.Write([]byte(tc.job))
		}))
		sink, err := Open(context.Background(), config.Config{AnalyticsSink: "bigquery", BigQueryProject: "p", BigQueryDataset: "d", BigQueryTable: "t", BigQueryEndpoint: server.URL})
		if err != nil {
			t.Fatal(err)
		}
		if err := sink.Send(context.Background(), "b", events); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
		server.Close()
	}
}

func TestBigQueryEmulator(t *testing.T) {
	url := os.Getenv("VOWTRO_TEST_BIGQUERY_URL")
	if url == "" {
		t.Skip("set VOWTRO_TEST_BIGQUERY_URL, or run: make test")
	}
	table := "t" + strings.ReplaceAll(uuid.NewString(), "-", "")
	sink, err := Open(context.Background(), config.Config{AnalyticsSink: "bigquery", BigQueryProject: "test", BigQueryDataset: "usage", BigQueryTable: table, BigQueryEndpoint: url})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := sink.Send(ctx, uuid.NewString(), events); err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(url+"/bigquery/v2/projects/test/queries", "application/json",
		bytes.NewReader([]byte(`{"useLegacySql":false,"query":"select count(distinct event_id), min(name), max(props) from usage.`+table+` where occurred_at > timestamp('2020-01-01')"}`)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(b), `"v":"2"`) || !strings.Contains(string(b), "page_viewed") {
		t.Fatalf("%s", b)
	}
}
