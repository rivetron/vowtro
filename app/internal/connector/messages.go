package connector

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rivetron/vowtro/internal/crypt"
)

// ErrAsked means that a message has asked for the work. Whoever does it has to say that it is done.
var ErrAsked = errors.New("asked with a message, and nobody has confirmed it yet")

// topicsConfig is for queues and streams.
type topicsConfig struct {
	DSN string `json:"dsn"`
	// Topic is where Vowtro sends its messages.
	Topic string `json:"topic,omitempty"`
	// Secret signs them, so that a reader can tell they come from Vowtro.
	Secret string `json:"secret,omitempty"`
	// Keyed are compacted topics that hold the latest state of each person. There Vowtro itself can remove someone.
	Keyed []keyedTopic `json:"keyed,omitempty"`
}

type keyedTopic struct {
	Topic string `json:"topic"`
	Key   string `json:"key"`
}

// message is an event on its way. The id is the same when it is sent again, so a reader can skip it.
type message struct {
	topic, id string
	// key keeps the messages about one person in order, without naming them.
	key       string
	signature string
	body      []byte
}

// sealed is for brokers whose messages have no headers: the signature travels around the event, which is text here so
// that not a sign of it changes.
func (m message) sealed() ([]byte, error) {
	return json.Marshal(map[string]string{"signature": m.signature, "event": string(m.body)})
}

// event is what a reader gets.
type event struct {
	webhookRequest
	At time.Time `json:"at"`
}

// postman is an open connection to a broker.
type postman interface {
	close()
	// check proves that a topic is there, as far as the broker can say, and sends nothing.
	check(ctx context.Context, topic string) error
	// send returns once the broker has the message safely.
	send(ctx context.Context, m message) error
}

// eraser is a postman that can remove a person's state from a compacted topic.
type eraser interface {
	checkKeyed(ctx context.Context, topic string) error
	// count finds the partitions in which the newest record for a key still has a value.
	count(ctx context.Context, topic, key string) (int, error)
	erase(ctx context.Context, topic, key string) (int, error)
}

type postOffice func(ctx context.Context) (postman, error)

type topics struct {
	cfg  topicsConfig
	open postOffice
}

func makeTopics(open func(n network, k Kind, dsn string) (postOffice, error), keyed bool) func(json.RawMessage, Options, Kind) (Connector, error) {
	return func(raw json.RawMessage, opts Options, k Kind) (Connector, error) {
		t := &topics{}
		if err := decode(raw, &t.cfg); err != nil {
			return nil, err
		}
		c := t.cfg
		if c.DSN == "" || c.Topic == "" && len(c.Keyed) == 0 {
			return nil, errors.New("the connection address and a topic are required")
		}
		if c.Topic != "" && len(c.Secret) < 16 {
			return nil, errors.New("the signing secret needs at least 16 characters")
		}
		if len(c.Keyed) > 0 && !keyed {
			return nil, fmt.Errorf("%s cannot remove a person from a topic, so tell the services that read it instead", k.Name)
		}
		for _, x := range c.Keyed {
			if x.Topic == "" || !standIn.MatchString(x.Key) || strings.Contains(x.Key, "*") {
				return nil, errors.New("each topic with a person's state needs its name and the key of a record, such as {id}")
			}
			if x.Topic == c.Topic {
				return nil, errors.New("Vowtro's messages need a topic of their own")
			}
		}
		o, err := open(network{allowPrivate: opts.AllowPrivateNetworks}, k, c.DSN)
		t.open = o
		return t, err
	}
}

func (t *topics) with(ctx context.Context, do func(postman) error) error {
	p, err := t.open(ctx)
	if err != nil {
		return err
	}
	defer p.close()
	return do(p)
}

func (t *topics) Test(ctx context.Context) error {
	return t.with(ctx, func(p postman) error {
		for _, x := range t.cfg.Keyed {
			if err := p.(eraser).checkKeyed(ctx, x.Topic); err != nil {
				return err
			}
		}
		if t.cfg.Topic == "" {
			return nil
		}
		return p.check(ctx, t.cfg.Topic)
	})
}

func (t *topics) post(ctx context.Context, p postman, action string, c Call) error {
	body, err := json.Marshal(event{webhookRequest{ID: c.ID, Action: action, Subject: &c.Subject, Purposes: c.Purposes}, time.Now().UTC().Truncate(time.Second)})
	if err != nil {
		return err
	}
	return p.send(ctx, message{topic: t.cfg.Topic, id: c.ID + "-" + action, body: body, signature: Sign(t.cfg.Secret, time.Now(), body),
		key: hex.EncodeToString(crypt.HMAC([]byte(t.cfg.Secret), c.Subject.Email+"\n"+c.Subject.Phone+"\n"+c.Subject.ExternalID))[:32]})
}

func (t *topics) Stop(ctx context.Context, c Call) error {
	if t.cfg.Topic == "" {
		return ErrUnsupported
	}
	if err := t.with(ctx, func(p postman) error { return t.post(ctx, p, "stop", c) }); err != nil {
		return err
	}
	return ErrAsked
}

// Start only has to tell the readers that they may go on.
func (t *topics) Start(ctx context.Context, c Call) error {
	if t.cfg.Topic == "" {
		return ErrUnsupported
	}
	return t.with(ctx, func(p postman) error { return t.post(ctx, p, "start", c) })
}

func (t *topics) InUse(context.Context, Call) (int, error) { return 0, ErrUnsupported }

// keyOf fills in the key of a record. Without the identifier that the key needs, a person has to do it.
func keyOf(pattern string, s Subject) (string, error) {
	missing := false
	key := standIn.ReplaceAllStringFunc(pattern, func(x string) string {
		for identity, sign := range standsIn {
			if x == sign {
				v := s.Get(identity)
				missing = missing || v == ""
				return v
			}
		}
		return x
	})
	if missing {
		return "", ErrUnsupported
	}
	return key, nil
}

func (t *topics) keyed(c Call, do func(topic, key string) (int, error)) (total int, err error) {
	for _, x := range t.cfg.Keyed {
		key, err := keyOf(x.Key, c.Subject)
		if err != nil {
			return total, err
		}
		n, err := do(x.Topic, key)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// Find can only answer for the topics that hold a person's state.
func (t *topics) Find(ctx context.Context, c Call) (n int, err error) {
	if t.cfg.Topic != "" {
		return 0, ErrUnsupported
	}
	err = t.with(ctx, func(p postman) error {
		n, err = t.keyed(c, func(topic, key string) (int, error) { return p.(eraser).count(ctx, topic, key) })
		return err
	})
	return n, err
}

func (t *topics) Delete(ctx context.Context, c Call) (n int, err error) {
	err = t.with(ctx, func(p postman) error {
		n, err = t.keyed(c, func(topic, key string) (int, error) { return p.(eraser).erase(ctx, topic, key) })
		if t.cfg.Topic == "" || err != nil && !errors.Is(err, ErrUnsupported) {
			return err
		}
		// The readers hear of it even when a person has to do the rest here.
		if failed := t.post(ctx, p, "delete", c); failed != nil {
			return failed
		}
		if err != nil {
			return err
		}
		return ErrAsked
	})
	return n, err
}
