package demo

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql" // for the loyalty database
	"github.com/redis/go-redis/v9"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"golang.org/x/sync/errgroup"

	"github.com/rivetron/vowtro/internal/connector"
)

// The names that deploy/demo.yaml gives to the stores and their password. Nobody can reach them from another computer.
const (
	storePassword = "demo-store"
	eventsServer  = "events:9092"
	privacyTopic  = "privacy.requests"
	latestTopic   = "customers.latest"
	eventsSecret  = "demo-events-secret"
)

// Store is one more kind of place where the pretend company keeps people.
type Store struct {
	// System is what Vowtro is told about it.
	System map[string]any
	// fill puts everyone in, unless that was done before. People who were deleted since stay away.
	fill func(ctx context.Context) error
}

func (s Store) Name() string { return s.System["name"].(string) }

func store(name, kind, area, identity, about, kept string, purposes, fields []string, config map[string]any, fill func(context.Context) error) Store {
	return Store{map[string]any{"name": name, "kind": kind, "area": area, "identity": identity, "description": about, "retention": kept,
		"purposes": purposes, "data_fields": fields, "allow_delete": true, "config": config}, fill}
}

// Stores are the ones in deploy/demo.yaml.
var Stores = []Store{
	store("Loyalty points", "mariadb", "Marketing", "email", "Points and birthday offers", "While the account is open",
		[]string{"marketing"}, []string{"members.full_name", "members.email", "members.birthday"},
		map[string]any{"dsn": "mariadb://root:" + storePassword + "@loyalty:3306/loyalty", "table": "members", "match_column": "email", "key_column": "id", "action": "delete",
			"stop_column": "offers_ok", "stop_value": "0", "start_value": "1"}, fillLoyalty),
	store("App profiles", "mongodb", "App", "email", "What people chose in the app", "While the account is open",
		[]string{"orders"}, []string{"profiles.contact.email", "profiles.contact.phone", "profiles.name"},
		map[string]any{"dsn": "mongodb://demo:" + storePassword + "@profiles:27017/app?authSource=admin", "table": "profiles", "match_column": "contact.email", "key_column": "_id", "action": "delete"}, fillProfiles),
	store("Page views", "clickhouse", "App", "external_id", "Which pages people looked at", "13 months",
		[]string{"orders"}, []string{"page_views.customer_id", "page_views.ip_address"},
		map[string]any{"dsn": "clickhouse://demo:" + storePassword + "@analytics:8123/analytics", "table": "page_views", "match_column": "customer_id", "key_column": "customer_id", "action": "delete"}, fillViews),
	store("Sessions and carts", "redis", "App", "external_id", "Who is signed in, and what is in their cart", "30 days",
		[]string{"orders"}, []string{"sessions", "carts"},
		map[string]any{"dsn": "redis://:" + storePassword + "@sessions:6379/0", "keys": []string{"session:{id}:*", "cart:{id}"}}, fillSessions),
	store("Event stream", "kafka", "App", "email", "Tells the recommendations service, which confirms by itself", "7 days",
		[]string{"marketing", "orders"}, []string{"email", "last order"},
		map[string]any{"dsn": "kafka://" + eventsServer, "topic": privacyTopic, "secret": eventsSecret, "keyed": []map[string]any{{"topic": latestTopic, "key": "{email}"}}}, fillEvents),
	store("Support search", "qdrant", "Support", "email", "Old conversations, for the AI support bot to search", "2 years",
		[]string{"support"}, []string{"conversations.email", "conversations.text"},
		map[string]any{"dsn": "qdrant://:" + storePassword + "@search:6333", "table": "conversations", "match_column": "email", "key_column": "email", "action": "delete"}, fillSearch),
	store("App metrics", "victoriametrics", "App", "external_id", "How fast pages open, for each customer", "1 month",
		[]string{"orders"}, []string{"customer ID", "device"},
		map[string]any{"dsn": "victoriametrics://demo:" + storePassword + "@metrics:8428", "series": []map[string]any{{"name": "page_seconds", "label": "customer_id", "value": "{id}"}}}, fillMetrics),
}

// FillStores puts everyone in the stores and in the recommendations service.
func (t *Tools) FillStores(ctx context.Context) error {
	g, ctx := errgroup.WithContext(ctx)
	for _, s := range Stores {
		g.Go(func() error {
			if err := s.fill(ctx); err != nil {
				return fmt.Errorf("%s: %w", s.Name(), err)
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.recommended, t.had = map[string]bool{}, map[string]bool{}
	for _, p := range People {
		t.recommended[p.Email] = true
	}
	return nil
}

func fillLoyalty(ctx context.Context) error {
	db, err := sql.Open("mysql", "root:"+storePassword+"@tcp(loyalty:3306)/loyalty")
	if err != nil {
		return err
	}
	defer db.Close()
	var there int
	if err := db.QueryRowContext(ctx, "select count(*) from information_schema.tables where table_schema = 'loyalty' and table_name = 'members'").Scan(&there); err != nil || there > 0 {
		return err
	}
	if _, err := db.ExecContext(ctx, "create table members (id int primary key, full_name varchar(80), email varchar(120), birthday date, points int not null, offers_ok boolean not null default true)"); err != nil {
		return err
	}
	for i, p := range People {
		if _, err := db.ExecContext(ctx, "insert into members (id, full_name, email, birthday, points) values (?, ?, ?, ?, ?)", i+1, p.Name, p.Email, fmt.Sprintf("199%d-0%d-14", i, i+2), 120*(i+1)); err != nil {
			return err
		}
	}
	return nil
}

func fillProfiles(ctx context.Context) error {
	c, err := mongo.Connect(options.Client().ApplyURI("mongodb://demo:" + storePassword + "@profiles:27017/?authSource=admin"))
	if err != nil {
		return err
	}
	defer c.Disconnect(ctx)
	profiles := c.Database("app").Collection("profiles")
	if n, err := profiles.EstimatedDocumentCount(ctx); err != nil || n > 0 {
		return err
	}
	var all []any
	for i, p := range People {
		all = append(all, bson.M{"_id": i + 1, "name": p.Name, "contact": bson.M{"email": p.Email, "phone": p.Phone}, "favourites": []string{"tea", "books"}})
	}
	_, err = profiles.InsertMany(ctx, all)
	return err
}

// ask sends one HTTP request to a store and returns the answer.
func ask(ctx context.Context, method, address string, header http.Header, body []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header = header
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return b, res.StatusCode, err
}

func need(b []byte, status int, err error) error {
	if err == nil && status/100 != 2 {
		err = fmt.Errorf("answered %d: %s", status, b)
	}
	return err
}

func fillViews(ctx context.Context) error {
	who := http.Header{"X-Clickhouse-User": {"demo"}, "X-Clickhouse-Key": {storePassword}}
	run := func(q string) (string, error) {
		b, status, err := ask(ctx, http.MethodPost, "http://analytics:8123/?database=analytics", who, []byte(q))
		return strings.TrimSpace(string(b)), need(b, status, err)
	}
	if there, err := run("exists table page_views"); err != nil || there == "1" {
		return err
	}
	if _, err := run("create table page_views (view_id UInt32, customer_id String, page String, ip_address String, seen_at DateTime default now()) engine = MergeTree order by view_id"); err != nil {
		return err
	}
	_, err := run(fmt.Sprintf("insert into page_views (view_id, customer_id, page, ip_address) select number, toString(number %% %d + 1), concat('/product/', toString(number)), concat('203.0.113.', toString(number %% %d + 1)) from numbers(%d)",
		len(People), len(People), 40*len(People)))
	return err
}

func fillSessions(ctx context.Context) error {
	c := redis.NewClient(&redis.Options{Addr: "sessions:6379", Password: storePassword})
	defer c.Close()
	first, err := c.SetNX(ctx, "demo:filled", 1, 0).Result()
	if err != nil || !first {
		return err
	}
	for i, p := range People {
		id := strconv.Itoa(i + 1)
		err := errors.Join(c.HSet(ctx, "session:"+id+":phone", "city", p.City, "device", "Android").Err(), c.HSet(ctx, "session:"+id+":laptop", "city", p.City, "device", "Firefox").Err(),
			c.RPush(ctx, "cart:"+id, "tea", "mug").Err())
		if err != nil {
			return err
		}
	}
	return nil
}

func fillEvents(ctx context.Context) error {
	c, err := kgo.NewClient(kgo.SeedBrokers(eventsServer))
	if err != nil {
		return err
	}
	defer c.Close()
	admin, compact := kadm.NewClient(c), "compact"
	if _, err := admin.CreateTopic(ctx, 1, 1, nil, privacyTopic); err != nil && !errors.Is(err, kerr.TopicAlreadyExists) {
		return err
	}
	switch _, err := admin.CreateTopic(ctx, 1, 1, map[string]*string{"cleanup.policy": &compact}, latestTopic); {
	case errors.Is(err, kerr.TopicAlreadyExists):
		return nil
	case err != nil:
		return err
	}
	for i, p := range People {
		if err := c.ProduceSync(ctx, &kgo.Record{Topic: latestTopic, Key: []byte(p.Email), Value: fmt.Appendf(nil, `{"name":%q,"last_order":%d}`, p.Name, 10*(i+1)+1)}).FirstErr(); err != nil {
			return err
		}
	}
	return nil
}

func fillSearch(ctx context.Context) error {
	who := http.Header{"Api-Key": {storePassword}, "Content-Type": {"application/json"}}
	const at = "http://search:6333/collections/conversations"
	if _, status, err := ask(ctx, http.MethodGet, at, who, nil); err != nil || status == http.StatusOK {
		return err
	}
	if err := need(ask(ctx, http.MethodPut, at, who, []byte(`{"vectors":{"size":4,"distance":"Cosine"}}`))); err != nil {
		return err
	}
	var points []any
	for i, p := range People {
		for n, text := range []string{"Where is my parcel?", "Can I change the address?"} {
			points = append(points, map[string]any{"id": 10*(i+1) + n, "vector": []float64{0.1 * float64(i+1), 0.2, 0.3, 0.1 * float64(n+1)}, "payload": map[string]any{"email": p.Email, "text": text}})
		}
	}
	b, err := json.Marshal(map[string]any{"points": points})
	if err != nil {
		return err
	}
	return need(ask(ctx, http.MethodPut, at+"/points?wait=true", who, b))
}

func fillMetrics(ctx context.Context) error {
	who := http.Header{}
	who.Set("Authorization", "Basic ZGVtbzpkZW1vLXN0b3Jl") // demo:demo-store
	const at = "http://metrics:8428"
	b, status, err := ask(ctx, http.MethodGet, at+"/api/v1/series?match[]=demo_filled&start=-30d", who, nil)
	if err := need(b, status, err); err != nil || strings.Contains(string(b), "demo_filled") {
		return err
	}
	lines := "demo_filled 1\n"
	for i := range People {
		for _, device := range []string{"phone", "laptop"} {
			for n := range 12 {
				lines += fmt.Sprintf("page_seconds{customer_id=\"%d\",device=%q} 0.%d %d\n", i+1, device, 3+(i+n)%6, time.Now().Add(-time.Duration(n)*time.Hour).UnixMilli())
			}
		}
	}
	return need(ask(ctx, http.MethodPost, at+"/api/v1/import/prometheus", who, []byte(lines)))
}

// ReadEvents is the company's recommendations service. It shows what a service that reads a queue has to do: check the
// signature, act, and tell Vowtro that it is done.
func (t *Tools) ReadEvents(ctx context.Context, key string) error {
	c, err := kgo.NewClient(kgo.SeedBrokers(eventsServer), kgo.ConsumerGroup("recommendations"), kgo.ConsumeTopics(privacyTopic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.DisableAutoCommit())
	if err != nil {
		return err
	}
	defer c.Close()
	for {
		got := c.PollFetches(ctx)
		if err := ctx.Err(); err != nil {
			return err
		}
		got.EachError(func(topic string, _ int32, err error) { log.Printf("reading %s: %v", topic, err) })
		for _, r := range got.Records() {
			for t.handleEvent(ctx, r, key) != nil {
				time.Sleep(2 * time.Second)
			}
		}
		if err := c.CommitUncommittedOffsets(ctx); err != nil {
			log.Printf("the events will be read again: %v", err)
		}
	}
}

// handleEvent returns an error when the event has to be tried again.
func (t *Tools) handleEvent(ctx context.Context, r *kgo.Record, key string) error {
	signature := ""
	for _, h := range r.Headers {
		if h.Key == connector.SignatureHeader {
			signature = string(h.Value)
		}
	}
	var in struct {
		ID, Action string
		Subject    connector.Subject
		At         time.Time
	}
	// An event may have waited for hours, so its signature is compared with the time inside it and not with the clock.
	if err := json.Unmarshal(r.Value, &in); err != nil || !connector.Verify(eventsSecret, signature, r.Value, in.At) {
		log.Print("an event was not signed by Vowtro, so nothing was done")
		return nil
	}
	note, nothing := t.recommend(in.ID, in.Action, in.Subject.Email)
	if in.Action != "stop" && in.Action != "delete" {
		return nil
	}
	body, err := json.Marshal(map[string]any{"note": note, "nothing": nothing})
	if err != nil {
		return err
	}
	b, status, err := ask(ctx, http.MethodPost, t.VowtroAPI+"/api/v1/tasks/"+in.ID+"/confirm", http.Header{"Authorization": {"Bearer " + key}, "Content-Type": {"application/json"}}, body)
	switch {
	case err != nil:
		return err
	case status == http.StatusTooManyRequests || status >= 500:
		return fmt.Errorf("answered %d", status)
	case status != http.StatusOK:
		log.Printf("Vowtro did not take the confirmation: %d %s", status, b)
	}
	return nil
}

// recommend changes what the recommendations service knows about someone, and says what it did, or that it had nothing
// to delete.
func (t *Tools) recommend(event, action, email string) (note string, nothing bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch action {
	case "stop":
		t.recommended[email] = false
		return "The recommendations service stopped using this person's orders.", false
	case "start":
		t.recommended[email] = true
	case "delete":
		if _, again := t.had[event]; !again {
			_, t.had[event] = t.recommended[email]
		}
		delete(t.recommended, email)
		if !t.had[event] {
			return "The recommendations service had no copy.", true
		}
		return "The recommendations service deleted its copy.", false
	}
	return "", false
}

func (t *Tools) recommendation(email string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	used, known := t.recommended[email]
	switch {
	case !known:
		return "Gone"
	case used:
		return "In use"
	}
	return "Stored, not used"
}

// holding says how many records of each person are in every store. It asks the same way as Vowtro does.
func (t *Tools) holding(ctx context.Context) ([][]int, error) {
	out := make([][]int, len(Stores))
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	g, ctx := errgroup.WithContext(ctx)
	for i, s := range Stores {
		out[i] = make([]int, len(People))
		g.Go(func() error {
			// Without the topic for messages, the events can be asked what is in the compacted one.
			config := maps.Clone(s.System["config"].(map[string]any))
			delete(config, "topic")
			raw, err := json.Marshal(config)
			if err != nil {
				return err
			}
			c, err := connector.Open(s.System["kind"].(string), raw, connector.Options{Identity: s.System["identity"].(string), AllowPrivateNetworks: true})
			if err != nil {
				return err
			}
			for n, p := range People {
				if out[i][n], err = c.Find(ctx, connector.Call{Subject: connector.Subject{Email: p.Email, ExternalID: strconv.Itoa(n + 1)}}); err != nil {
					return fmt.Errorf("%s: %w", s.Name(), err)
				}
			}
			return nil
		})
	}
	return out, g.Wait()
}
