package connector

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rivetron/vowtro/internal/crypt"
)

const SignatureHeader = "Vowtro-Signature"

type webhookConfig struct {
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

type webhook struct {
	cfg      webhookConfig
	identity string
	client   *http.Client
}

type webhookRequest struct {
	ID       string   `json:"id"`
	Action   string   `json:"action"`
	Subject  *Subject `json:"subject,omitempty"`
	Purposes []string `json:"purposes,omitempty"`
	Identity string   `json:"identity,omitempty"`
	Hashes   []string `json:"hashes,omitempty"`
}

type webhookResponse struct {
	// Status is "done", "pending" or "unsupported".
	Status  string    `json:"status"`
	Count   *int      `json:"count"`
	Matches []Subject `json:"matches"`
	Records []Records `json:"records"`
}

func newWebhook(raw json.RawMessage, identity string, net network) (*webhook, error) {
	w := &webhook{identity: identity, client: net.client()}
	if err := decode(raw, &w.cfg); err != nil {
		return nil, err
	}
	if err := CheckTarget(w.cfg.URL, net.allowPrivate); err != nil {
		return nil, fmt.Errorf("webhook address: %w", err)
	}
	if len(w.cfg.Secret) < 16 {
		return nil, errors.New("the signing secret needs at least 16 characters")
	}
	return w, nil
}

// Sign covers the time and body, so a captured call cannot be replayed later or altered.
func Sign(secret string, at time.Time, body []byte) string {
	t := strconv.FormatInt(at.Unix(), 10)
	return "t=" + t + ",v1=" + hex.EncodeToString(crypt.HMAC([]byte(secret), t+"."+string(body)))
}

// Verify is the check a receiver makes. The demo target uses it, and the docs show the same steps.
func Verify(secret, header string, body []byte, now time.Time) bool {
	t, _, ok := strings.Cut(strings.TrimPrefix(header, "t="), ",")
	unix, err := strconv.ParseInt(t, 10, 64)
	if !ok || err != nil {
		return false
	}
	at := time.Unix(unix, 0)
	return now.Sub(at).Abs() <= 5*time.Minute && crypt.Equal(header, Sign(secret, at, body))
}

// Post sends a signed JSON body and returns the response body of a 2xx answer.
func Post(ctx context.Context, client *http.Client, url, secret string, body []byte) ([]byte, error) {
	status, b, err := PostJSON(ctx, client, url, http.Header{SignatureHeader: {Sign(secret, time.Now(), body)}}, body)
	if err != nil {
		return nil, err
	}
	return b, ok(status)
}

// PostJSON returns whatever the other side answered, good or bad.
func PostJSON(ctx context.Context, client *http.Client, url string, header http.Header, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header = header
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Vowtro (VTO-02)")
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, withoutURL(err)
	}
	b, err := readBody(res)
	return res.StatusCode, b, err
}

func (w *webhook) call(ctx context.Context, r webhookRequest) (webhookResponse, error) {
	var out webhookResponse
	body, err := json.Marshal(r)
	if err != nil {
		return out, err
	}
	b, err := Post(ctx, w.client, w.cfg.URL, w.cfg.Secret, body)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return out, errors.New("the webhook did not answer with JSON")
	}
	switch out.Status {
	case "done":
		return out, nil
	case "pending":
		return out, ErrPending
	case "unsupported":
		return out, ErrUnsupported
	}
	return out, errors.New(`the webhook must answer with a status of "done", "pending" or "unsupported"`)
}

func (w *webhook) act(ctx context.Context, action string, c Call) (int, error) {
	out, err := w.call(ctx, webhookRequest{ID: c.ID, Action: action, Subject: &c.Subject, Purposes: c.Purposes})
	if err != nil {
		return 0, err
	}
	// A missing count must not be read as zero, or a report would claim data is gone.
	if action != "stop" && action != "start" && (out.Count == nil || *out.Count < 0) {
		return 0, fmt.Errorf("the webhook must answer %q with a count", action)
	}
	if out.Count == nil {
		return 0, nil
	}
	return *out.Count, nil
}

func (w *webhook) Test(ctx context.Context) error {
	_, err := w.call(ctx, webhookRequest{Action: "test"})
	return err
}

func (w *webhook) Find(ctx context.Context, c Call) (int, error) { return w.act(ctx, "find", c) }

func (w *webhook) Stop(ctx context.Context, c Call) error {
	_, err := w.act(ctx, "stop", c)
	return err
}

func (w *webhook) Start(ctx context.Context, c Call) error {
	_, err := w.act(ctx, "start", c)
	return err
}

func (w *webhook) InUse(ctx context.Context, c Call) (int, error) { return w.act(ctx, "in_use", c) }

func (w *webhook) Delete(ctx context.Context, c Call) (int, error) { return w.act(ctx, "delete", c) }

func (w *webhook) Read(ctx context.Context, c Call) ([]Records, error) {
	out, err := w.call(ctx, webhookRequest{ID: c.ID, Action: "read", Subject: &c.Subject})
	if err != nil {
		return nil, err
	}
	// An empty list says that there is nothing. Without a list we do not know.
	if out.Records == nil {
		return nil, errors.New(`the webhook must answer "read" with a list of records`)
	}
	return out.Records, nil
}

func (w *webhook) Match(ctx context.Context, _ []byte, hashes [][]byte) ([]Subject, error) {
	r := webhookRequest{Action: "match", Identity: w.identity}
	for _, h := range hashes {
		r.Hashes = append(r.Hashes, hex.EncodeToString(h))
	}
	out, err := w.call(ctx, r)
	if err != nil {
		return nil, err
	}
	for i := range out.Matches {
		out.Matches[i] = out.Matches[i].Normalize()
	}
	return out.Matches, nil
}
