package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// httpConfig describes a web API, so most SaaS tools can be connected without writing code.
// Paths and bodies may use {{email}}, {{phone}}, {{external_id}} and, after a find, {{id}}.
type httpConfig struct {
	BaseURL string            `json:"base_url"`
	Headers map[string]string `json:"headers,omitempty"`
	Find    endpoint          `json:"find"`
	// ItemsPath points to the list of matches in the find response, such as "results".
	// Leave it empty when the response is a single record.
	ItemsPath string    `json:"items_path,omitempty"`
	IDField   string    `json:"id_field,omitempty"`
	Stop      *endpoint `json:"stop,omitempty"`
	// StopField holds StopValue in a found record once use has stopped.
	StopField string `json:"stop_field,omitempty"`
	StopValue string `json:"stop_value,omitempty"`
	// Start is called once a person has agreed. It may add someone the system does not know yet.
	Start  *endpoint `json:"start,omitempty"`
	Delete *endpoint `json:"delete,omitempty"`
	// Read returns one whole record. Without it, a person's copy holds what the find response says about them.
	Read *endpoint `json:"read,omitempty"`
}

type endpoint struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Body   string `json:"body,omitempty"`
}

type httpAPI struct {
	cfg      httpConfig
	identity string
	client   *http.Client
}

func newHTTP(raw json.RawMessage, identity string, net network) (*httpAPI, error) {
	h := &httpAPI{identity: identity, client: net.client()}
	if err := decode(raw, &h.cfg); err != nil {
		return nil, err
	}
	if err := CheckTarget(h.cfg.BaseURL, net.allowPrivate); err != nil {
		return nil, fmt.Errorf("base address: %w", err)
	}
	h.cfg.BaseURL = strings.TrimRight(h.cfg.BaseURL, "/")
	for name, e := range map[string]*endpoint{"find": &h.cfg.Find, "stop": h.cfg.Stop, "start": h.cfg.Start, "delete": h.cfg.Delete, "read": h.cfg.Read} {
		if e == nil {
			continue
		}
		if e.Method == "" || !strings.HasPrefix(e.Path, "/") {
			return nil, fmt.Errorf("%s needs a method and a path that starts with /", name)
		}
		if name != "find" && h.cfg.IDField == "" && strings.Contains(e.Path+e.Body, "{{id}}") {
			return nil, fmt.Errorf("%s uses {{id}}, so set the id field", name)
		}
	}
	return h, nil
}

func (h *httpAPI) fill(template string, c Call, id string, escape func(string) string) string {
	return strings.NewReplacer(
		"{{email}}", escape(c.Subject.Email),
		"{{phone}}", escape(c.Subject.Phone),
		"{{external_id}}", escape(c.Subject.ExternalID),
		"{{id}}", escape(id),
	).Replace(template)
}

// climbs says whether a value holds a ".." step. Anyone can type an ID in the request form, and servers
// may read /users/.. as /.
func climbs(value string) bool {
	return slices.ContainsFunc(strings.FieldsFunc(value, func(r rune) bool { return r == '/' || r == '\\' }),
		func(step string) bool { return step == "." || step == ".." })
}

func jsonEscape(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

func (h *httpAPI) do(ctx context.Context, e endpoint, c Call, id string) (int, []byte, error) {
	for _, v := range []string{c.Subject.Email, c.Subject.Phone, c.Subject.ExternalID, id} {
		if climbs(v) {
			return 0, nil, errors.New("this person's ID would change which address is called, so nothing was sent")
		}
	}
	var body *bytes.Reader = bytes.NewReader([]byte(h.fill(e.Body, c, id, jsonEscape)))
	req, err := http.NewRequestWithContext(ctx, e.Method, h.cfg.BaseURL+h.fill(e.Path, c, id, url.QueryEscape), body)
	if err != nil {
		return 0, nil, errors.New("the request could not be built from these settings")
	}
	if e.Body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.ID != "" {
		req.Header.Set("Idempotency-Key", c.ID)
	}
	for k, v := range h.cfg.Headers {
		req.Header.Set(k, v)
	}
	res, err := h.client.Do(req)
	if err != nil {
		return 0, nil, withoutURL(err)
	}
	b, err := readBody(res)
	return res.StatusCode, b, err
}

func ok(status int) error {
	if status >= 200 && status < 300 {
		return nil
	}
	return fmt.Errorf("the system answered with status %d", status)
}

// ids returns one entry per matching record. The entry is empty when no id field is set.
func (h *httpAPI) ids(ctx context.Context, c Call) ([]string, error) {
	return h.values(ctx, c, h.cfg.IDField)
}

// items finds the person's records.
func (h *httpAPI) items(ctx context.Context, c Call) ([]any, error) {
	status, body, err := h.do(ctx, h.cfg.Find, c, "")
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err := ok(status); err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	var doc any
	if err := d.Decode(&doc); err != nil {
		return nil, errors.New("the find response is not JSON")
	}
	items := []any{doc}
	if h.cfg.ItemsPath != "" || isList(doc) {
		list, found := walk(doc, h.cfg.ItemsPath).([]any)
		// A wrong path must not look like "nothing found", or a report would claim data is gone.
		if !found {
			return nil, fmt.Errorf("no list at %q in the find response", h.cfg.ItemsPath)
		}
		items = list
	}
	return items, nil
}

// values reads one field of each matching record.
func (h *httpAPI) values(ctx context.Context, c Call, field string) ([]string, error) {
	items, err := h.items(ctx, c)
	if err != nil {
		return nil, err
	}
	values := make([]string, len(items))
	for i, item := range items {
		if field == "" {
			continue
		}
		v := walk(item, field)
		if v == nil {
			return nil, fmt.Errorf("no %q in a found record", field)
		}
		values[i] = fmt.Sprint(v)
	}
	return values, nil
}

func isList(v any) bool { _, ok := v.([]any); return ok }

func walk(v any, path string) any {
	if path == "" {
		return v
	}
	for part := range strings.SplitSeq(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[part]
	}
	return v
}

func (h *httpAPI) Test(ctx context.Context) error {
	_, err := h.ids(ctx, Call{Subject: Subject{
		Email: "connection-test@example.invalid", Phone: "+10000000000", ExternalID: "vowtro-connection-test"}})
	return err
}

func (h *httpAPI) Find(ctx context.Context, c Call) (int, error) {
	ids, err := h.ids(ctx, c)
	return len(ids), err
}

func (h *httpAPI) each(ctx context.Context, e *endpoint, c Call) (int, error) {
	if e == nil {
		return 0, ErrUnsupported
	}
	ids, err := h.ids(ctx, c)
	if err != nil {
		return 0, err
	}
	// Without {{id}} one call covers every match.
	calls := ids
	if !strings.Contains(e.Path+e.Body, "{{id}}") && len(ids) > 1 {
		calls = ids[:1]
	}
	for _, id := range calls {
		status, _, err := h.do(ctx, *e, c, id)
		if err != nil {
			return 0, err
		}
		if status == http.StatusNotFound || status == http.StatusGone {
			continue
		}
		if err := ok(status); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

func (h *httpAPI) Start(ctx context.Context, c Call) error {
	if e := h.cfg.Start; e != nil && !strings.Contains(e.Path+e.Body, "{{id}}") {
		status, _, err := h.do(ctx, *e, c, "")
		if err != nil {
			return err
		}
		return ok(status)
	}
	n, err := h.each(ctx, h.cfg.Start, c)
	if err == nil && n == 0 {
		return ErrUnknown
	}
	return err
}

func (h *httpAPI) Stop(ctx context.Context, c Call) error {
	_, err := h.each(ctx, h.cfg.Stop, c)
	return err
}

func (h *httpAPI) InUse(ctx context.Context, c Call) (int, error) {
	if h.cfg.StopField == "" {
		return 0, ErrUnsupported
	}
	values, err := h.values(ctx, c, h.cfg.StopField)
	n := 0
	for _, v := range values {
		if v != h.cfg.StopValue {
			n++
		}
	}
	return n, err
}

func (h *httpAPI) Delete(ctx context.Context, c Call) (int, error) {
	return h.each(ctx, h.cfg.Delete, c)
}

func (h *httpAPI) Read(ctx context.Context, c Call) ([]Records, error) {
	name := h.cfg.ItemsPath
	if name == "" {
		name = "records"
	}
	var all copied
	if h.cfg.Read == nil {
		items, err := h.items(ctx, c)
		if err != nil {
			return nil, err
		}
		rows := make([]json.RawMessage, len(items))
		for i, item := range items {
			if rows[i], err = json.Marshal(item); err != nil {
				return nil, err
			}
		}
		err = all.add(name, rows)
		return all, err
	}
	ids, err := h.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(h.cfg.Read.Path+h.cfg.Read.Body, "{{id}}") && len(ids) > 1 {
		ids = ids[:1]
	}
	for _, id := range ids {
		status, body, err := h.do(ctx, *h.cfg.Read, c, id)
		if err != nil {
			return nil, err
		}
		if status == http.StatusNotFound || status == http.StatusGone {
			continue
		}
		if err := ok(status); err != nil {
			return nil, err
		}
		if !json.Valid(body) {
			return nil, errors.New("the read response is not JSON")
		}
		if err := all.add(name, []json.RawMessage{body}); err != nil {
			return nil, err
		}
	}
	return all, nil
}
