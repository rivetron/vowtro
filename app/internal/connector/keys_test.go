package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestKeyNames(t *testing.T) {
	for text, good := range map[string]bool{
		"session:{id}:*": true, "user:{id}": true, "*:{id}": true, "a:{id}:b:{id}": true,
		"user:*": false, "user:{id}*": false, "user:*{id}": false, "user:{email}": false, "user:{name}:{id}": false,
	} {
		if err := checkStandIn(text, "external_id"); (err == nil) != good {
			t.Errorf("%s: %v", text, err)
		}
	}
	for _, c := range []struct {
		text, value, key string
		want             bool
	}{
		{"s:{id}:*", "4", "s:4:a:b", true}, {"s:{id}:*", "4", "s:42:a", false}, {"s:{id}", "4", "s:4", true}, {"s:{id}", "4", "s:4:a", false},
		{"s:{id}:*", "*", "s:4:a", false}, {"s:{id}:*", "*", "s:*:a", true}, {"s:{id}:*", ".", "s:4:a", false}, {"*:{id}", "4", "x:y:4", true},
	} {
		if got := shapeFor(c.text, c.value).match.MatchString(c.key); got != c.want {
			t.Errorf("%s with %s against %s: %v", c.text, c.value, c.key, got)
		}
	}
	if m := shapeOfAll("s:{id}:*").match.FindStringSubmatch("s:42:cart"); m == nil || m[1] != "42" {
		t.Errorf("read %v from a key", m)
	}
	if g := shapeFor("s:{id}:*", "a*[b]?").glob(); g != `s:a\*\[b\]\?:*` {
		t.Errorf("searching for %s", g)
	}
}

type keyCase struct {
	// name changes a key into what the store allows.
	name func(string) string
	// member stores also know lists. whole stores only find keys that are written in full.
	members, whole, noStop bool
	put                    func(ctx context.Context, d drawer, key, value string) error
}

func same(s string) string { return s }

var keyCases = map[string]keyCase{
	"redis":     {name: same, members: true},
	"valkey":    {name: same, members: true},
	"dragonfly": {name: same, members: true},
	"memcached": {name: same, whole: true},
	"etcd":      {name: same},
	"consul":    {name: func(s string) string { return strings.ReplaceAll(s, ":", "/") }},
	"nacos":     {name: same},
	"zookeeper": {name: func(s string) string { return "/vt/" + strings.ReplaceAll(s, ":", "/") },
		put: func(_ context.Context, d drawer, key, value string) error {
			// Every level above has to be there first.
			z := d.(*zookeeper)
			for i := 1; i < len(key); i++ {
				if key[i] == '/' {
					if err := z.set(context.Background(), key[:i], ""); err != nil {
						return err
					}
				}
			}
			return z.set(context.Background(), key, value)
		}},
	"iotdb": {noStop: true, name: func(s string) string {
		return "root.vt." + strings.ReplaceAll(strings.ReplaceAll(s, ":", "."), "*", "**")
	},
		put: func(ctx context.Context, d drawer, key, value string) error {
			parts := strings.Split(key, ".")
			for i, p := range parts {
				if i > 0 {
					parts[i] = "`" + p + "`"
				}
			}
			last := len(parts) - 1
			_, err := d.(*iotdb).ask(ctx, "nonQuery", fmt.Sprintf("insert into %s(timestamp, %s) values (1, '%s')", strings.Join(parts[:last], "."), parts[last], value))
			return err
		}},
}

func TestKeyStores(t *testing.T) {
	for id, c := range keyCases {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			lifeOfKeys(t, id, testAddress(t, id), c)
		})
	}
}

func lifeOfKeys(t *testing.T, id, dsn string, c keyCase) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	opts := Options{Identity: "external_id", AllowPrivateNetworks: true}
	cfg := map[string]any{"dsn": dsn, "keys": []string{c.name("user:{id}"), c.name("session:{id}:*")},
		"stop_key": c.name("consent:{id}"), "stop_value": "no", "start_value": "yes"}
	if c.whole {
		cfg["keys"] = []string{c.name("user:{id}"), c.name("session:{id}:web"), c.name("session:{id}:app")}
	}
	if c.noStop {
		cfg["keys"] = []string{c.name("user:{id}:name"), c.name("session:{id}:*")}
		delete(cfg, "stop_key")
		delete(cfg, "stop_value")
		delete(cfg, "start_value")
	}
	if c.members {
		cfg["members"] = []member{{"vt:set", "{id}"}, {"vt:board", "player-{id}"}, {"vt:names", "{id}"}, {"vt:queue", "{id}"}}
	}
	open := func(change map[string]any, o Options) (Connector, error) {
		merged := maps.Clone(cfg)
		maps.Copy(merged, change)
		raw, err := json.Marshal(merged)
		if err != nil {
			t.Fatal(err)
		}
		return Open(id, raw, o)
	}
	conn, err := open(nil, opts)
	if err != nil {
		t.Fatal(err)
	}
	k := conn.(*keys)
	put := c.put
	if put == nil {
		put = func(ctx context.Context, d drawer, key, value string) error { return d.set(ctx, key, value) }
	}
	mine := []string{"user:42", "session:42:web", "session:42:app"}
	others := []string{"user:421", "session:421:web", "user:7", "session:7:web"}
	if c.noStop {
		mine[0], others[0], others[2] = "user:42:name", "user:421:name", "user:7:name"
	}
	if err := k.with(ctx, func(d drawer) error {
		for _, key := range slices.Concat(mine, others) {
			if err := put(ctx, d, c.name(key), "value of "+key); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		}
		if id == "zookeeper" {
			if err := put(ctx, d, c.name("consent:x"), ""); err != nil {
				return err
			}
		}
		if !c.members {
			return nil
		}
		r := d.(*redisDrawer).client
		return errors.Join(r.Del(ctx, "vt:set").Err(), r.Del(ctx, "vt:board").Err(), r.Del(ctx, "vt:names").Err(), r.Del(ctx, "vt:queue").Err(),
			r.SAdd(ctx, "vt:set", "42", "7").Err(), r.ZAdd(ctx, "vt:board", redis.Z{Member: "player-42", Score: 3}, redis.Z{Member: "player-7", Score: 4}).Err(),
			r.HSet(ctx, "vt:names", "42", "Asha", "7", "Jose").Err(), r.RPush(ctx, "vt:queue", "42", "7", "42").Err())
	}); err != nil {
		t.Fatal(err)
	}
	total := 3
	if c.members {
		total += 5
	}
	who := func(id string) Call { return Call{ID: "1", Subject: Subject{ExternalID: id}} }
	found := func(id string, want int) {
		t.Helper()
		if n, err := conn.Find(ctx, who(id)); err != nil || n != want {
			t.Errorf("found %d of %s, want %d: %v", n, id, want, err)
		}
	}
	if err := conn.Test(ctx); err != nil {
		t.Fatalf("the test of good settings failed: %v", err)
	}
	found("42", total)
	found("nobody", 0)
	if id != "nacos" {
		// Nacos refuses such a value with an error, which is as safe.
		found("*", 0)
	}
	for _, bad := range []map[string]any{{"keys": []string{c.name("user:*")}}, {"keys": []string{}, "members": nil}, {"stop_key": c.name("consent:{id}"), "stop_value": ""}, {"dsn": "redis2://x"}} {
		if _, err := open(bad, opts); err == nil {
			t.Errorf("settings with a mistake were taken: %v", bad)
		}
	}
	if _, err := open(nil, Options{Identity: "external_id"}); err == nil {
		t.Error("an address without encryption was taken")
	}

	if c.noStop {
		if err := conn.Stop(ctx, who("42")); !errors.Is(err, ErrUnsupported) {
			t.Errorf("stopping gave %v", err)
		}
	} else {
		inUse := func(want int) {
			t.Helper()
			if n, err := conn.InUse(ctx, who("42")); err != nil || n != want {
				t.Errorf("in use %d, want %d: %v", n, want, err)
			}
		}
		if err := conn.Start(ctx, who("42")); err != nil {
			t.Fatal(err)
		}
		inUse(1)
		if err := conn.Stop(ctx, who("42")); err != nil {
			t.Fatal(err)
		}
		inUse(0)
	}
	key := []byte("a key")
	hashes := [][]byte{MatchHash(key, "external_id", "42"), MatchHash(key, "external_id", "gone")}
	if c.whole {
		if _, err := conn.(Matcher).Match(ctx, key, hashes); !errors.Is(err, ErrUnsupported) {
			t.Errorf("matching without a way to search gave %v", err)
		}
	} else if back, err := conn.(Matcher).Match(ctx, key, hashes); err != nil || len(back) != 1 || back[0].ExternalID != "42" {
		t.Errorf("matched %v: %v", back, err)
	}
	copy, err := conn.(Reader).Read(ctx, who("42"))
	if err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal(copy)
	for _, key := range mine {
		if !strings.Contains(string(all), "value of "+key) {
			t.Errorf("the copy misses %s: %s", key, all)
		}
	}
	if strings.Contains(string(all), "421") || strings.Contains(string(all), "Jose") {
		t.Errorf("the copy has someone else's values: %s", all)
	}
	if n, err := conn.Delete(ctx, who("42")); err != nil || n != total {
		t.Fatalf("deleted %d, want %d: %v", n, total, err)
	}
	found("42", 0)
	found("421", 2)
	if n, err := conn.Delete(ctx, who("42")); err != nil || n != 0 {
		t.Errorf("deleted %d again: %v", n, err)
	}
	if c.members {
		found("7", 2+4)
	}
}
