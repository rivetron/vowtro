package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
)

// lookOnly gives the shop a login that may only read, and leaves deleting to the team.
func (a *app) lookOnly() {
	a.t.Helper()
	ctx := a.t.Context()
	u, err := url.Parse(a.shopU)
	must(a.t, err)
	role := strings.TrimPrefix(u.Path, "/") + "_reader"
	_, err = a.shop.Exec(ctx, "create role "+role+" login password 'reads'; grant select on all tables in schema public to "+role)
	must(a.t, err)
	a.t.Cleanup(func() { a.shop.Exec(context.Background(), "drop owned by "+role+"; drop role "+role) })
	u.User = url.UserPassword(role, "reads")
	in := a.tools.Systems(a.toolsU, u.String())[0]
	in["allow_delete"] = false
	delete(in["config"].(map[string]any), "stop_column")
	delete(in["config"].(map[string]any), "stop_value")
	delete(in["config"].(map[string]any), "start_value")
	a.admin.ok("PUT", "/systems/"+a.sys["Shop database"], in)
	if s := a.admin.ok("POST", "/systems/"+a.sys["Shop database"]+"/test", nil); s["health"] != "ok" {
		a.t.Fatal(s)
	}
}

func TestVowtroChecksWhatTheTeamDeletes(t *testing.T) {
	a := start(t, nil).connect()
	a.lookOnly()
	id := a.open("erasure", "asha@example.com", nil)
	a.approveAll(id)
	step := func() core.Task { return find(a.request(id), "Shop database", "delete", 1) }
	eventually(t, "the step for the team", func() bool { return step().Status == "needs_person" })
	if s := step(); !strings.Contains(s.Detail, "delete the rows in customers") || !strings.Contains(s.Detail, "orders") {
		t.Fatal(s.Detail)
	}
	confirm := "/tasks/" + step().ID + "/confirm"
	key := a.keyed("steps:confirm")
	a.admin.refused(409, "still has 1 record", "POST", confirm, map[string]any{"note": "Removed by hand"})
	key.refused(409, "still has 1 record", "POST", confirm, map[string]any{})
	if s := step(); s.Status != "needs_person" {
		t.Fatalf("%+v", s)
	}

	_, err := a.shop.Exec(t.Context(), `update orders set customer_id = null, delivery_address = null where customer_id = (select id from customers where email = 'asha@example.com');
		delete from customers where email = 'asha@example.com'`)
	must(t, err)
	_, err = a.shop.Exec(t.Context(), `alter table customers rename to away`)
	must(t, err)
	key.refused(409, "cannot reach Shop database", "POST", confirm, map[string]any{})
	_, err = a.shop.Exec(t.Context(), `alter table away rename to customers`)
	must(t, err)
	key.ok("POST", confirm, map[string]any{})
	if s := step(); s.Status != "done" {
		t.Fatalf("%+v", s)
	}
	if n := a.count(`select count(*) from evidence where request_id = $1 and summary like 'Shop database: API key % confirmed the delete, then checked: nothing left'`, id); n != 1 {
		t.Fatal("the evidence does not say that Vowtro looked")
	}
	if n := a.count(`select count(*) from suppressions where request_id = $1 and system_id = $2`, id, a.sys["Shop database"]); n != 1 {
		t.Fatal("a restored backup would not be noticed")
	}
	a.byHand(id)
	// The shop is looked at again after each delay, like any system that Vowtro deletes from.
	d := a.waitStatus(id, "completed")
	if r := find(d, "Shop database", "recheck", 1); r.Status != "done" || r.Found == nil || *r.Found != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestAnApprovedDeletionCanBeCancelledWhileItWaits(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.DeleteDelay = time.Hour }).connect()
	id := a.open("erasure", "asha@example.com", nil)
	a.admin.refused(409, "no deletion to cancel", "POST", "/requests/"+id+"/approve/cancel", nil)
	a.approveAll(id)
	d := a.request(id)
	if task := find(d, "Shop database", "delete", 1); d.Status != "deleting" || task.Status != "pending" || time.Until(task.RunAt) < 55*time.Minute {
		t.Fatalf("%s %+v", d.Status, task)
	}
	if d.WaitsUntil == nil || d.CancelSeconds != 3600 {
		t.Fatalf("%v %d", d.WaitsUntil, d.CancelSeconds)
	}
	a.signedIn("viewer").refused(403, "", "POST", "/requests/"+id+"/approve/cancel", nil)
	a.admin.ok("POST", "/requests/"+id+"/approve/cancel", nil)
	d = a.request(id)
	if d.Status != "awaiting_approval" || find(d, "Shop database", "delete", 1).ID != "" || len(d.Proposal) != 4 {
		t.Fatalf("%s %+v", d.Status, d.Proposal)
	}
	a.admin.refused(409, "no deletion to cancel", "POST", "/requests/"+id+"/approve/cancel", nil)

	// The jobs of the cancelled decision find nothing to do, even if they run.
	a.sql(`update jobs set run_at = now() where kind = 'task' and status = 'queued'`)
	eventually(t, "the old jobs", func() bool {
		return a.count(`select count(*) from jobs where kind = 'task' and status = 'queued'`) == 0
	})
	if n := a.count(`select count(*) from jobs where status = 'failed'`); n != 0 {
		t.Fatalf("%d jobs failed", n)
	}
	var left int
	must(t, a.shop.QueryRow(t.Context(), `select count(*) from customers where email = 'asha@example.com'`).Scan(&left))
	if left != 1 {
		t.Fatal("a cancelled deletion was carried out")
	}

	// Decided again, and too late to cancel once one system has started.
	a.approveAll(id)
	a.sql(`update jobs set run_at = now() where kind = 'task' and status = 'queued' and payload->>'task_id' = $1`, find(a.request(id), "Shop database", "delete", 1).ID)
	eventually(t, "the first deletion", func() bool { return find(a.request(id), "Shop database", "delete", 1).Status == "done" })
	a.admin.refused(409, "already started", "POST", "/requests/"+id+"/approve/cancel", nil)
	if s := find(a.request(id), "Email tool", "delete", 1); s.Status != "pending" {
		t.Fatalf("a refused cancel left its mark: %+v", s)
	}
	for _, kind := range []string{"deletion.approved", "deletion.cancelled"} {
		if a.count(`select count(*) from evidence where request_id = $1 and type = $2`, id, kind) == 0 {
			t.Errorf("no evidence of %s", kind)
		}
	}
	if v, err := a.core.VerifyEvidence(t.Context()); err != nil || !v.OK {
		t.Fatal(v, err)
	}
}

// One system that hangs must not keep the others from being checked, and the team hears about it once.
func TestSystemsAreCheckedSideBySide(t *testing.T) {
	a := start(t, nil).connect()
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		<-release
		w.WriteHeader(500)
	}))
	defer slow.Close()
	for _, name := range []string{"Slow one", "Slow two", "Slow three"} {
		a.admin.ok("POST", "/systems", map[string]any{"name": name, "kind": "webhook", "identity": "email", "config": map[string]any{"url": slow.URL, "secret": "a secret of its own"}})
	}
	health := func(name string) string {
		for _, s := range a.admin.list("/systems") {
			if s["name"] == name {
				return s["health"].(string)
			}
		}
		return ""
	}
	again := func() { a.sql(`update schedules set next_run_at = now() where kind = 'check_systems'`) }
	a.sql(`update systems set health = 'unknown', checked_at = null`)
	again()
	eventually(t, "the others", func() bool { return health("Shop database") == "ok" && health("Email tool") == "ok" })
	if health("Slow one") != "unknown" {
		t.Fatal("the slow ones were not slow")
	}
	close(release)
	eventually(t, "the slow ones", func() bool { return health("Slow three") == "failing" && health("Slow one") == "failing" })
	told := func(kind string) int {
		return a.count(`select count(*) from evidence where type = $1 and summary like 'Support desk%'`, kind)
	}
	a.tools.BreakSupport(true)
	again()
	eventually(t, "word of the broken one", func() bool { return told("system.failing") == 1 })
	checked := a.count(`select count(*) from jobs where kind = 'check_systems' and status = 'done'`)
	again()
	eventually(t, "another round", func() bool {
		return a.count(`select count(*) from jobs where kind = 'check_systems' and status = 'done'`) > checked
	})
	if told("system.failing") != 1 {
		t.Fatal("told twice")
	}
	a.tools.BreakSupport(false)
	again()
	eventually(t, "word that it works", func() bool { return told("system.working") == 1 })
}

func TestAStoppedWorkerIsNoticed(t *testing.T) {
	a := start(t, nil)
	see := func() (int, string) {
		res, err := http.Get(a.url + "/workz")
		must(t, err)
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	eventually(t, "a working worker", func() bool { code, _ := see(); return code == 200 })
	// A job whose worker never came back, and one that nobody may take yet.
	a.sql(`insert into jobs (kind, run_at, locked_until) values ('cleanup', now() - interval '20 minutes', now() + interval '1 minute')`)
	if code, _ := see(); code != 200 {
		t.Fatal("a job that is being done counts as waiting")
	}
	a.sql(`update jobs set status = 'failed' where locked_until > now()`)
	a.sql(`update schedules set next_run_at = now() + interval '1 day'`)
	a.sql(`insert into schedules (kind, next_run_at) values ('nobody', now() - interval '12 minutes')`)
	if code, text := see(); code != 503 || !strings.Contains(text, "is the worker running") {
		t.Fatal(code, text)
	}
	if o := a.admin.ok("GET", "/overview", nil); o["work_waits_minutes"] != 12.0 {
		t.Fatal(o["work_waits_minutes"])
	}
}

func TestTheSecretKeyCanChange(t *testing.T) {
	a := start(t, nil, func(c *config.Config) { c.SMTPAddr, c.SMTPFrom = "127.0.0.1:1", "vowtro@example.com" }).connect()
	ctx := t.Context()
	from, to := bytes.Repeat([]byte("k"), 32), bytes.Repeat([]byte("n"), 32)
	id := a.open("erasure", "asha@example.com", map[string]any{"message": "Please forget me"})
	a.waitStatus(id, "awaiting_approval")
	a.stop()
	install := a.admin.ok("GET", "/plan", nil)["install"]
	matchKey := a.admin.ok("GET", "/systems/"+a.sys["Email tool"]+"/match-key", nil)["match_key"]

	// One of each, sealed with the old key.
	old, err := core.OpenKeys(ctx, a.db, from)
	must(t, err)
	a.sql(`update users set totp_enc = null`)
	a.sql(`insert into settings (key, value) values ('whatsapp', jsonb_build_object('phone_id', '1', 'secret', encode($1, 'base64')))`, old.Seal("whatsapp", []byte(`{"token":"t"}`)))
	a.sql(`insert into settings (key, value) values ('sso', jsonb_build_object('secret_enc', encode($1, 'base64')))`, old.Seal("sso", []byte("provider secret")))
	a.sql(`insert into jobs (kind, payload, run_at) values ('mail', jsonb_build_object('sealed', encode($1, 'base64')), now() + interval '1 hour')`, old.Seal("mail", []byte(`{"to":"x"}`)))

	if err := core.ChangeKey(ctx, a.db, to, to); err == nil {
		t.Fatal("a wrong old key was taken")
	}
	must(t, core.ChangeKey(ctx, a.db, from, to))
	if _, err := core.OpenKeys(ctx, a.db, from); err == nil {
		t.Fatal("the old key still opens it")
	}
	keys, err := core.OpenKeys(ctx, a.db, to)
	must(t, err)
	for query, want := range map[string][2]string{
		`select decode(value->>'secret_enc', 'base64') from settings where key = 'sso'`:                   {"sso", "provider secret"},
		`select decode(value->>'secret', 'base64') from settings where key = 'whatsapp'`:                  {"whatsapp", `{"token":"t"}`},
		`select decode(payload->>'sealed', 'base64') from jobs where kind = 'mail' and status = 'queued'`: {"mail", `{"to":"x"}`},
		`select message_enc from requests where message_enc is not null`:                                  {"message", "Please forget me"},
	} {
		var sealed []byte
		must(t, a.db.QueryRow(ctx, query).Scan(&sealed))
		if plain, err := keys.Open(want[0], sealed); err != nil || string(plain) != want[1] {
			t.Errorf("%s: %q %v", query, plain, err)
		}
	}
	if n := a.count(`select count(*) from sessions`); n != 0 {
		t.Error("someone is still signed in")
	}

	// The same company, on the new key: its connections, licence, people and evidence are all still there.
	b := a.restart(keys)
	b.admin.ok("POST", "/login", map[string]any{"email": "admin@vowtro.test", "password": "a long password"})
	if v, err := b.core.VerifyEvidence(ctx); err != nil || !v.OK || v.Entries < 5 {
		t.Fatal(v, err)
	}
	if got := b.admin.ok("GET", "/plan", nil)["install"]; got != install {
		t.Errorf("installation %v became %v", install, got)
	}
	if got := b.admin.ok("GET", "/systems/"+a.sys["Email tool"]+"/match-key", nil)["match_key"]; got != matchKey {
		t.Error("the match key changed")
	}
	if s := b.admin.ok("POST", "/systems/"+a.sys["Shop database"]+"/test", nil); s["health"] != "ok" {
		t.Error(s)
	}
	// A second change keeps both older keys.
	third := bytes.Repeat([]byte("z"), 32)
	must(t, core.ChangeKey(ctx, a.db, to, third))
	last, err := core.OpenKeys(ctx, a.db, third)
	must(t, err)
	c := a.restart(last)
	if v, err := c.core.VerifyEvidence(ctx); err != nil || !v.OK {
		t.Fatal(v, err)
	}
	// Whoever has the old key cannot write an entry that looks new.
	var newest core.Evidence
	must(t, a.db.QueryRow(ctx, `select seq, at, actor, type, summary, data, prev_hash from evidence order by seq desc limit 1`).
		Scan(&newest.Seq, &newest.At, &newest.Actor, &newest.Type, &newest.Summary, &newest.Data, &newest.PrevHash))
	newest.Summary = "Nothing happened"
	a.sql(`alter table evidence disable trigger all`)
	a.sql(`update evidence set summary = $1, hash = $2 where seq = $3`, newest.Summary, old.EvidenceHash(newest.Seq, newest.Content()), newest.Seq)
	if v, err := c.core.VerifyEvidence(ctx); err != nil || v.OK || v.BrokenAt != newest.Seq {
		t.Error("a forged entry was not noticed", v, err)
	}
}
