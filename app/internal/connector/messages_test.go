package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/twmb/franz-go/pkg/kgo"
)

const (
	testTopic  = "vt-privacy"
	testSecret = "a secret for the tests"
)

// letter is a message as a reader sees it.
type letter struct{ body, signature string }

type brokerCase struct {
	// prepare makes the topic, and returns how to read the newest message in it.
	prepare func(ctx context.Context, p postman) (func(ctx context.Context) (letter, error), error)
	// sealed brokers have no headers. blind ones cannot say whether a topic is there.
	sealed, blind bool
}

var brokerCases = map[string]brokerCase{
	"kafka": {prepare: func(ctx context.Context, p postman) (func(context.Context) (letter, error), error) {
		k := p.(*kafka)
		k.admin.DeleteTopics(ctx, testTopic, "vt-state")
		compact := "compact"
		for {
			_, err1 := k.admin.CreateTopic(ctx, 1, 1, nil, testTopic)
			_, err2 := k.admin.CreateTopic(ctx, 3, 1, map[string]*string{"cleanup.policy": &compact}, "vt-state")
			if err := errors.Join(err1, err2); err == nil {
				break
			} else if !strings.Contains(err.Error(), "TOPIC_ALREADY_EXISTS") {
				return nil, err
			}
			k.admin.DeleteTopics(ctx, testTopic, "vt-state")
			if err := pause(ctx, 200*time.Millisecond); err != nil {
				return nil, err
			}
		}
		return func(ctx context.Context) (letter, error) {
			c, err := kgo.NewClient(append(k.c.Opts(), kgo.ConsumeTopics(testTopic))...)
			if err != nil {
				return letter{}, err
			}
			defer c.Close()
			f := c.PollFetches(ctx)
			if err := f.Err(); err != nil {
				return letter{}, err
			}
			r := f.Records()[len(f.Records())-1]
			return letter{string(r.Value), string(r.Headers[0].Value)}, nil
		}, nil
	}},
	"rabbitmq": {prepare: func(_ context.Context, p postman) (func(context.Context) (letter, error), error) {
		d := p.(*rabbit)
		if _, err := d.ch.QueueDeclare(testTopic, true, false, false, false, nil); err != nil {
			return nil, err
		}
		if _, err := d.ch.QueuePurge(testTopic, false); err != nil {
			return nil, err
		}
		return func(context.Context) (letter, error) {
			m, ok, err := d.ch.Get(testTopic, true)
			if !ok {
				return letter{}, errors.Join(errors.New("the queue is empty"), err)
			}
			return letter{string(m.Body), fmt.Sprint(m.Headers[SignatureHeader])}, nil
		}, nil
	}},
	"nats": {prepare: func(ctx context.Context, p postman) (func(context.Context) (letter, error), error) {
		s, err := p.(*natsPostman).js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{Name: "VT", Subjects: []string{testTopic}, Storage: jetstream.MemoryStorage})
		if err != nil {
			return nil, err
		}
		if err := s.Purge(ctx); err != nil {
			return nil, err
		}
		return func(ctx context.Context) (letter, error) {
			m, err := s.GetLastMsgForSubject(ctx, testTopic)
			if err != nil {
				return letter{}, err
			}
			return letter{string(m.Data), m.Header.Get(SignatureHeader)}, nil
		}, nil
	}},
	"mqtt": {sealed: true, blind: true, prepare: func(ctx context.Context, p postman) (func(context.Context) (letter, error), error) {
		d := p.(*mqttPostman)
		got := make(chan string, 9)
		if err := d.wait(ctx, d.c.Subscribe(testTopic, 1, func(_ mqtt.Client, m mqtt.Message) { got <- string(m.Payload()) })); err != nil {
			return nil, err
		}
		return func(ctx context.Context) (letter, error) {
			select {
			case m := <-got:
				return letter{body: m}, nil
			case <-ctx.Done():
				return letter{}, ctx.Err()
			}
		}, nil
	}},
	"redis-streams": {prepare: func(ctx context.Context, p postman) (func(context.Context) (letter, error), error) {
		r := p.(*redisStream).client
		r.Del(ctx, testTopic)
		return func(ctx context.Context) (letter, error) {
			m, err := r.XRevRangeN(ctx, testTopic, "+", "-", 1).Result()
			if err != nil || len(m) == 0 {
				return letter{}, errors.Join(errors.New("the stream is empty"), err)
			}
			return letter{fmt.Sprint(m[0].Values["event"]), fmt.Sprint(m[0].Values["signature"])}, nil
		}, r.XGroupCreateMkStream(ctx, testTopic, "readers", "$").Err()
	}},
	"sqs": {prepare: func(ctx context.Context, p postman) (func(context.Context) (letter, error), error) {
		w := p.(*sqs).web
		var q struct {
			URL string `json:"QueueUrl"`
		}
		if err := amazonCall(ctx, w, "AmazonSQS.CreateQueue", "1.0", map[string]any{"QueueName": testTopic}, &q); err != nil {
			return nil, err
		}
		if err := amazonCall(ctx, w, "AmazonSQS.PurgeQueue", "1.0", map[string]any{"QueueUrl": q.URL}, nil); err != nil {
			return nil, err
		}
		return func(ctx context.Context) (letter, error) {
			var out struct {
				Messages []struct {
					Body       string
					Attributes map[string]struct{ StringValue string } `json:"MessageAttributes"`
				}
			}
			err := amazonCall(ctx, w, "AmazonSQS.ReceiveMessage", "1.0", map[string]any{"QueueUrl": q.URL, "MessageAttributeNames": []string{"All"}, "VisibilityTimeout": 30}, &out)
			if err != nil || len(out.Messages) == 0 {
				return letter{}, errors.Join(errors.New("the queue is empty"), err)
			}
			return letter{out.Messages[0].Body, out.Messages[0].Attributes[SignatureHeader].StringValue}, nil
		}, nil
	}},
	"pulsar": {prepare: func(ctx context.Context, p postman) (func(context.Context) (letter, error), error) {
		w := p.(*pulsar).web
		at := "/admin/v2/persistent/public/default/" + testTopic
		if err := errors.Join(ignoring(w.call(ctx, http.MethodDelete, at+"?force=true", nil, nil), 404), w.call(ctx, http.MethodPut, at, nil, nil)); err != nil {
			return nil, err
		}
		if err := w.call(ctx, http.MethodPut, at+"/subscription/vt", nil, nil); err != nil {
			return nil, err
		}
		return func(ctx context.Context) (letter, error) {
			b, head, err := w.raw(ctx, http.MethodGet, at+"/subscription/vt/position/2", "", nil)
			if err != nil {
				return letter{}, err
			}
			properties := map[string]string{}
			err = json.Unmarshal([]byte(head.Get("X-Pulsar-Property")), &properties)
			return letter{string(b), properties[SignatureHeader]}, err
		}, nil
	}},
	"rocketmq": {prepare: func(ctx context.Context, p postman) (func(context.Context) (letter, error), error) {
		d := p.(*rocket)
		// The broker's own settings make the topic: 17 is the request for it.
		c, err := d.n.dial(ctx, "tcp", os.Getenv("VOWTRO_TEST_ROCKETMQ_BROKER"))
		if err != nil {
			return nil, err
		}
		head, _, err := d.ask(ctx, c, 17, map[string]string{"topic": testTopic, "defaultTopic": "TBW102", "readQueueNums": "1", "writeQueueNums": "1", "perm": "6",
			"topicFilterType": "SINGLE_TAG", "topicSysFlag": "0", "order": "false"}, nil)
		if err != nil || head.Code != 0 {
			return nil, errors.Join(errors.New(head.Remark), err)
		}
		for p.check(ctx, testTopic) != nil {
			if err := pause(ctx, 200*time.Millisecond); err != nil {
				return nil, err
			}
		}
		return func(ctx context.Context) (letter, error) {
			head, _, err := d.ask(ctx, c, 30, map[string]string{"topic": testTopic, "queueId": "0"}, nil)
			if err != nil {
				return letter{}, err
			}
			var last int
			if _, err := fmt.Sscan(head.Fields["offset"], &last); err != nil {
				return letter{}, err
			}
			head, body, err := d.ask(ctx, c, 11, map[string]string{"consumerGroup": "vt", "topic": testTopic, "queueId": "0", "queueOffset": fmt.Sprint(last - 1), "maxMsgNums": "1",
				"sysFlag": "4", "commitOffset": "0", "suspendTimeoutMillis": "1000", "subscription": "*", "subVersion": "0", "expressionType": "TAG"}, nil)
			if err != nil || head.Code != 0 {
				return letter{}, errors.Join(errors.New(head.Remark), err)
			}
			raw := string(body)
			i, j := strings.Index(raw, `{"id"`), strings.LastIndex(raw, `Z"}`)
			_, after, _ := strings.Cut(raw, SignatureHeader+"\x01")
			signature, _, _ := strings.Cut(after, "\x02")
			if i < 0 || j < i {
				return letter{}, errors.New("no event in the message")
			}
			return letter{raw[i : j+3], signature}, nil
		}, nil
	}},
}

func TestBrokers(t *testing.T) {
	for id, c := range brokerCases {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			dsn := testAddress(t, strings.ReplaceAll(id, "-", "_"))
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			opts := Options{Identity: "email", AllowPrivateNetworks: true}
			cfg := map[string]any{"dsn": dsn, "topic": testTopic, "secret": testSecret}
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
			p, err := conn.(*topics).open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer p.close()
			read, err := c.prepare(ctx, p)
			if err != nil {
				t.Fatal(err)
			}
			if err := conn.Test(ctx); err != nil {
				t.Fatalf("the test of good settings failed: %v", err)
			}
			if !c.blind {
				if other, err := open(map[string]any{"topic": "vt-nothing"}, opts); err != nil || other.Test(ctx) == nil {
					t.Errorf("a topic that is not there passed the test: %v", err)
				}
			}
			if _, err := open(map[string]any{"secret": "short"}, opts); err == nil {
				t.Error("a short secret was taken")
			}
			if _, err := open(nil, Options{Identity: "email"}); err == nil {
				t.Error("an address without encryption was taken")
			}
			call := Call{ID: "task" + anew(), Subject: Subject{Email: "asha@example.com", ExternalID: "42"}}
			if _, err := conn.Find(ctx, call); !errors.Is(err, ErrUnsupported) {
				t.Errorf("finding gave %v, but a queue cannot say", err)
			}
			if err := conn.Start(ctx, call); err != nil {
				t.Errorf("starting: %v", err)
			}
			if _, err := conn.Delete(ctx, call); !errors.Is(err, ErrAsked) {
				t.Fatalf("deleting gave %v, want that it asked", err)
			}
			// Some brokers give the oldest message first, and some need a moment to show the newest.
			var got letter
			var e event
			eventually(t, "the message to arrive", func() error {
				if got, err = read(ctx); err != nil {
					return err
				}
				if c.sealed {
					var around struct{ Signature, Event string }
					if err := json.Unmarshal([]byte(got.body), &around); err != nil {
						return err
					}
					got = letter{around.Event, around.Signature}
				}
				if err := json.Unmarshal([]byte(got.body), &e); err != nil || e.Action != "delete" {
					return fmt.Errorf("the reader got %s: %w", got.body, err)
				}
				return nil
			})
			if e.ID != call.ID || e.Subject.ExternalID != "42" || e.At.IsZero() {
				t.Errorf("the reader got %s", got.body)
			}
			if !Verify(testSecret, got.signature, []byte(got.body), time.Now()) {
				t.Errorf("the signature %q does not fit %s", got.signature, got.body)
			}
		})
	}
}

// TestKafkaState removes a person from a compacted topic, wherever the company's own code put them.
func TestKafkaState(t *testing.T) {
	dsn := testAddress(t, "kafka")
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	raw, err := json.Marshal(map[string]any{"dsn": dsn, "keyed": []keyedTopic{{"vt-people", `"{id}"`}}})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := Open("kafka", raw, Options{Identity: "external_id", AllowPrivateNetworks: true})
	if err != nil {
		t.Fatal(err)
	}
	p, err := conn.(*topics).open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	k := p.(*kafka)
	compact, remove := "compact", "delete"
	if _, err := k.admin.CreateTopic(ctx, 4, 1, map[string]*string{"cleanup.policy": &remove}, "vt-people"); err != nil && !strings.Contains(err.Error(), "TOPIC_ALREADY_EXISTS") {
		t.Fatal(err)
	}
	if _, err := k.admin.CreateTopic(ctx, 1, 1, map[string]*string{"cleanup.policy": &compact}, "vt-compact"); err != nil && !strings.Contains(err.Error(), "TOPIC_ALREADY_EXISTS") {
		t.Fatal(err)
	}
	if err := conn.Test(ctx); err == nil || !strings.Contains(err.Error(), "not compacted") {
		t.Errorf("a topic that is not compacted gave %v", err)
	}
	var records []*kgo.Record
	for i := range 3000 {
		records = append(records, &kgo.Record{Topic: "vt-people", Key: fmt.Appendf(nil, `"%d"`, i), Value: []byte(strings.Repeat("x", 300))})
	}
	// The same person twice in one partition, and once more in another.
	for _, at := range []int32{1, 1, 3} {
		if err := k.sendTo(ctx, &kgo.Record{Topic: "vt-people", Partition: at, Key: []byte(`"asha"`), Value: []byte("state")}); err != nil {
			t.Fatal(err)
		}
	}
	if err := k.c.ProduceSync(ctx, records...).FirstErr(); err != nil {
		t.Fatal(err)
	}
	asha := Call{ID: "1", Subject: Subject{ExternalID: "asha"}}
	for _, step := range []struct{ found, deleted int }{{2, 2}, {0, 0}} {
		if n, err := conn.Find(ctx, asha); err != nil || n != step.found {
			t.Errorf("found %d, want %d: %v", n, step.found, err)
		}
		if n, err := conn.Delete(ctx, asha); err != nil || n != step.deleted {
			t.Errorf("deleted %d, want %d: %v", n, step.deleted, err)
		}
	}
	if n, err := conn.Find(ctx, Call{Subject: Subject{ExternalID: "17"}}); err != nil || n == 0 {
		t.Errorf("found %d of someone else: %v", n, err)
	}
	if _, err := conn.Delete(ctx, Call{ID: "1", Subject: Subject{Email: "asha@example.com"}}); err == nil {
		t.Error("a person without the key's identifier was reported as deleted")
	}
	if err := conn.Stop(ctx, asha); !errors.Is(err, ErrUnsupported) {
		t.Errorf("stopping gave %v", err)
	}
}
