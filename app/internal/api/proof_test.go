package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/crypt"
	"github.com/rivetron/vowtro/internal/demo"
)

func (a *app) set(sql string, args ...any) {
	a.t.Helper()
	_, err := a.db.Exec(context.Background(), sql, args...)
	must(a.t, err)
}

func TestOutsideTimestampsGiveChangesAway(t *testing.T) {
	a := start(t, nil)
	service, err := demo.NewTimeService()
	must(t, err)
	server := httptest.NewServer(service)
	defer server.Close()
	choose := func(url string) map[string]any { return map[string]any{"url": url} }
	a.admin.refused(409, "choose a timestamp service", "POST", "/evidence/stamps", nil)
	for says, lie := range map[string]func(){
		"about something else": func() { service.Other = true },
		"ten minutes apart":    func() { service.Late = -time.Hour },
		"status 503":           func() { service.Off = true },
	} {
		lie()
		a.admin.refused(400, says, "PUT", "/evidence/stamps/service", choose(server.URL))
		service.Other, service.Late, service.Off = false, 0, false
	}
	a.signedIn("approver").refused(403, "", "PUT", "/evidence/stamps/service", choose(server.URL))
	a.admin.ok("PUT", "/evidence/stamps/service", choose(server.URL))
	last := func() map[string]any {
		return a.admin.ok("GET", "/evidence/stamps", nil)["stamps"].([]any)[0].(map[string]any)
	}
	s := last()
	if s["signer"] != "Demo time service" || s["trusted"] != false {
		t.Fatal(s)
	}
	if v := a.admin.ok("GET", "/evidence/verify", nil); v["ok"] != true || v["stamped"] != s["seq"] {
		t.Fatal(v)
	}

	// Anyone can check it without Vowtro.
	dir, file := t.TempDir(), func(name string, b []byte) string {
		path := filepath.Join(t.TempDir(), name)
		must(t, os.WriteFile(path, b, 0o600))
		return path
	}
	_, token := a.admin.raw("GET", fmt.Sprintf("/api/v1/evidence/stamps/%v/token", s["seq"]), nil)
	if tool, err := exec.LookPath("openssl"); err == nil {
		check := func(hash string) (string, error) {
			c := exec.Command(tool, "ts", "-verify", "-data", file("hash", []byte(hash)), "-in", file("token", token), "-token_in", "-CAfile", file("root", service.Root))
			c.Dir = dir
			out, err := c.CombinedOutput()
			return string(out), err
		}
		if out, err := check(s["hash"].(string)); err != nil || !strings.Contains(out, "Verification: OK") {
			t.Fatalf("%s %v", out, err)
		}
		if out, err := check("another"); err == nil {
			t.Fatalf("openssl accepts another hash: %s", out)
		}
	}
	for _, id := range []string{"999999", "x"} {
		if status, _ := a.admin.raw("GET", "/api/v1/evidence/stamps/"+id+"/token", nil); status != 404 {
			t.Fatalf("token %s: %d", id, status)
		}
	}
	if status, _ := a.client().raw("GET", fmt.Sprintf("/api/v1/evidence/stamps/%v/token", s["seq"]), nil); status != 401 {
		t.Fatalf("a stranger gets %d", status)
	}

	// A service that stops working is said out loud, and works again without help.
	a.open("access", "asha@example.com", nil)
	service.Off = true
	a.admin.refused(502, "status 503", "POST", "/evidence/stamps", nil)
	if e := a.admin.ok("GET", "/evidence/stamps", nil)["service"].(map[string]any)["error"]; e != "it answered with status 503" {
		t.Fatal(e)
	}
	service.Off = false
	a.admin.ok("POST", "/evidence/stamps", nil)
	if e := a.admin.ok("GET", "/evidence/stamps", nil)["service"].(map[string]any)["error"]; e != "" {
		t.Fatal(e)
	}
	// The app's own login cannot take a stamp back.
	if _, err := a.small.Exec(t.Context(), `delete from evidence_stamps`); err == nil {
		t.Fatal("the app can delete timestamps")
	}

	// Whoever owns the database and removes the newest entries leaves a chain without a gap. The timestamp still knows.
	a.stop()
	seq := last()["seq"]
	a.set(`alter table evidence disable trigger all`)
	a.set(`delete from evidence where seq >= $1`, seq)
	if v := a.admin.ok("GET", "/evidence/verify", nil); v["ok"] != false || v["broken_at"] != nil || !strings.Contains(v["stamp_problem"].(string), "is gone now") {
		t.Fatal(v)
	}
	// Even someone with the server's key cannot write another past.
	a.admin.ok("PUT", "/purposes", map[string]any{"key": "other", "name": "Another past"})
	for a.count(`select count(*) from evidence where seq = $1`, seq) == 0 {
		a.admin.ok("PUT", "/purposes", map[string]any{"key": "other", "name": "Another past"})
	}
	if v := a.admin.ok("GET", "/evidence/verify", nil); v["ok"] != false || !strings.Contains(v["stamp_problem"].(string), "is not the one") {
		t.Fatal(v)
	}
}

func TestEvidenceLeavesTheServer(t *testing.T) {
	a := start(t, nil)
	in := map[string]any{"url": a.toolsU + "/events", "events": []string{"evidence.added"}}
	a.admin.ok("POST", "/endpoints", in)

	// The log, on a second server.
	var mu sync.Mutex
	var log bytes.Buffer
	cfg := a.cfg
	cfg.EvidenceLog = true
	keys, err := crypt.New(bytes.Repeat([]byte("k"), 32))
	must(t, err)
	second := core.New(a.small, cfg, keys, nil, slog.New(slog.NewJSONHandler(writer(func(b []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return log.Write(b)
	}), nil)))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go second.Work(ctx)
	eventually(t, "the log to start", func() bool { return a.count(`select count(*) from settings where key = 'evidence_logged'`) == 1 })

	id := a.open("access", "asha@example.com", nil)
	var seq int
	must(t, a.db.QueryRow(t.Context(), `select min(seq) from evidence where request_id = $1`, id).Scan(&seq))
	eventually(t, "the entry in the log and at the webhook", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.Contains(log.String(), fmt.Sprintf(`"entry":{"seq":%d,`, seq)) && strings.Contains(strings.Join(a.tools.Events(), ""), fmt.Sprintf(`"seq":%d,`, seq))
	})
	mu.Lock()
	defer mu.Unlock()
	for _, line := range strings.Split(strings.TrimSpace(log.String()), "\n") {
		if !json.Valid([]byte(line)) || strings.Contains(line, "asha@example.com") {
			t.Fatal(line)
		}
	}
	// Sending is not an entry itself, or it would never end.
	before := a.count(`select count(*) from evidence`)
	time.Sleep(300 * time.Millisecond)
	if after := a.count(`select count(*) from evidence`); after != before {
		t.Fatalf("%d entries became %d by themselves", before, after)
	}
}

type writer func([]byte) (int, error)

func (w writer) Write(b []byte) (int, error) { return w(b) }

func TestAddressesTakeTheirSecretsFromFiles(t *testing.T) {
	dir := t.TempDir()
	a := start(t, nil, func(c *config.Config) { c.SecretsDir = dir })
	must(t, os.WriteFile(filepath.Join(dir, "shop"), []byte(strings.TrimPrefix(a.shopU, "postgres://")+"\n"), 0o600))
	shop := a.tools.Systems(a.toolsU, a.shopU)[0]
	delete(shop, "purposes")
	cfg := shop["config"].(map[string]any)
	before, rest, _ := strings.Cut(strings.TrimPrefix(a.shopU, "postgres://"), "@")
	user, password, _ := strings.Cut(before, ":")
	must(t, os.WriteFile(filepath.Join(dir, "shop"), []byte("wrong"), 0o600))
	cfg["dsn"] = "postgres://" + user + ":$(shop)@" + rest
	id := a.admin.ok("POST", "/systems", shop)["id"].(string)
	if s := a.admin.ok("POST", "/systems/"+id+"/test", nil); s["health"] != "failing" {
		t.Fatal("the password in the file is not used", s)
	}
	// A new password in the file is used at once.
	must(t, os.WriteFile(filepath.Join(dir, "shop"), []byte(password+"\n"), 0o600))
	if s := a.admin.ok("POST", "/systems/"+id+"/test", nil); s["health"] != "ok" {
		t.Fatal(s)
	}
	must(t, os.Remove(filepath.Join(dir, "shop")))
	if s := a.admin.ok("POST", "/systems/"+id+"/test", nil); !strings.Contains(s["health_error"].(string), "no secret called shop") {
		t.Fatal(s)
	}
}

func TestLookingInsideIsAChoice(t *testing.T) {
	a := start(t, nil).connect()
	a.exec(`create table diary (id serial primary key, customer_id int references customers, line1 text, line2 text)`)
	a.exec(`insert into diary (customer_id, line1, line2) select id, 'Ring 98765 43210 after ' || n, 'Rainy' from customers, generate_series(1, 4) n`)
	path := "/systems/" + a.sys["Shop database"]
	scanned := func() {
		a.admin.ok("POST", "/suggestions/scan", nil)
		eventually(t, "the scan", func() bool {
			return a.count(`select count(*) from jobs where kind in ('suggest', 'look_inside') and status in ('queued', 'running') and run_at <= now()`) == 0
		})
	}
	find := func() (out map[string]any) {
		for _, s := range a.admin.list("/suggestions") {
			if s["field"] == "diary.line1" {
				out = s
			}
		}
		return out
	}
	scanned()
	if s := find(); s != nil {
		t.Fatal("Vowtro looked at rows without being asked", s)
	}
	desk := a.tools.Systems(a.toolsU, a.shopU)[2]
	desk["look_inside"] = true
	a.admin.refused(400, "cannot look at the rows", "PUT", "/systems/"+a.sys["Support desk"], desk)
	shop := a.tools.Systems(a.toolsU, a.shopU)[0]
	shop["look_inside"] = true
	a.admin.ok("PUT", path, shop)
	eventually(t, "the suggestion", func() bool { return find() != nil })
	n := 4 * a.countShop(`select count(*) from customers`)
	if s := find(); s["reason"] != fmt.Sprintf("holds text with phone numbers in it, in %d of %d rows", n, n) || s["link_column"] != "customer_id" {
		t.Fatal(s)
	}
	// Nothing that was in the rows is kept anywhere.
	if n := a.count(`select count(*) from map_suggestions s where s::text like '%98765%'`); n != 0 {
		t.Fatal("a value was kept")
	}
	a.admin.ok("PUT", path, a.tools.Systems(a.toolsU, a.shopU)[0])
	if n := a.count(`select count(*) from evidence where type in ('content.on', 'content.off')`); n != 2 {
		t.Fatalf("%d entries", n)
	}
}

func (a *app) countShop(sql string) (n int) {
	a.t.Helper()
	must(a.t, a.shop.QueryRow(context.Background(), sql).Scan(&n))
	return n
}

func TestBackupsOfASystemAreRemembered(t *testing.T) {
	a := start(t, nil).connect()
	path := "/systems/" + a.sys["Shop database"]
	shop := a.tools.Systems(a.toolsU, a.shopU)[0]
	for _, wrong := range []int{0, 3651} {
		shop["backup_days"] = wrong
		a.admin.refused(400, "1 to 3650", "PUT", path, shop)
	}
	shop["backup_days"] = 30
	a.admin.ok("PUT", path, shop)
	id := a.open("erasure", "asha@example.com", nil)
	d := a.deleteFromShop(id)
	date := time.Now().UTC().AddDate(0, 0, 31).Format("2 January 2006")
	if s := find(d, "Shop database", "delete", 1).Detail; !strings.HasSuffix(s, "Its own backups no longer hold them from "+date+".") {
		t.Fatal(s)
	}
	eventually(t, "the step by hand", func() bool { return find(a.request(id), "Accounts", "delete", 1).Status == "needs_person" })
	a.byHand(id)
	eventually(t, "the look after the backups are gone", func() bool {
		return a.count(`select count(*) from tasks t join systems s on s.id = t.system_id where t.request_id = $1 and s.name = 'Shop database' and t.action = 'recheck'
			and t.run_at between now() + interval '30 days 23 hours' and now() + interval '31 days'`, id) == 1
	})
	// A year of backups is not worth keeping someone's details for a year.
	shop["backup_days"] = 365
	a.admin.ok("PUT", path, shop)
	other := a.open("erasure", "neha@example.com", nil)
	a.deleteFromShop(other)
	eventually(t, "the step by hand", func() bool { return find(a.request(other), "Accounts", "delete", 1).Status == "needs_person" })
	a.byHand(other)
	eventually(t, "the usual checks", func() bool {
		return a.count(`select count(*) from tasks where request_id = $1 and action = 'recheck'`, other) > 0
	})
	if n := a.count(`select count(*) from tasks where request_id = $1 and run_at > now() + interval '1 day'`, other); n != 0 {
		t.Fatalf("%d checks are a year away", n)
	}
}
