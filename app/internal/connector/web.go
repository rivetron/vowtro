package connector

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"golang.org/x/oauth2"
)

// maxAnswer is larger than for a webhook, because a store can hand over a person's whole copy at once.
const maxAnswer = 64 << 20

// web calls a store that speaks HTTP and JSON.
type web struct {
	a       address
	client  *http.Client
	base    string
	headers map[string]string
	// sign adds a signature that covers the whole request.
	sign func(r *http.Request, body []byte)
	// token is renewed when it runs out.
	token oauth2.TokenSource
}

func (n network) web(a address) *web {
	return &web{a: a, client: n.webClient(a), base: a.web(), headers: map[string]string{}}
}

func (w *web) close() { w.client.CloseIdleConnections() }

func (w *web) basic() *web {
	if w.a.user != "" || w.a.password != "" {
		w.headers["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(w.a.user+":"+w.a.password))
	}
	return w
}

// bearer signs in with the password of the address. The name in front of it does not matter then.
func (w *web) bearer() *web {
	if w.a.password != "" {
		w.headers["Authorization"] = "Bearer " + w.a.password
	}
	return w
}

// refused is an answer that is not a success. The body often says why.
type refused struct {
	status int
	body   []byte
}

func (r *refused) Error() string {
	if r.status == http.StatusUnauthorized || r.status == http.StatusForbidden {
		if m := messageIn(r.body); m != "" {
			return "the server refused this user: " + m
		}
		return "the server refused this user; check the name, the password and its rights"
	}
	if m := messageIn(r.body); m != "" {
		return "the server said: " + m
	}
	return fmt.Sprintf("the server answered with status %d", r.status)
}

func statusOf(err error) int {
	if r, ok := errors.AsType[*refused](err); ok {
		return r.status
	}
	return 0
}

// messageIn finds the sentence in an error, wherever a service puts it.
func messageIn(body []byte) string {
	var v any
	if bytes.HasPrefix(bytes.TrimSpace(body), []byte("<")) {
		// A web page is no sentence.
		return ""
	}
	if json.Unmarshal(body, &v) != nil {
		return strings.TrimSpace(string(body[:min(len(body), 300)]))
	}
	var look func(v any, depth int) string
	look = func(v any, depth int) string {
		if depth > 5 {
			return ""
		}
		switch x := v.(type) {
		case string:
			return x
		case []any:
			for _, e := range x {
				if m := look(e, depth+1); m != "" {
					return m
				}
			}
		case map[string]any:
			for _, k := range []string{"message", "reason", "msg", "Message", "error", "errors", "root_cause", "detail", "status"} {
				if m := look(x[k], depth+1); m != "" {
					return m
				}
			}
		}
		return ""
	}
	m := look(v, 0)
	return m[:min(len(m), 300)]
}

// raw sends a body as it is and returns the answer.
func (w *web) raw(ctx context.Context, method, path, contentType string, body []byte) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, method, w.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, nil, errors.New("the address is not usable")
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Vowtro (VTO-02)")
	for k, v := range w.headers {
		req.Header.Set(k, v)
	}
	if w.token != nil {
		t, err := w.token.Token()
		if err != nil {
			return nil, nil, errors.New("Google did not accept the service account's key")
		}
		t.SetAuthHeader(req)
	}
	if w.sign != nil {
		w.sign(req, body)
	}
	res, err := w.client.Do(req)
	if err != nil {
		return nil, nil, w.a.plain(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if err != nil {
		return nil, nil, w.a.plain(err)
	}
	if len(b) > maxAnswer {
		return nil, nil, errors.New("the answer is too large")
	}
	if res.StatusCode/100 != 2 {
		return b, res.Header, &refused{res.StatusCode, b}
	}
	return b, res.Header, nil
}

// call sends and reads JSON. Numbers keep every digit.
func (w *web) call(ctx context.Context, method, path string, in, out any) error {
	var body []byte
	kind := ""
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
		kind = "application/json"
	}
	b, _, err := w.raw(ctx, method, path, kind, body)
	if err != nil {
		return err
	}
	return readJSON(b, out)
}

func readJSON(b []byte, out any) error {
	if out == nil || len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(out); err != nil {
		return errors.New("the server did not answer with the JSON that was expected")
	}
	return nil
}
