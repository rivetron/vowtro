package connector

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNetworkRules(t *testing.T) {
	for _, tc := range []struct {
		address string
		private bool
		allowed bool
	}{
		{"169.254.169.254:80", true, false},
		{"[::ffff:169.254.169.254]:80", true, false},
		{"[fe80::1]:80", true, false},
		{"0.0.0.0:80", true, false},
		{"10.0.0.5:5432", true, true},
		{"10.0.0.5:5432", false, false},
		{"127.0.0.1:80", false, false},
		{"[::1]:80", false, false},
		{"100.100.1.1:80", false, false},
		{"[fd00::1]:80", false, false},
		{"93.184.216.34:443", false, true},
		// Cloud credentials live at these too, and some of them look like ordinary addresses.
		{"100.100.100.200:80", true, false},
		{"168.63.129.16:80", true, false},
		{"192.0.0.192:80", true, false},
		{"[fd00:ec2::254]:80", true, false},
		{"[fd20:ce::254]:80", true, false},
		{"[64:ff9b::a9fe:a9fe]:80", true, false},
		{"[64:ff9b::a00:5]:80", false, false},
		{"198.18.0.1:80", false, false},
		{"0.1.2.3:80", false, false},
	} {
		if err := (network{allowPrivate: tc.private}).check("tcp", tc.address, nil); (err == nil) != tc.allowed {
			t.Errorf("%s with private=%v: %v", tc.address, tc.private, err)
		}
	}
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	if _, err := Client(false).Get(strings.Replace(server.URL, "127.0.0.1", "localhost", 1)); err == nil {
		t.Error("a hostname reached a private address")
	}
}

func TestSignature(t *testing.T) {
	now := time.Now()
	body := []byte(`{"a":1}`)
	good := Sign("secret", now, body)
	if !Verify("secret", good, body, now) {
		t.Error("a good signature was refused")
	}
	for name, ok := range map[string]bool{
		"other body":   Verify("secret", good, []byte(`{"a":2}`), now),
		"other secret": Verify("other", good, body, now),
		"old":          Verify("secret", good, body, now.Add(6*time.Minute)),
		"empty":        Verify("secret", "", body, now),
	} {
		if ok {
			t.Errorf("accepted: %s", name)
		}
	}
}

func open(t *testing.T, kind, config string) Connector {
	t.Helper()
	c, err := Open(kind, json.RawMessage(config), Options{Identity: "email", AllowPrivateNetworks: true})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestHTTPNeverMistakesAnErrorForNothingFound(t *testing.T) {
	var status int
	var answer, path, body, redirectTo string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		path, body = r.URL.RequestURI(), string(b)
		if redirectTo != "" {
			w.Header().Set("Location", redirectTo)
		}
		w.WriteHeader(status)
		w.Write([]byte(answer))
	}))
	defer server.Close()
	c := open(t, "http", `{"base_url":"`+server.URL+`","find":{"method":"POST","path":"/find?q={{email}}","body":"{\"e\":\"{{email}}\"}"},"items_path":"data.items","id_field":"id"}`)
	call := Call{Subject: Subject{Email: `a"&b@x.test`}}
	for _, tc := range []struct {
		status   int
		answer   string
		count    int
		mustFail bool
	}{
		{200, `{"data":{"items":[{"id":1},{"id":12345678901234567}]}}`, 2, false},
		{200, `{"data":{"items":[]}}`, 0, false},
		{404, ``, 0, false},
		{200, `{"data":{"other":[]}}`, 0, true},
		{200, `{"data":{"items":[{"name":"x"}]}}`, 0, true},
		{200, `<html>`, 0, true},
		{401, `{}`, 0, true},
		{500, ``, 0, true},
		{302, ``, 0, true},
	} {
		status, answer, redirectTo = tc.status, tc.answer, ""
		if tc.status == 302 {
			redirectTo = "/elsewhere"
		}
		n, err := c.Find(context.Background(), call)
		if n != tc.count || (err != nil) != tc.mustFail {
			t.Errorf("%d %s: %d, %v", tc.status, tc.answer, n, err)
		}
	}
	if path != `/find?q=a%22%26b%40x.test` || body != `{"e":"a\"\u0026b@x.test"}` {
		t.Errorf("not escaped: %s %s", path, body)
	}
	if err := c.Stop(context.Background(), call); !errors.Is(err, ErrUnsupported) {
		t.Error(err)
	}
	server.Close()
	if _, err := c.Find(context.Background(), call); err == nil || strings.Contains(err.Error(), "x.test") {
		t.Errorf("the error names the person: %v", err)
	}
}

func TestHTTPUseIsReadFromEachRecord(t *testing.T) {
	var answer string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(answer)) }))
	defer server.Close()
	c := open(t, "http", `{"base_url":"`+server.URL+`","find":{"method":"GET","path":"/"},"items_path":"items","stop_field":"prefs.news","stop_value":"false"}`)
	for text, want := range map[string]int{
		`{"items":[]}`:                         0,
		`{"items":[{"prefs":{"news":false}}]}`: 0,
		`{"items":[{"prefs":{"news":true}},{"prefs":{"news":false}}]}`: 1,
		`{"items":[{"prefs":{}}]}`:                                     -1,
		`{"items":[{"prefs":{"news":null}}]}`:                          -1,
	} {
		answer = text
		n, err := c.InUse(context.Background(), Call{})
		if want < 0 && err == nil || want >= 0 && (err != nil || n != want) {
			t.Errorf("%s: %d, %v", text, n, err)
		}
	}
}

func TestWebhookAnswersMustBeClear(t *testing.T) {
	var answer string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(answer)) }))
	defer server.Close()
	c := open(t, "webhook", `{"url":"`+server.URL+`","secret":"0123456789abcdef"}`)
	for text, want := range map[string]error{`{"status":"pending"}`: ErrPending, `{"status":"unsupported"}`: ErrUnsupported} {
		answer = text
		if _, err := c.Find(context.Background(), Call{}); !errors.Is(err, want) {
			t.Errorf("%s: %v", text, err)
		}
	}
	for _, text := range []string{`{"status":"done"}`, `{"status":"done","count":-1}`, `{}`, `ok`} {
		answer = text
		if _, err := c.Find(context.Background(), Call{}); err == nil {
			t.Errorf("accepted %s", text)
		}
		if _, err := c.InUse(context.Background(), Call{}); err == nil {
			t.Errorf("use: accepted %s", text)
		}
	}
}

func TestBadSettingsAreRefused(t *testing.T) {
	for _, tc := range [][2]string{
		{"postgres", `{"dsn":"postgres://x/y","table":"t","match_column":"email","key_column":"id","action":"drop"}`},
		{"postgres", `{"dsn":"postgres://x/y","table":"t","match_column":"email","key_column":"id","action":"clear","clear_columns":["name"]}`},
		{"postgres", `{"dsn":"postgres://x/y","table":"t","match_column":"email","key_column":"id","action":"clear"}`},
		{"postgres", `{"dsn":"postgres://x/y","table":"t","match_column":"email","key_column":"id","action":"clear","clear_columns":["email"],"mask_columns":["email"]}`},
		{"postgres", `{"dsn":"postgres://x/y","table":"t","match_column":"email","key_column":"id","action":"delete","tabel":"typo"}`},
		{"http", `{"base_url":"file:///etc/passwd","find":{"method":"GET","path":"/"}}`},
		{"http", `{"base_url":"http://x","find":{"method":"GET","path":"/"},"delete":{"method":"DELETE","path":"/{{id}}"}}`},
		{"webhook", `{"url":"http://user:pass@x","secret":"0123456789abcdef"}`},
		{"webhook", `{"url":"http://x","secret":"short"}`},
	} {
		if _, err := Open(tc[0], json.RawMessage(tc[1]), Options{Identity: "email"}); err == nil {
			t.Errorf("accepted %s", tc[1])
		}
	}
}

func TestHostedInstancesOnlyConnectEncrypted(t *testing.T) {
	try := func(kind, config string, private bool) error {
		_, err := Open(kind, json.RawMessage(config), Options{Identity: "email", AllowPrivateNetworks: private})
		return err
	}
	db := func(options string) string {
		return `{"dsn":"postgres://u:p@db.example:5432/shop` + options + `","table":"t","match_column":"email","key_column":"id","action":"delete"}`
	}
	for name, tc := range map[string]struct{ kind, config string }{
		"web api":            {"http", `{"base_url":"http://api.example","find":{"method":"GET","path":"/"}}`},
		"webhook":            {"webhook", `{"url":"http://hook.example","secret":"0123456789abcdef"}`},
		"database, off":      {"postgres", db("?sslmode=disable")},
		"database, optional": {"postgres", db("?sslmode=prefer")},
		"database, unsaid":   {"postgres", db("")},
		"server file":        {"postgres", db("?sslmode=require&passfile=/proc/self/environ")},
	} {
		if try(tc.kind, tc.config, false) == nil {
			t.Errorf("%s: accepted on a hosted instance", name)
		}
		if err := try(tc.kind, tc.config, true); err != nil {
			t.Errorf("%s: refused on the customer's own server: %v", name, err)
		}
	}
	if err := try("postgres", db("?sslmode=require"), false); err != nil {
		t.Error(err)
	}
	if err := try("webhook", `{"url":"https://hook.example","secret":"0123456789abcdef"}`, false); err != nil {
		t.Error(err)
	}
}

// Strangers type the ID in the request form, and it can end up in the address of a delete call.
func TestAnIDCannotChangeWhichAddressIsCalled(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls++; w.Write([]byte("{}")) }))
	defer server.Close()
	raw := `{"base_url":"` + server.URL + `","find":{"method":"GET","path":"/users/{{external_id}}"},"delete":{"method":"DELETE","path":"/users/{{external_id}}"}}`
	c, err := Open("http", json.RawMessage(raw), Options{Identity: "external_id", AllowPrivateNetworks: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"..", ".", "../admins/1", `..\admins`} {
		if _, err := c.Delete(context.Background(), Call{Subject: Subject{ExternalID: id}}); err == nil || calls != 0 {
			t.Errorf("%q reached the tool (%d calls, %v)", id, calls, err)
		}
	}
	if _, err := c.Delete(context.Background(), Call{Subject: Subject{ExternalID: "user..7"}}); err != nil || calls != 2 {
		t.Errorf("an ordinary ID was refused: %v", err)
	}
}
