package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type seriesCase struct {
	// fill writes two series of 42, one of 421 and one of 7.
	fill     func(ctx context.Context, l ledger, start time.Time) error
	want     int
	noDelete bool
}

// visits is new for every run, because some stores cannot forget the last one.
var visits = "vt_visits_" + strings.TrimPrefix(anew(), "masked-")[:8]

func lines(start time.Time) string {
	out := ""
	for i, x := range [][2]string{{"42", "web"}, {"42", "app"}, {"421", "web"}, {"7", "web"}} {
		out += fmt.Sprintf("%s,customer_id=%s,place=%s seconds=%d,note=\"of %s\" %d\n", visits, x[0], x[1], i, x[0], start.UnixNano())
	}
	return out
}

func otlp(start time.Time) []byte {
	var points []any
	for i, x := range [][2]string{{"42", "web"}, {"42", "app"}, {"421", "web"}, {"7", "web"}} {
		points = append(points, map[string]any{"asDouble": i, "timeUnixNano": fmt.Sprint(start.UnixNano()), "attributes": []any{
			map[string]any{"key": "customer_id", "value": map[string]string{"stringValue": x[0]}}, map[string]any{"key": "place", "value": map[string]string{"stringValue": x[1]}}}})
	}
	b, _ := json.Marshal(map[string]any{"resourceMetrics": []any{map[string]any{"scopeMetrics": []any{map[string]any{"metrics": []any{
		map[string]any{"name": visits, "gauge": map[string]any{"dataPoints": points}}}}}}}})
	return b
}

var seriesCases = map[string]seriesCase{
	// Every field is a series of its own there.
	"influxdb": {want: 4, fill: func(ctx context.Context, l ledger, start time.Time) error {
		d := l.(*influx)
		_, _, err := d.raw(ctx, http.MethodPost, "/api/v2/write?org="+d.org+"&bucket="+d.bucket, "text/plain", []byte(lines(start)))
		return err
	}},
	"influxdb3": {want: 2, noDelete: true, fill: func(ctx context.Context, l ledger, start time.Time) error {
		_, _, err := l.(*sqlLedger).raw(ctx, http.MethodPost, "/api/v3/write_lp?db=shop", "text/plain", []byte(lines(start)))
		return err
	}},
	"cnosdb": {want: 2, fill: func(ctx context.Context, l ledger, start time.Time) error {
		_, _, err := l.(*sqlLedger).raw(ctx, http.MethodPost, "/api/v1/write?db=public", "text/plain", []byte(lines(start)))
		return err
	}},
	"victoriametrics": {want: 2, fill: func(ctx context.Context, l ledger, start time.Time) error {
		out := ""
		for _, x := range [][2]string{{"42", "web"}, {"42", "app"}, {"421", "web"}, {"7", "web"}} {
			out += fmt.Sprintf("%s{customer_id=%q,place=%q} 3 %d\n", visits, x[0], x[1], start.UnixMilli())
		}
		_, _, err := l.(*metrics).raw(ctx, http.MethodPost, "/api/v1/import/prometheus", "text/plain", []byte(out))
		return err
	}},
	"prometheus": {want: 2, fill: func(ctx context.Context, l ledger, start time.Time) error {
		_, _, err := l.(*metrics).raw(ctx, http.MethodPost, "/api/v1/otlp/v1/metrics", "application/json", otlp(start))
		return err
	}},
	"tdengine": {want: 2, fill: func(ctx context.Context, l ledger, _ time.Time) error {
		d := l.(*sqlLedger)
		for _, q := range []string{"create table " + visits + " (ts timestamp, seconds int) tags (customer_id nchar(30), place nchar(20))",
			strings.NewReplacer("STABLE", visits).Replace("insert into a42_STABLE using STABLE tags ('42', 'web') values (now, 1) b42_STABLE using STABLE tags ('42', 'app') values (now, 2) " +
				"a421_STABLE using STABLE tags ('421', 'web') values (now, 3) a7_STABLE using STABLE tags ('7', 'web') values (now, 4)")} {
			if _, err := d.ask(ctx, d.web, q); err != nil {
				return err
			}
		}
		return nil
	}},
}

func TestTimeSeries(t *testing.T) {
	for id, c := range seriesCases {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			dsn := testAddress(t, id)
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			opts := Options{Identity: "external_id", AllowPrivateNetworks: true}
			open := func(value string, o Options) (Connector, error) {
				raw, err := json.Marshal(map[string]any{"dsn": dsn, "series": []series{{visits, "customer_id", value}}})
				if err != nil {
					t.Fatal(err)
				}
				return Open(id, raw, o)
			}
			conn, err := open("{id}", opts)
			if err != nil {
				t.Fatal(err)
			}
			if id == "tdengine" {
				u, _ := url.Parse(dsn)
				w := network{allowPrivate: true}.web(address{user: "root", password: "taosdata", host: u.Hostname(), port: u.Port(), path: "information_schema"}).basic()
				if _, err := askTDengine(ctx, w, "create database if not exists shop"); err != nil {
					t.Fatal(err)
				}
			}
			l, err := conn.(*timeline).open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer l.close()
			if err := c.fill(ctx, l, time.Now()); err != nil {
				t.Fatal(err)
			}
			who := func(id string) Call { return Call{ID: "1", Subject: Subject{ExternalID: id}} }
			eventually(t, "the series to appear", func() error {
				if n, err := conn.Find(ctx, who("42")); err != nil || n != c.want {
					return errors.Join(fmt.Errorf("found %d, want %d", n, c.want), err)
				}
				return nil
			})
			if err := conn.Test(ctx); err != nil {
				t.Fatalf("the test of good settings failed: %v", err)
			}
			for _, none := range []string{"nobody", `42" or "1"="1`, `42' or '1'='1`, `${"42"}`, `4.*`} {
				if n, err := conn.Find(ctx, who(none)); err != nil || n != 0 {
					t.Errorf("found %d of %s: %v", n, none, err)
				}
			}
			if _, err := open("*", opts); err == nil {
				t.Error("a value that fits everybody was taken")
			}
			if _, err := open("{id}", Options{Identity: "external_id"}); err == nil {
				t.Error("an address without encryption was taken")
			}
			if err := conn.Stop(ctx, who("42")); !errors.Is(err, ErrUnsupported) {
				t.Errorf("stopping gave %v", err)
			}
			key := []byte("a key")
			if back, err := conn.(Matcher).Match(ctx, key, [][]byte{MatchHash(key, "external_id", "42")}); err != nil || len(back) != 1 || back[0].ExternalID != "42" {
				t.Errorf("matched %v: %v", back, err)
			}
			copy, err := conn.(Reader).Read(ctx, who("42"))
			all, _ := json.Marshal(copy)
			if err != nil || !strings.Contains(string(all), "42") || !strings.Contains(string(all), "app") || strings.Contains(string(all), `"421"`) || strings.HasSuffix(id, "metrics") && !strings.Contains(string(all), `"at":"20`) {
				t.Errorf("copied %s: %v", all, err)
			}
			n, err := conn.Delete(ctx, who("42"))
			if c.noDelete {
				if !errors.Is(err, ErrUnsupported) {
					t.Errorf("deleting gave %v", err)
				}
				return
			}
			if err != nil || n != c.want {
				t.Fatalf("deleted %d, want %d: %v", n, c.want, err)
			}
			if n, err := conn.Find(ctx, who("42")); err != nil || n != 0 {
				t.Errorf("found %d after deleting: %v", n, err)
			}
			if n, err := conn.Find(ctx, who("421")); err != nil || n != c.want/2 {
				t.Errorf("found %d of someone else, want %d: %v", n, c.want/2, err)
			}
		})
	}
}
