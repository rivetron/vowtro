// Package analytics sends usage events out of the instance. To support a new destination, implement
// core.Sink and add it to Open.
package analytics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"

	"golang.org/x/oauth2/google"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/core"
)

// Open returns nil when events only stay in Vowtro's own database.
func Open(ctx context.Context, cfg config.Config) (core.Sink, error) {
	switch cfg.AnalyticsSink {
	case "webhook":
		return webhook{cfg.AnalyticsWebhookURL, cfg.AnalyticsSecret, connector.Client(cfg.AllowPrivateNetworks)}, nil
	case "bigquery":
		return newBigQuery(ctx, cfg)
	}
	return nil, nil
}

type webhook struct {
	url, secret string
	client      *http.Client
}

func (w webhook) Send(ctx context.Context, batchID string, events []core.UsageEvent) error {
	body, err := json.Marshal(map[string]any{"batch_id": batchID, "events": events})
	if err != nil {
		return err
	}
	_, err = connector.Post(ctx, w.client, w.url, w.secret, body)
	return err
}

// bigQuery uses batch load jobs, which are free and work in the BigQuery sandbox. Streaming does not.
type bigQuery struct {
	client   *http.Client
	base     string
	cfg      config.Config
	pollWait time.Duration
}

const bigQueryScope = "https://www.googleapis.com/auth/bigquery"

func newBigQuery(ctx context.Context, cfg config.Config) (*bigQuery, error) {
	b := &bigQuery{base: "https://bigquery.googleapis.com", cfg: cfg, pollWait: time.Second}
	if cfg.BigQueryEndpoint != "" {
		b.base, b.client = cfg.BigQueryEndpoint, &http.Client{Timeout: time.Minute}
		return b, nil
	}
	client, err := google.DefaultClient(ctx, bigQueryScope)
	if err != nil {
		return nil, fmt.Errorf("BigQuery sign-in: %w", err)
	}
	client.Timeout = time.Minute
	b.client = client
	return b, nil
}

type object = map[string]any

func (b *bigQuery) Send(ctx context.Context, batchID string, events []core.UsageEvent) error {
	// The fixed job ID makes BigQuery refuse a repeat of a batch it already has.
	jobID := "vowtro_" + strings.ReplaceAll(batchID, "-", "")
	field := func(name, kind string) object { return object{"name": name, "type": kind} }
	job := object{
		"jobReference": object{"projectId": b.cfg.BigQueryProject, "jobId": jobID, "location": b.cfg.BigQueryLocation},
		"configuration": object{"load": object{
			"destinationTable": object{"projectId": b.cfg.BigQueryProject, "datasetId": b.cfg.BigQueryDataset, "tableId": b.cfg.BigQueryTable},
			"sourceFormat":     "NEWLINE_DELIMITED_JSON", "createDisposition": "CREATE_IF_NEEDED", "writeDisposition": "WRITE_APPEND",
			"timePartitioning": object{"type": "DAY", "field": "occurred_at"},
			"schema": object{"fields": []object{
				field("event_id", "STRING"), field("occurred_at", "TIMESTAMP"), field("instance", "STRING"), field("name", "STRING"), field("props", "STRING")}},
		}},
	}
	var rows bytes.Buffer
	enc := json.NewEncoder(&rows)
	for _, e := range events {
		if err := enc.Encode(object{"event_id": e.ID, "occurred_at": e.At.UTC().Format("2006-01-02T15:04:05.000000Z"), "instance": e.Instance, "name": e.Name, "props": string(e.Props)}); err != nil {
			return err
		}
	}

	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	meta, err := m.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json; charset=UTF-8"}})
	if err != nil {
		return err
	}
	if err := json.NewEncoder(meta).Encode(job); err != nil {
		return err
	}
	data, err := m.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/octet-stream"}})
	if err != nil {
		return err
	}
	if _, err := data.Write(rows.Bytes()); err != nil {
		return err
	}
	if err := m.Close(); err != nil {
		return err
	}

	status, answer, err := b.do(ctx, http.MethodPost, "/upload/bigquery/v2/projects/"+b.cfg.BigQueryProject+"/jobs?uploadType=multipart",
		"multipart/related; boundary="+m.Boundary(), &body)
	if err != nil {
		return err
	}
	if status != http.StatusConflict && status/100 != 2 {
		return fmt.Errorf("BigQuery answered with status %d: %.300s", status, answer)
	}
	return b.wait(ctx, jobID)
}

func (b *bigQuery) wait(ctx context.Context, jobID string) error {
	path := "/bigquery/v2/projects/" + b.cfg.BigQueryProject + "/jobs/" + jobID
	if b.cfg.BigQueryLocation != "" {
		path += "?location=" + b.cfg.BigQueryLocation
	}
	for {
		status, answer, err := b.do(ctx, http.MethodGet, path, "", nil)
		if err != nil {
			return err
		}
		if status != http.StatusOK {
			return fmt.Errorf("BigQuery job status answered with %d: %.300s", status, answer)
		}
		var job struct {
			Status struct {
				State       string `json:"state"`
				ErrorResult *struct {
					Message string `json:"message"`
				} `json:"errorResult"`
			} `json:"status"`
		}
		if err := json.Unmarshal(answer, &job); err != nil {
			return errors.New("BigQuery did not answer with JSON")
		}
		if e := job.Status.ErrorResult; e != nil {
			return fmt.Errorf("BigQuery load failed: %s", e.Message)
		}
		if job.Status.State == "DONE" {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(b.pollWait):
		}
	}
}

func (b *bigQuery) do(ctx context.Context, method, path, contentType string, body io.Reader) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, b.base+path, body)
	if err != nil {
		return 0, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := b.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, answer, err
}
