package connector

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- RocketMQ signs its requests with it
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	amqp "github.com/rabbitmq/amqp091-go"
)

const refusedUser = "the server refused this user; check the name, the password and its rights"

// rabbit sends to a queue, or to exchange/routing-key.
type rabbit struct {
	a    address
	conn *amqp.Connection
	ch   *amqp.Channel
}

func openRabbit(n network, k Kind, dsn string) (postOffice, error) {
	a, err := n.readAddress(dsn, k)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) (postman, error) {
		c, err := n.secure(a)(ctx, "tcp", a.hostPort())
		if err != nil {
			return nil, a.plain(err)
		}
		if err := c.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
			c.Close()
			return nil, err
		}
		vhost := a.path
		if vhost == "" {
			vhost = "/"
		}
		conn, err := amqp.Open(c, amqp.Config{SASL: []amqp.Authentication{&amqp.PlainAuth{Username: a.user, Password: a.password}}, Vhost: vhost, Heartbeat: 10 * time.Second})
		if err != nil {
			c.Close()
			if errors.Is(err, amqp.ErrCredentials) || errors.Is(err, amqp.ErrVhost) {
				return nil, errors.New(refusedUser)
			}
			return nil, a.plain(err)
		}
		d := &rabbit{a: a, conn: conn}
		if d.ch, err = conn.Channel(); err != nil {
			d.close()
			return nil, a.plain(err)
		}
		return d, nil
	}, nil
}

func (d *rabbit) close() { d.conn.Close() }

func (d *rabbit) check(_ context.Context, topic string) error {
	var err error
	exchange, _, routed := strings.Cut(topic, "/")
	if routed {
		// The kind of exchange is not compared when it is only looked up.
		err = d.ch.ExchangeDeclarePassive(exchange, "direct", true, false, false, false, nil)
	} else {
		_, err = d.ch.QueueDeclarePassive(topic, true, false, false, false, nil)
	}
	if e, ok := errors.AsType[*amqp.Error](err); ok {
		if e.Code == amqp.NotFound {
			return fmt.Errorf("RabbitMQ has no %s", topic)
		}
		return errors.New("RabbitMQ said: " + e.Reason)
	}
	return d.a.plain(err)
}

func (d *rabbit) send(ctx context.Context, m message) error {
	exchange, key, routed := strings.Cut(m.topic, "/")
	if !routed {
		exchange, key = "", m.topic
	}
	if err := d.ch.Confirm(false); err != nil {
		return d.a.plain(err)
	}
	back := d.ch.NotifyReturn(make(chan amqp.Return, 1))
	sent, err := d.ch.PublishWithDeferredConfirmWithContext(ctx, exchange, key, true, false, amqp.Publishing{ContentType: "application/json",
		DeliveryMode: amqp.Persistent, MessageId: m.id, Headers: amqp.Table{SignatureHeader: m.signature}, Body: m.body})
	if err != nil {
		return d.a.plain(err)
	}
	ok, err := sent.WaitContext(ctx)
	if err != nil {
		return d.a.plain(err)
	}
	// A message that fits no queue comes back before the confirmation.
	select {
	case <-back:
		return fmt.Errorf("no queue takes messages for %s, so nobody would read this one", m.topic)
	default:
	}
	if !ok {
		return errors.New("RabbitMQ did not keep the message")
	}
	return nil
}

type natsPostman struct {
	a  address
	nc *nats.Conn
	js jetstream.JetStream
}

// plainDialer is for libraries that ask for a way to connect without a context.
type plainDialer struct{ n network }

func (p plainDialer) Dial(proto, addr string) (net.Conn, error) {
	return p.n.dial(context.Background(), proto, addr)
}

func openNATS(n network, k Kind, dsn string) (postOffice, error) {
	a, err := n.readAddress(dsn, k)
	if err != nil {
		return nil, err
	}
	return func(context.Context) (postman, error) {
		opts := []nats.Option{nats.Name("vowtro"), nats.SetCustomDialer(plainDialer{n}), nats.Timeout(10 * time.Second), nats.NoReconnect(), nats.IgnoreDiscoveredServers()}
		switch {
		case a.user != "":
			opts = append(opts, nats.UserInfo(a.user, a.password))
		case a.password != "":
			opts = append(opts, nats.Token(a.password))
		}
		at := "nats://" + a.hostPort()
		if conf := a.tlsConfig(); conf != nil {
			opts, at = append(opts, nats.Secure(conf)), "tls://"+a.hostPort()
		}
		nc, err := nats.Connect(at, opts...)
		if errors.Is(err, nats.ErrAuthorization) {
			return nil, errors.New(refusedUser)
		}
		if err != nil {
			return nil, a.plain(err)
		}
		js, err := jetstream.New(nc)
		if err != nil {
			nc.Close()
			return nil, err
		}
		return &natsPostman{a, nc, js}, nil
	}, nil
}

func (d *natsPostman) close() { d.nc.Close() }

// check wants a stream, because without one NATS forgets a message that nobody is listening for.
func (d *natsPostman) check(ctx context.Context, topic string) error {
	_, err := d.js.StreamNameBySubject(ctx, topic)
	if errors.Is(err, jetstream.ErrStreamNotFound) {
		return fmt.Errorf("no JetStream stream keeps the subject %s, so a message could get lost", topic)
	}
	return err
}

func (d *natsPostman) send(ctx context.Context, m message) error {
	msg := nats.NewMsg(m.topic)
	msg.Data = m.body
	msg.Header.Set(SignatureHeader, m.signature)
	_, err := d.js.PublishMsg(ctx, msg, jetstream.WithMsgID(m.id))
	if errors.Is(err, jetstream.ErrNoStreamResponse) {
		return d.check(ctx, m.topic)
	}
	return err
}

type mqttPostman struct {
	a address
	c mqtt.Client
}

func openMQTT(n network, k Kind, dsn string) (postOffice, error) {
	a, err := n.readAddress(dsn, k)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) (postman, error) {
		name := make([]byte, 6)
		rand.Read(name)
		opts := mqtt.NewClientOptions().AddBroker("tcp://" + a.hostPort()).SetClientID("vowtro-" + hex.EncodeToString(name)).SetUsername(a.user).SetPassword(a.password).
			SetAutoReconnect(false).SetConnectRetry(false).SetConnectTimeout(15 * time.Second).SetWriteTimeout(15 * time.Second).
			SetCustomOpenConnectionFn(func(*url.URL, mqtt.ClientOptions) (net.Conn, error) { return n.secure(a)(ctx, "tcp", a.hostPort()) })
		d := &mqttPostman{a, mqtt.NewClient(opts)}
		return d, d.wait(ctx, d.c.Connect())
	}, nil
}

func (d *mqttPostman) wait(ctx context.Context, t mqtt.Token) error {
	select {
	case <-t.Done():
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(20 * time.Second):
		return errors.New("the broker did not answer in time")
	}
	return d.a.plain(t.Error())
}

func (d *mqttPostman) close() { d.c.Disconnect(100) }

func (d *mqttPostman) check(_ context.Context, topic string) error {
	if strings.ContainsAny(topic, "+#") {
		return errors.New("a message needs one topic, without + or #")
	}
	return nil
}

func (d *mqttPostman) send(ctx context.Context, m message) error {
	body, err := m.sealed()
	if err != nil {
		return err
	}
	return d.wait(ctx, d.c.Publish(m.topic, 1, false, body))
}

// rocket speaks RocketMQ's own protocol: a length, a header in JSON and a body. The name server says which broker to use.
type rocket struct {
	n    network
	a    address
	conn net.Conn
}

type rocketFrame struct {
	Code   int               `json:"code"`
	Lang   string            `json:"language"`
	Ver    int               `json:"version"`
	Opaque int               `json:"opaque"`
	Flag   int               `json:"flag"`
	Remark string            `json:"remark,omitempty"`
	Fields map[string]string `json:"extFields,omitempty"`
}

const (
	rocketSend     = 10
	rocketRoute    = 105
	rocketNoTopic  = 17
	rocketNoRights = 16
)

func openRocket(n network, k Kind, dsn string) (postOffice, error) {
	a, err := n.readAddress(dsn, k)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) (postman, error) {
		c, err := n.secure(a)(ctx, "tcp", a.hostPort())
		if err != nil {
			return nil, a.plain(err)
		}
		return &rocket{n, a, c}, nil
	}, nil
}

func (d *rocket) close() { d.conn.Close() }

func (d *rocket) ask(ctx context.Context, c net.Conn, code int, fields map[string]string, body []byte) (rocketFrame, []byte, error) {
	var back rocketFrame
	fields = maps.Clone(fields)
	if d.a.user != "" {
		fields["AccessKey"] = d.a.user
		mac := hmac.New(sha1.New, []byte(d.a.password))
		for _, name := range slices.Sorted(maps.Keys(fields)) {
			io.WriteString(mac, fields[name])
		}
		mac.Write(body)
		fields["Signature"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}
	head, err := json.Marshal(rocketFrame{Code: code, Lang: "OTHER", Ver: 401, Opaque: 1, Fields: fields})
	if err != nil {
		return back, nil, err
	}
	until := time.Now().Add(20 * time.Second)
	if t, ok := ctx.Deadline(); ok && t.Before(until) {
		until = t
	}
	if err := c.SetDeadline(until); err != nil {
		return back, nil, err
	}
	// Both lengths are far below what fits: the header has a few short fields, and the body is one event.
	frame := binary.BigEndian.AppendUint32(nil, uint32(4+len(head)+len(body))) // #nosec G115
	frame = binary.BigEndian.AppendUint32(frame, uint32(len(head)))            // #nosec G115
	if _, err := c.Write(slices.Concat(frame, head, body)); err != nil {
		return back, nil, d.a.plain(err)
	}
	r := bufio.NewReader(c)
	var sizes [8]byte
	if _, err := io.ReadFull(r, sizes[:]); err != nil {
		return back, nil, d.a.plain(err)
	}
	all, first := binary.BigEndian.Uint32(sizes[:4]), binary.BigEndian.Uint32(sizes[4:])&0xffffff
	if sizes[4] != 0 || all < 4+first || all > 4<<20 {
		return back, nil, errors.New("the server did not answer like RocketMQ")
	}
	rest := make([]byte, all-4)
	if _, err := io.ReadFull(r, rest); err != nil {
		return back, nil, d.a.plain(err)
	}
	return back, rest[first:], json.Unmarshal(rest[:first], &back)
}

type rocketRouteInfo struct {
	Queues []struct {
		Broker string `json:"brokerName"`
		Write  int    `json:"writeQueueNums"`
		Perm   int    `json:"perm"`
	} `json:"queueDatas"`
	Brokers []struct {
		Name  string            `json:"brokerName"`
		Addrs map[string]string `json:"brokerAddrs"`
	} `json:"brokerDatas"`
}

// Older name servers leave the quotes around numbers out.
var bareNumber = regexp.MustCompile(`([{,])(\d+):`)

// broker finds a server that takes messages for a topic.
func (d *rocket) broker(ctx context.Context, topic string) (string, error) {
	head, body, err := d.ask(ctx, d.conn, rocketRoute, map[string]string{"topic": topic, "acceptStandardJsonOnly": "true"}, nil)
	switch {
	case err != nil:
		return "", err
	case head.Code == rocketNoTopic:
		return "", fmt.Errorf("RocketMQ has no topic %s", topic)
	case head.Code != 0:
		return "", errors.New("RocketMQ said: " + head.Remark)
	}
	var route rocketRouteInfo
	if json.Unmarshal(body, &route) != nil {
		if err := json.Unmarshal(bareNumber.ReplaceAll(body, []byte(`$1"$2":`)), &route); err != nil {
			return "", errors.New("the server did not answer like RocketMQ")
		}
	}
	const mayWrite = 2
	for _, q := range route.Queues {
		for _, b := range route.Brokers {
			// Number 0 is the main one, and only it takes messages.
			if b.Name == q.Broker && q.Write > 0 && q.Perm&mayWrite != 0 && b.Addrs["0"] != "" {
				return b.Addrs["0"], nil
			}
		}
	}
	return "", fmt.Errorf("no broker takes messages for %s just now", topic)
}

func (d *rocket) check(ctx context.Context, topic string) error {
	_, err := d.broker(ctx, topic)
	return err
}

func (d *rocket) send(ctx context.Context, m message) error {
	at, err := d.broker(ctx, m.topic)
	if err != nil {
		return err
	}
	c, err := d.n.secure(d.a)(ctx, "tcp", at)
	if err != nil {
		return d.a.plain(err)
	}
	defer c.Close()
	properties := "KEYS\x01" + m.id + "\x02" + SignatureHeader + "\x01" + m.signature + "\x02WAIT\x01true\x02"
	head, _, err := d.ask(ctx, c, rocketSend, map[string]string{"producerGroup": "vowtro", "topic": m.topic, "defaultTopic": "TBW102", "defaultTopicQueueNums": "4",
		"queueId": "0", "sysFlag": "0", "bornTimestamp": strconv.FormatInt(time.Now().UnixMilli(), 10), "flag": "0", "properties": properties,
		"reconsumeTimes": "0", "unitMode": "false", "batch": "false"}, m.body)
	switch {
	case err != nil:
		return err
	case head.Code == rocketNoRights:
		return errors.New(refusedUser)
	case head.Code != 0:
		return errors.New("RocketMQ said: " + head.Remark)
	}
	return nil
}
