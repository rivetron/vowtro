package connector

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"
)

// secure opens connections for drivers that leave the encryption to their dialer. In a cluster each server is checked
// by its own name.
func (n network) secure(a address) dialer {
	return func(ctx context.Context, proto, addr string) (net.Conn, error) {
		c, err := n.dial(ctx, proto, addr)
		if err != nil || a.tls == "" {
			return c, err
		}
		conf := a.tlsConfig()
		if host, _, err := net.SplitHostPort(addr); err == nil {
			conf.ServerName = host
		}
		t := tls.Client(c, conf)
		if err := t.HandshakeContext(ctx); err != nil {
			c.Close()
			return nil, err
		}
		return t, nil
	}
}

type redisDrawer struct {
	a       address
	client  redis.UniversalClient
	cluster *redis.ClusterClient
}

func openRedis(n network, k Kind, dsn string) (drawerOpener, error) {
	a, err := n.readAddress(dsn, k, "cluster")
	if err != nil {
		return nil, err
	}
	db := 0
	if a.path != "" {
		if db, err = strconv.Atoi(a.path); err != nil || db < 0 {
			return nil, errors.New("what comes after the port must be the number of the Redis database, such as /0")
		}
	}
	return func(ctx context.Context) (drawer, error) {
		quiet := &maintnotifications.Config{Mode: maintnotifications.ModeDisabled}
		d := &redisDrawer{a: a}
		if a.options["cluster"] == "true" {
			d.cluster = redis.NewClusterClient(&redis.ClusterOptions{Addrs: []string{a.hostPort()}, Username: a.user, Password: a.password,
				Dialer: n.secure(a), DisableIdentity: true, ReadTimeout: 20 * time.Second, MaintNotificationsConfig: quiet})
			d.client = d.cluster
		} else {
			d.client = redis.NewClient(&redis.Options{Addr: a.hostPort(), Username: a.user, Password: a.password, DB: db,
				Dialer: n.secure(a), DisableIdentity: true, ReadTimeout: 20 * time.Second, MaintNotificationsConfig: quiet})
		}
		if err := d.client.Ping(ctx).Err(); err != nil {
			d.close()
			return nil, d.plain(err)
		}
		return d, nil
	}, nil
}

func (d *redisDrawer) close() { d.client.Close() }

func (d *redisDrawer) plain(err error) error {
	if err == nil {
		return nil
	}
	for _, sign := range []string{"NOAUTH", "WRONGPASS", "NOPERM"} {
		if strings.HasPrefix(err.Error(), sign) {
			return errors.New("the server refused this user; check the name, the password and its rights")
		}
	}
	return d.a.plain(err)
}

// glob writes a shape the way Redis searches, with every sign of its own made plain.
func (s shape) glob() string {
	parts := make([]string, len(s.parts))
	for i, p := range s.parts {
		var b strings.Builder
		for _, r := range p {
			if strings.ContainsRune(`*?[]\^-`, r) {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
		parts[i] = b.String()
	}
	return strings.Join(parts, "*")
}

func (d *redisDrawer) find(ctx context.Context, s shape, visit func(string) error) error {
	if key, ok := s.exact(); ok {
		n, err := d.client.Exists(ctx, key).Result()
		if err != nil || n == 0 {
			return d.plain(err)
		}
		return visit(key)
	}
	var found []string
	scan := func(ctx context.Context, c redis.Cmdable) ([]string, error) {
		var out []string
		for i := c.Scan(ctx, 0, s.glob(), 1000).Iterator(); ; {
			if !i.Next(ctx) {
				return out, i.Err()
			}
			out = append(out, i.Val())
		}
	}
	var err error
	if d.cluster == nil {
		found, err = scan(ctx, d.client)
	} else {
		lists := make(chan []string, 1024)
		err = d.cluster.ForEachMaster(ctx, func(ctx context.Context, c *redis.Client) error {
			some, err := scan(ctx, c)
			lists <- some
			return err
		})
		close(lists)
		for some := range lists {
			found = append(found, some...)
		}
	}
	if err != nil {
		return d.plain(err)
	}
	for _, key := range found {
		if err := visit(key); err != nil {
			return err
		}
	}
	return nil
}

// readable keeps binary values out of a person's copy.
func readable(v string) any {
	if !utf8.ValidString(v) {
		return fmt.Sprintf("(%d bytes that are not text)", len(v))
	}
	return v
}

func (d *redisDrawer) get(ctx context.Context, key string) (any, bool, error) {
	kind, err := d.client.Type(ctx, key).Result()
	if err != nil {
		return nil, false, d.plain(err)
	}
	var out any
	switch kind {
	case "none":
		return nil, false, nil
	case "string":
		var v string
		v, err = d.client.Get(ctx, key).Result()
		out = readable(v)
	case "hash":
		var v map[string]string
		v, err = d.client.HGetAll(ctx, key).Result()
		m := map[string]any{}
		for name, x := range v {
			m[name] = readable(x)
		}
		out = m
	case "list", "set":
		var v []string
		if kind == "list" {
			v, err = d.client.LRange(ctx, key, 0, maxRecords).Result()
		} else {
			v, err = d.client.SMembers(ctx, key).Result()
		}
		out = readableAll(v)
	case "zset":
		var v []redis.Z
		v, err = d.client.ZRangeWithScores(ctx, key, 0, maxRecords).Result()
		m := map[string]any{}
		for _, x := range v {
			m[fmt.Sprint(readable(fmt.Sprint(x.Member)))] = x.Score
		}
		out = m
	case "stream":
		var v []redis.XMessage
		v, err = d.client.XRangeN(ctx, key, "-", "+", maxRecords).Result()
		list := []any{}
		for _, x := range v {
			list = append(list, x.Values)
		}
		out = list
	default:
		out = "(a value of the type " + kind + ")"
	}
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	return out, true, d.plain(err)
}

func readableAll(v []string) []any {
	out := []any{}
	for _, x := range v {
		out = append(out, readable(x))
	}
	return out
}

func (d *redisDrawer) set(ctx context.Context, key, value string) error {
	return d.plain(d.client.Set(ctx, key, value, 0).Err())
}

func (d *redisDrawer) remove(ctx context.Context, key string) (bool, error) {
	n, err := d.client.Del(ctx, key).Result()
	return n > 0, d.plain(err)
}

// each kind of list has its own words for the same three things.
func (d *redisDrawer) entriesOf(ctx context.Context, key string) (string, error) {
	kind, err := d.client.Type(ctx, key).Result()
	if err != nil {
		return "", d.plain(err)
	}
	switch kind {
	case "none", "set", "zset", "hash", "list":
		return kind, nil
	}
	return "", fmt.Errorf("%s is not a list, a set or a hash", key)
}

func (d *redisDrawer) has(ctx context.Context, key, entry string) (int, error) {
	kind, err := d.entriesOf(ctx, key)
	if err != nil || kind == "none" {
		return 0, err
	}
	var yes bool
	switch kind {
	case "set":
		yes, err = d.client.SIsMember(ctx, key, entry).Result()
	case "zset":
		err = d.client.ZScore(ctx, key, entry).Err()
		yes = err == nil
	case "hash":
		yes, err = d.client.HExists(ctx, key, entry).Result()
	case "list":
		found, err := d.client.LPosCount(ctx, key, entry, 0, redis.LPosArgs{}).Result()
		return len(found), d.plain(err)
	}
	if errors.Is(err, redis.Nil) {
		err = nil
	}
	if yes {
		return 1, d.plain(err)
	}
	return 0, d.plain(err)
}

func (d *redisDrawer) drop(ctx context.Context, key, entry string) (int, error) {
	kind, err := d.entriesOf(ctx, key)
	if err != nil || kind == "none" {
		return 0, err
	}
	var n int64
	switch kind {
	case "set":
		n, err = d.client.SRem(ctx, key, entry).Result()
	case "zset":
		n, err = d.client.ZRem(ctx, key, entry).Result()
	case "hash":
		n, err = d.client.HDel(ctx, key, entry).Result()
	case "list":
		n, err = d.client.LRem(ctx, key, 0, entry).Result()
	}
	return int(n), d.plain(err)
}

func (d *redisDrawer) entries(ctx context.Context, key string, visit func(string) error) error {
	kind, err := d.entriesOf(ctx, key)
	if err != nil || kind == "none" {
		return err
	}
	if kind == "list" {
		const page = 1000
		for from := int64(0); ; from += page {
			some, err := d.client.LRange(ctx, key, from, from+page-1).Result()
			if err != nil {
				return d.plain(err)
			}
			for _, x := range some {
				if err := visit(x); err != nil {
					return err
				}
			}
			if len(some) < page {
				return nil
			}
		}
	}
	scan := map[string]func(context.Context, string, uint64, string, int64) *redis.ScanCmd{
		"set": d.client.SScan, "zset": d.client.ZScan, "hash": d.client.HScan}[kind]
	for i, at := scan(ctx, key, 0, "", 1000).Iterator(), 0; ; at++ {
		if !i.Next(ctx) {
			return d.plain(i.Err())
		}
		// A sorted set and a hash give each entry together with its value.
		if kind != "set" && at%2 == 1 {
			continue
		}
		if err := visit(i.Val()); err != nil {
			return err
		}
	}
}

func (d *redisDrawer) field(ctx context.Context, key, field string) (string, bool, error) {
	v, err := d.client.HGet(ctx, key, field).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	return v, err == nil, d.plain(err)
}

func (d *redisDrawer) setField(ctx context.Context, key, field, value string) error {
	return d.plain(d.client.HSet(ctx, key, field, value).Err())
}

// memcached speaks its text protocol, which needs no library.
type memcached struct {
	a    address
	conn net.Conn
	r    *bufio.Reader
}

func openMemcached(n network, k Kind, dsn string) (drawerOpener, error) {
	a, err := n.readAddress(dsn, k)
	if err == nil && a.user != "" {
		err = errors.New("Memcached's text protocol has no users; leave them out of the address")
	}
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) (drawer, error) {
		c, err := n.secure(a)(ctx, "tcp", a.hostPort())
		if err != nil {
			return nil, a.plain(err)
		}
		d := &memcached{a: a, conn: c, r: bufio.NewReader(c)}
		if _, err := d.ask(ctx, "version"); err != nil {
			d.close()
			return nil, err
		}
		return d, nil
	}, nil
}

func (d *memcached) close() { d.conn.Close() }

func (d *memcached) ask(ctx context.Context, line string) (string, error) {
	until := time.Now().Add(20 * time.Second)
	if t, ok := ctx.Deadline(); ok && t.Before(until) {
		until = t
	}
	if err := d.conn.SetDeadline(until); err != nil {
		return "", err
	}
	if _, err := io.WriteString(d.conn, line+"\r\n"); err != nil {
		return "", d.a.plain(err)
	}
	return d.line()
}

func (d *memcached) line() (string, error) {
	s, err := d.r.ReadString('\n')
	if err != nil {
		return "", d.a.plain(err)
	}
	s = strings.TrimRight(s, "\r\n")
	if strings.HasPrefix(s, "ERROR") || strings.HasPrefix(s, "CLIENT_ERROR") || strings.HasPrefix(s, "SERVER_ERROR") {
		return "", errors.New("the server said: " + s)
	}
	return s, nil
}

// possible says whether Memcached could hold a key. One with a space would also end the command early.
func (*memcached) possible(key string) bool {
	return key != "" && len(key) <= 250 && !strings.ContainsFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

func (d *memcached) find(ctx context.Context, s shape, visit func(string) error) error {
	key, _ := s.exact()
	_, found, err := d.get(ctx, key)
	if err != nil || !found {
		return err
	}
	return visit(key)
}

func (d *memcached) get(ctx context.Context, key string) (any, bool, error) {
	if !d.possible(key) {
		return nil, false, nil
	}
	head, err := d.ask(ctx, "get "+key)
	if err != nil || head == "END" {
		return nil, false, err
	}
	parts := strings.Fields(head)
	if len(parts) < 4 || parts[0] != "VALUE" {
		return nil, false, errors.New("the server did not answer like Memcached")
	}
	size, err := strconv.Atoi(parts[3])
	if err != nil || size < 0 || size > maxAnswer {
		return nil, false, errors.New("the answer is too large")
	}
	b := make([]byte, size+2)
	if _, err := io.ReadFull(d.r, b); err != nil {
		return nil, false, d.a.plain(err)
	}
	_, err = d.line()
	return readable(string(b[:size])), true, err
}

func (d *memcached) set(ctx context.Context, key, value string) error {
	if !d.possible(key) {
		return errors.New("Memcached cannot hold this key")
	}
	said, err := d.ask(ctx, fmt.Sprintf("set %s 0 0 %d\r\n%s", key, len(value), value))
	if err == nil && said != "STORED" {
		err = errors.New("the server said: " + said)
	}
	return err
}

func (d *memcached) remove(ctx context.Context, key string) (bool, error) {
	if !d.possible(key) {
		return false, nil
	}
	said, err := d.ask(ctx, "delete "+key)
	if err == nil && said != "DELETED" && said != "NOT_FOUND" {
		err = errors.New("the server said: " + said)
	}
	return said == "DELETED", err
}
