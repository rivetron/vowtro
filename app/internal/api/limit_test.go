package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCopiesOfTheWebAppCountTogether(t *testing.T) {
	a := start(t, nil)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var copies []*client
	for range 2 {
		server := httptest.NewServer(New(a.core, a.cfg, webFiles, "test", log))
		defer server.Close()
		jar, _ := cookiejar.New(nil)
		copies = append(copies, &client{t: t, base: server.URL, http: &http.Client{Jar: jar, Timeout: 20 * time.Second}})
	}
	try := func(i int) int {
		status, _ := copies[i%2].raw("POST", "/api/v1/login", map[string]any{"email": "nobody@vowtro.test", "password": "wrong password"})
		return status
	}
	// Setting up counted as one of the twenty.
	for i := range 19 {
		if got := try(i); got != 401 {
			t.Fatalf("try %d: %d", i+1, got)
		}
	}
	for i := range 2 {
		if got := try(i); got != 429 {
			t.Fatalf("copy %d lets another try through: %d", i, got)
		}
	}
	if n := a.count(`select count(*) from tries where key_hash::text like '%127.0.0.1%' or name like '%127%'`); n != 0 {
		t.Fatal("an address is readable")
	}
	// A new window starts from nothing.
	a.set(`update tries set resets_at = now() - interval '1 second'`)
	l := newLimiter(2, time.Hour).together(a.core, "x")
	if !l.allow("k") || l.spent("k") || !l.allow("k") || !l.spent("k") || l.allow("k") {
		t.Fatal("counts wrong")
	}
	other := newLimiter(2, time.Hour).together(a.core, "x")
	if !other.spent("k") || other.allow("k") || !other.allow("j") {
		t.Fatal("the other copy does not know")
	}
	// Without the database each copy still counts by itself.
	a.stop()
	a.small.Close()
	alone := newLimiter(1, time.Hour).together(a.core, "y")
	if !alone.allow("k") || alone.allow("k") {
		t.Fatal("no limit while the database is away")
	}
}
