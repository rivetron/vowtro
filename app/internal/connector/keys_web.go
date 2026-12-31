package connector

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-zookeeper/zk"
)

// drawerOver opens a store of keys that speaks HTTP.
func drawerOver(make func(ctx context.Context, w *web) (drawer, error), allowed ...string) func(network, Kind, string) (drawerOpener, error) {
	return func(n network, k Kind, dsn string) (drawerOpener, error) {
		a, err := n.readAddress(dsn, k, allowed...)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) (drawer, error) {
			w := n.web(a)
			d, err := make(ctx, w)
			if err != nil {
				w.close()
				return nil, err
			}
			return d, nil
		}, nil
	}
}

// etcd is reached through the JSON gateway of its own port, where keys and values travel in base64.
type etcd struct{ *web }

type etcdPair struct {
	Key   []byte `json:"key"`
	Value []byte `json:"value"`
}

func openEtcd(ctx context.Context, w *web) (drawer, error) {
	if w.a.user != "" {
		var out struct {
			Token string `json:"token"`
		}
		if err := w.call(ctx, http.MethodPost, "/v3/auth/authenticate", map[string]string{"name": w.a.user, "password": w.a.password}, &out); err != nil {
			return nil, err
		}
		w.headers["Authorization"] = out.Token
	}
	return &etcd{w}, nil
}

// rangeEnd is the first key after all those that start with this one.
func rangeEnd(prefix []byte) []byte {
	end := slices.Clone(prefix)
	for i := len(end) - 1; i >= 0; i-- {
		if end[i] < 0xff {
			end[i]++
			return end[:i+1]
		}
	}
	return []byte{0}
}

func (d *etcd) find(ctx context.Context, s shape, visit func(string) error) error {
	if key, ok := s.exact(); ok {
		_, found, err := d.get(ctx, key)
		if err != nil || !found {
			return err
		}
		return visit(key)
	}
	from, end := []byte(s.prefix()), rangeEnd([]byte(s.prefix()))
	if len(from) == 0 {
		from = []byte{0}
	}
	for {
		var out struct {
			Kvs  []etcdPair `json:"kvs"`
			More bool       `json:"more"`
		}
		if err := d.call(ctx, http.MethodPost, "/v3/kv/range", map[string]any{"key": from, "range_end": end, "keys_only": true, "limit": 1000}, &out); err != nil {
			return err
		}
		for _, x := range out.Kvs {
			if err := visit(string(x.Key)); err != nil {
				return err
			}
		}
		if !out.More || len(out.Kvs) == 0 {
			return nil
		}
		from = append(out.Kvs[len(out.Kvs)-1].Key, 0)
	}
}

func (d *etcd) get(ctx context.Context, key string) (any, bool, error) {
	var out struct {
		Kvs []etcdPair `json:"kvs"`
	}
	if err := d.call(ctx, http.MethodPost, "/v3/kv/range", map[string]any{"key": []byte(key)}, &out); err != nil || len(out.Kvs) == 0 {
		return nil, false, err
	}
	return readable(string(out.Kvs[0].Value)), true, nil
}

func (d *etcd) set(ctx context.Context, key, value string) error {
	return d.call(ctx, http.MethodPost, "/v3/kv/put", map[string]any{"key": []byte(key), "value": []byte(value)}, nil)
}

func (d *etcd) remove(ctx context.Context, key string) (bool, error) {
	var out struct {
		Deleted json.Number `json:"deleted"`
	}
	err := d.call(ctx, http.MethodPost, "/v3/kv/deleterange", map[string]any{"key": []byte(key)}, &out)
	return out.Deleted != "" && out.Deleted != "0", err
}

type consul struct {
	*web
	query string
}

func openConsul(_ context.Context, w *web) (drawer, error) {
	if w.a.password != "" {
		w.headers["X-Consul-Token"] = w.a.password
	}
	q := url.Values{}
	for name, v := range w.a.options {
		q.Set(name, v)
	}
	return &consul{w, q.Encode()}, nil
}

func (d *consul) at(key, more string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "/v1/kv/" + strings.Join(parts, "/") + "?" + d.query + "&" + more
}

func (d *consul) find(ctx context.Context, s shape, visit func(string) error) error {
	var found []string
	if err := d.call(ctx, http.MethodGet, d.at(s.prefix(), "keys=true"), nil, &found); statusOf(err) != http.StatusNotFound && err != nil {
		return err
	}
	for _, key := range found {
		if err := visit(key); err != nil {
			return err
		}
	}
	return nil
}

func (d *consul) get(ctx context.Context, key string) (any, bool, error) {
	b, _, err := d.raw(ctx, http.MethodGet, d.at(key, "raw=true"), "", nil)
	if statusOf(err) == http.StatusNotFound {
		return nil, false, nil
	}
	return readable(string(b)), err == nil, err
}

func (d *consul) set(ctx context.Context, key, value string) error {
	_, _, err := d.raw(ctx, http.MethodPut, d.at(key, ""), "text/plain", []byte(value))
	return err
}

func (d *consul) remove(ctx context.Context, key string) (bool, error) {
	_, _, err := d.raw(ctx, http.MethodDelete, d.at(key, ""), "", nil)
	return err == nil, err
}

// nacos keeps settings under a name and a group. The group comes from the address.
type nacos struct {
	*web
	group, space string
}

func openNacos(ctx context.Context, w *web) (drawer, error) {
	d := &nacos{w, w.a.options["group"], w.a.options["namespace"]}
	if d.group == "" {
		d.group = "DEFAULT_GROUP"
	}
	if d.space == "" {
		d.space = "public"
	}
	if w.a.user != "" {
		var out struct {
			Token string `json:"accessToken"`
		}
		b, _, err := w.raw(ctx, http.MethodPost, "/nacos/v3/auth/user/login", "application/x-www-form-urlencoded",
			[]byte(url.Values{"username": {w.a.user}, "password": {w.a.password}}.Encode()))
		if err == nil {
			err = readJSON(b, &out)
		}
		if err != nil {
			return nil, err
		}
		w.headers["accessToken"] = out.Token
	}
	return d, nil
}

func (d *nacos) at(more url.Values) string {
	more.Set("groupName", d.group)
	more.Set("namespaceId", d.space)
	return more.Encode()
}

func (d *nacos) ask(ctx context.Context, method, path string, out any) error {
	var answer struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := d.call(ctx, method, "/nacos/v3/admin/cs/config"+path, nil, &answer); err != nil {
		return err
	}
	if answer.Code != 0 {
		return errors.New("the server said: " + answer.Message)
	}
	return readJSON(answer.Data, out)
}

func (d *nacos) find(ctx context.Context, s shape, visit func(string) error) error {
	search, how := s.prefix(), "accurate"
	if _, ok := s.exact(); !ok {
		search, how = search+"*", "blur"
	}
	for page := 1; ; page++ {
		var out struct {
			Pages int `json:"pagesAvailable"`
			Items []struct {
				DataID string `json:"dataId"`
			} `json:"pageItems"`
		}
		if err := d.ask(ctx, http.MethodGet, "/list?"+d.at(url.Values{"dataId": {search}, "search": {how}, "pageNo": {strconv.Itoa(page)}, "pageSize": {"200"}}), &out); err != nil {
			return err
		}
		for _, x := range out.Items {
			if err := visit(x.DataID); err != nil {
				return err
			}
		}
		if page >= out.Pages {
			return nil
		}
	}
}

func (d *nacos) get(ctx context.Context, key string) (any, bool, error) {
	var out *struct {
		Content string `json:"content"`
	}
	err := d.ask(ctx, http.MethodGet, "?"+d.at(url.Values{"dataId": {key}}), &out)
	if statusOf(err) == http.StatusNotFound || err == nil && out == nil {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return readable(out.Content), true, nil
}

func (d *nacos) set(ctx context.Context, key, value string) error {
	return d.ask(ctx, http.MethodPost, "?"+d.at(url.Values{"dataId": {key}, "content": {value}}), nil)
}

func (d *nacos) remove(ctx context.Context, key string) (bool, error) {
	err := d.ask(ctx, http.MethodDelete, "?"+d.at(url.Values{"dataId": {key}}), nil)
	if statusOf(err) == http.StatusNotFound {
		return false, nil
	}
	return err == nil, err
}

// zookeeper keeps values in a tree, so a key is a path that starts with a slash.
type zookeeper struct {
	a    address
	conn *zk.Conn
}

// oneServer replaces the library's own search for addresses, which would hide the server's name from the certificate check.
type oneServer struct {
	addr  string
	tried bool
}

func (*oneServer) Init([]string) error { return nil }
func (*oneServer) Len() int            { return 1 }
func (*oneServer) Connected()          {}
func (s *oneServer) Next() (string, bool) {
	again := s.tried
	s.tried = true
	return s.addr, again
}

type noLog struct{}

func (noLog) Printf(string, ...any) {}

func openZooKeeper(n network, k Kind, dsn string) (drawerOpener, error) {
	a, err := n.readAddress(dsn, k)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) (drawer, error) {
		dial := n.secure(a)
		// The library tries for ever and keeps the reason to itself, so one try of our own comes first.
		c, err := dial(ctx, "tcp", a.hostPort())
		if err != nil {
			return nil, a.plain(err)
		}
		c.Close()
		conn, events, err := zk.Connect([]string{a.hostPort()}, 20*time.Second, zk.WithLogger(noLog{}), zk.WithLogInfo(false),
			zk.WithHostProvider(&oneServer{addr: a.hostPort()}), zk.WithDialer(func(proto, addr string, _ time.Duration) (net.Conn, error) {
				return dial(ctx, proto, addr)
			}))
		if err != nil {
			return nil, a.plain(err)
		}
		d := &zookeeper{a, conn}
		wait := time.After(15 * time.Second)
		for ready := false; !ready; {
			select {
			case e := <-events:
				ready = e.State == zk.StateHasSession
			case <-ctx.Done():
				conn.Close()
				return nil, ctx.Err()
			case <-wait:
				conn.Close()
				return nil, errors.New("ZooKeeper took the connection but started no session")
			}
		}
		if a.user != "" {
			if err := conn.AddAuth("digest", []byte(a.user+":"+a.password)); err != nil {
				conn.Close()
				return nil, d.plain(err)
			}
		}
		return d, nil
	}, nil
}

func (d *zookeeper) close() { d.conn.Close() }

func (d *zookeeper) plain(err error) error {
	switch {
	case errors.Is(err, zk.ErrNoAuth), errors.Is(err, zk.ErrAuthFailed):
		return errors.New("the server refused this user; check the name, the password and its rights")
	case errors.Is(err, zk.ErrInvalidPath):
		return errors.New("a key in ZooKeeper is a path, such as /users/{id}")
	}
	return d.a.plain(err)
}

// find walks the tree below the fixed start of the path.
func (d *zookeeper) find(ctx context.Context, s shape, visit func(string) error) error {
	if key, ok := s.exact(); ok {
		found, _, err := d.conn.Exists(key)
		if err != nil || !found {
			return d.plain(err)
		}
		return visit(key)
	}
	start := s.prefix()[:max(strings.LastIndex(s.prefix(), "/"), 0)]
	var walk func(path string) error
	walk = func(path string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		at := path
		if at == "" {
			at = "/"
		}
		below, _, err := d.conn.Children(at)
		if errors.Is(err, zk.ErrNoNode) {
			return nil
		}
		if err != nil {
			return d.plain(err)
		}
		// What is below comes first, because a path can only go once it is empty.
		for _, name := range below {
			at := path + "/" + name
			if !strings.HasPrefix(at, s.prefix()) && !strings.HasPrefix(s.prefix(), at+"/") {
				continue
			}
			if err := walk(at); err != nil {
				return err
			}
			if err := visit(at); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(start)
}

func (d *zookeeper) get(_ context.Context, key string) (any, bool, error) {
	b, _, err := d.conn.Get(key)
	if errors.Is(err, zk.ErrNoNode) {
		return nil, false, nil
	}
	return readable(string(b)), err == nil, d.plain(err)
}

func (d *zookeeper) set(_ context.Context, key, value string) error {
	_, err := d.conn.Set(key, []byte(value), -1)
	if errors.Is(err, zk.ErrNoNode) {
		allowed := zk.WorldACL(zk.PermAll)
		if d.a.user != "" {
			allowed = append(zk.AuthACL(zk.PermAll), zk.WorldACL(zk.PermRead)...)
		}
		_, err = d.conn.Create(key, []byte(value), 0, allowed)
	}
	return d.plain(err)
}

func (d *zookeeper) remove(_ context.Context, key string) (bool, error) {
	err := d.conn.Delete(key, -1)
	switch {
	case errors.Is(err, zk.ErrNoNode):
		return false, nil
	case errors.Is(err, zk.ErrNotEmpty):
		return false, errors.New("something is still below this path; add the same key with /* at the end")
	}
	return err == nil, d.plain(err)
}

// iotdb keeps measurements in a tree of names, so a person's series are found the way keys are.
type iotdb struct {
	*web
	// written holds each name the way IoTDB writes it, with backticks around the parts that need them.
	written map[string]string
}

func openIoTDB(_ context.Context, w *web) (drawer, error) {
	return &iotdb{w.basic(), map[string]string{}}, nil
}

func (d *iotdb) ask(ctx context.Context, path, sql string) ([][]any, error) {
	var out struct {
		Code    int     `json:"code"`
		Message string  `json:"message"`
		Values  [][]any `json:"values"`
	}
	if err := d.call(ctx, http.MethodPost, "/rest/v2/"+path, map[string]string{"sql": sql}, &out); err != nil {
		return nil, err
	}
	if out.Code != 0 && out.Code != http.StatusOK {
		return nil, errors.New("the server said: " + out.Message)
	}
	return out.Values, nil
}

var iotdbPath = regexp.MustCompile(`^root(\.[0-9A-Za-z_]+)*$`)

func (d *iotdb) find(ctx context.Context, s shape, visit func(string) error) error {
	// A dot in the value would read as another level of the tree, and find nothing or someone else.
	if strings.ContainsAny(s.value, ".`") {
		return errors.New("this value cannot be one level of a path in IoTDB, so look for it by hand")
	}
	top := s.before[:max(strings.LastIndex(s.before, "."), 0)]
	if !iotdbPath.MatchString(top) {
		return errors.New("start the path like this: root.shop.{id}.**")
	}
	// An answer is a table on its side, with the names in the first column.
	rows, err := d.ask(ctx, "query", "show timeseries "+top+".**")
	if err != nil || len(rows) == 0 {
		return err
	}
	for _, x := range rows[0] {
		as := textOfValue(x)
		name := strings.ReplaceAll(as, "`", "")
		d.written[name] = as
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}

func (d *iotdb) get(ctx context.Context, key string) (any, bool, error) {
	path := d.written[key]
	i := strings.LastIndex(path, ".")
	if i < 1 {
		return nil, false, nil
	}
	rows, err := d.ask(ctx, "query", "select "+path[i+1:]+" from "+path[:i]+" limit "+strconv.Itoa(maxRecords))
	if err != nil || len(rows) == 0 {
		return nil, false, err
	}
	return rows[len(rows)-1], true, nil
}

func (*iotdb) set(context.Context, string, string) error { return ErrUnsupported }

func (d *iotdb) remove(ctx context.Context, key string) (bool, error) {
	if d.written[key] == "" {
		return false, nil
	}
	_, err := d.ask(ctx, "nonQuery", "delete timeseries "+d.written[key])
	return err == nil, err
}
