package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rivetron/vowtro/internal/backup"
	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/crypt"
	"github.com/rivetron/vowtro/internal/demo"
)

// postgresPrograms puts pg_dump and pg_restore on the path. Where this machine has none, or older ones than the
// test database, those in its container do the work.
var postgresPrograms = sync.OnceValue(func() error {
	var version int
	if out, err := exec.Command("pg_dump", "--version").Output(); err == nil {
		fmt.Sscanf(string(out), "pg_dump (PostgreSQL) %d", &version)
	}
	if version >= 18 {
		return nil
	}
	u, err := url.Parse(os.Getenv("VOWTRO_TEST_DATABASE_URL"))
	if err != nil {
		return err
	}
	if out, err := exec.Command("docker", "exec", "vowtro-test-db", "pg_dump", "--version").CombinedOutput(); err != nil {
		return fmt.Errorf("no pg_dump: %s", out)
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "vowtro-programs")
	if err != nil {
		return err
	}
	for _, name := range []string{"pg_dump", "pg_restore"} {
		script := fmt.Sprintf("#!/bin/sh\nfor a; do shift; set -- \"$@\" \"$(printf %%s \"$a\" | sed 's/@%s/@127.0.0.1:5432/')\"; done\nHOME=%s exec %s exec -i -e PGPASSWORD vowtro-test-db %s \"$@\"\n", u.Host, os.Getenv("HOME"), docker, name)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			return err
		}
	}
	return os.Setenv("PATH", dir+":"+os.Getenv("PATH"))
})

// owned is the app's core with the login of the database's owner, as the backup container has it.
func (a *app) owned(db *pgxpool.Pool) *core.Core {
	keys, err := core.OpenKeys(a.t.Context(), db, a.cfg.SecretKey)
	must(a.t, err)
	return core.New(db, a.cfg, keys, nil, slog.New(slog.DiscardHandler))
}

func (a *app) runner(db *pgxpool.Pool, set config.Backup) *backup.Runner {
	a.t.Helper()
	r, err := backup.New(a.owned(db), db, db.Config().ConnString(), a.cfg, set, slog.New(slog.DiscardHandler))
	must(a.t, err)
	return r
}

func TestBackupIsTriedSentAndRestored(t *testing.T) {
	if err := postgresPrograms(); err != nil {
		t.Skip(err)
	}
	secret := bytes.Repeat([]byte("k"), 32)
	a := start(t, nil, func(c *config.Config) { c.SecretKey = secret }).connect()
	ctx := t.Context()
	a.admin.ok("POST", "/endpoints", map[string]any{"url": a.toolsU + "/events", "events": []string{"backup.failed"}})

	// A small S3 storage that checks what it is sent.
	var mu sync.Mutex
	bucket, refuse := map[string][]byte{}, false
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sum := sha256.Sum256(body)
		mu.Lock()
		defer mu.Unlock()
		if refuse || r.Method != http.MethodPut || !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=key/") ||
			!strings.Contains(r.Header.Get("Authorization"), "/ap-south-1/s3/aws4_request") || r.Header.Get("X-Amz-Content-Sha256") != hex.EncodeToString(sum[:]) {
			http.Error(w, "<Error><Code>AccessDenied</Code></Error>", http.StatusForbidden)
			return
		}
		bucket[r.URL.Path] = body
	}))
	defer storage.Close()

	dir := t.TempDir()
	set := config.Backup{Folder: dir, Passphrase: "the key as text", Keep: 30, JournalEvery: time.Minute, Try: true, URL: storage.URL + "/safe/vowtro", Region: "ap-south-1", Key: "key", Secret: "s"}
	r := a.runner(a.db, set)

	refuse = true
	if b := r.Make(ctx); !strings.Contains(b.Error, "status 403, AccessDenied") || b.Away || b.Success != nil {
		t.Fatalf("%+v", b)
	}
	eventually(t, "word about it", func() bool { return strings.Contains(strings.Join(a.tools.Events(), ""), "backup.failed") })
	refuse = false
	old := filepath.Join(dir, "vowtro-daily-20200101T000000Z.dump.enc")
	byHand := filepath.Join(dir, "vowtro-20200101T000000Z.dump.enc")
	for _, f := range []string{old, byHand} {
		must(t, os.WriteFile(f, []byte("x"), 0o600))
	}
	time.Sleep(time.Second) // names have seconds in them
	b := r.Make(ctx)
	if b.Error != "" || !b.Away || b.Tried == nil || *b.Tried == 0 || b.Success == nil {
		t.Fatalf("%+v", b)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "vowtro-daily-2*.enc"))
	if _, err := os.Stat(old); err != nil || len(files) != 3 {
		t.Fatalf("the last three were not kept: %v", files)
	}
	time.Sleep(time.Second)
	if b := r.Make(ctx); b.Error != "" {
		t.Fatal(b.Error)
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("an old backup was not removed")
	}
	if _, err := os.Stat(byHand); err != nil {
		t.Fatal("a backup made by hand was removed")
	}
	if n := a.count(`select count(*) from pg_database where datname like 'vowtro_trial_%' and datname = 'vowtro_trial_' || lower($1)`, a.core.Install()); n != 0 {
		t.Fatal("the database of the trial is still there")
	}
	// One that could not be sent is sent later, even when nothing else happened.
	refuse = true
	if err := r.Journal(ctx); err == nil {
		t.Fatal("nobody hears that the journal was refused")
	}
	refuse = false
	must(t, r.Journal(ctx))
	mu.Lock()
	if len(bucket) != 3 || bucket["/safe/vowtro/vowtro.journal"] == nil {
		t.Fatalf("%d files in the bucket", len(bucket))
	}
	mu.Unlock()

	// What happens now is only in the journal.
	a.admin.ok("POST", "/consents", map[string]any{"subject": map[string]any{"email": "neha@example.com"}, "purposes": []string{"marketing"}, "notice_version": "1"})
	before := a.request(a.open("access", "ravi@example.com", nil))
	time.Sleep(time.Second)
	b = r.Make(ctx)
	if b.Error != "" {
		t.Fatal(b.Error)
	}
	files, _ = filepath.Glob(filepath.Join(dir, "vowtro-daily-2*.enc"))
	slices.Sort(files)
	latest := files[len(files)-1]
	id := a.open("erasure", "asha@example.com", nil)
	a.deleteFromShop(id)
	a.admin.ok("POST", "/requests/"+before.ID+"/finish", map[string]any{"outcome": "They changed their mind", "answered": true})
	a.set(`update consents set withdrawn_at = now()`)
	must(t, r.Journal(ctx))
	journal, err := os.ReadFile(filepath.Join(dir, backup.JournalFile))
	must(t, err)
	for _, private := range []string{"asha", "ravi", "example.com"} {
		j, err := a.owned(a.db).OpenJournal(journal)
		must(t, err)
		if strings.Contains(fmt.Sprintf("%+v", j), private) || bytes.Contains(journal, []byte(private)) {
			t.Fatalf("the journal says %s", private)
		}
	}

	// Another server, restored the way restore.sh does it.
	restored, restoredURL := newDatabase(t)
	plain, err := exec.Command("openssl", "enc", "-d", "-aes-256-cbc", "-pbkdf2", "-iter", "600000", "-pass", "pass:the key as text", "-in", latest).Output()
	must(t, err)
	cmd := exec.Command("pg_restore", "--no-owner", "--no-privileges", "--exit-on-error", "-d", restoredURL)
	cmd.Stdin = bytes.NewReader(plain)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	c, other := a.owned(restored), a.runner(restored, set)
	// The journal survives a container that starts too early, and says what is wrong.
	if err := other.Journal(ctx); err == nil || !strings.Contains(err.Error(), "without it") {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(filepath.Join(dir, backup.JournalFile)); !bytes.Equal(now, journal) {
		t.Fatal("the journal was overwritten")
	}
	last, err := c.LastBackup(ctx)
	must(t, err)
	if !strings.Contains(last.Error, "Apply the journal") {
		t.Fatal(last)
	}
	j, err := c.OpenJournal(journal)
	must(t, err)
	done, err := c.ApplyJournal(ctx, j)
	must(t, err)
	if done.Deleted == 0 || done.Withdrawn != 1 || len(done.Missing) != 1 || done.Missing[0].ID != id || len(done.Reopened) != 1 || done.Reopened[0].ID != before.ID || done.Lost == 0 {
		t.Fatalf("%+v", done)
	}
	if s := done.Say(); !strings.Contains(s, done.Missing[0].Ref+"  erasure, received ") {
		t.Fatal(s)
	}
	if _, err := c.ApplyJournal(ctx, j); err == nil || !strings.Contains(err.Error(), "nothing is missing") {
		t.Fatal(err)
	}
	var next string
	must(t, restored.QueryRow(ctx, `select 'VTO-' || lpad(nextval('request_ref_seq')::text, 5, '0')`).Scan(&next))
	if next <= done.Missing[0].Ref {
		t.Fatalf("%s would be given out twice", next)
	}
	if v, err := c.VerifyEvidence(ctx); err != nil || !v.OK {
		t.Fatal(v, err)
	}
	must(t, other.Journal(ctx))

	// The restored server knows whom to look for: the shop's own backup brings her back, and Vowtro notices.
	a.stop()
	workCtx, stop := context.WithCancel(ctx)
	defer stop()
	must(t, demo.ResetShop(ctx, a.shop))
	go c.Work(workCtx)
	must(t, c.ReportRestore(ctx, core.Actor{Name: "Mira Admin"}, a.sys["Shop database"]))
	eventually(t, "the deleted person to be noticed", func() bool {
		var n int
		must(t, restored.QueryRow(ctx, `select count(*) from evidence where type = 'data.returned'`).Scan(&n))
		return n == 1
	})

	// A journal of someone else is refused.
	keys, err := crypt.New(bytes.Repeat([]byte("z"), 32))
	must(t, err)
	if _, err := core.New(restored, a.cfg, keys, nil, slog.New(slog.DiscardHandler)).OpenJournal(journal); err == nil {
		t.Fatal("opened with another key")
	}
}
