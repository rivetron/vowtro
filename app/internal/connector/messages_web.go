package connector

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// postOver opens a queue that speaks HTTP.
func postOver(make func(ctx context.Context, w *web) (postman, error), allowed ...string) func(network, Kind, string) (postOffice, error) {
	return func(n network, k Kind, dsn string) (postOffice, error) {
		a, err := n.readAddress(dsn, k, allowed...)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) (postman, error) {
			w := n.web(a)
			p, err := make(ctx, w)
			if err != nil {
				w.close()
				return nil, err
			}
			return p, nil
		}, nil
	}
}

type pulsar struct{ *web }

func openPulsar(_ context.Context, w *web) (postman, error) { return &pulsar{w.bearer()}, nil }

// path completes a short name the way Pulsar does.
func (d *pulsar) path(topic string) (string, error) {
	parts := strings.Split(strings.TrimPrefix(topic, "persistent://"), "/")
	if len(parts) == 1 {
		parts = []string{"public", "default", parts[0]}
	}
	if len(parts) != 3 {
		return "", errors.New("write the topic as tenant/namespace/topic")
	}
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return "persistent/" + strings.Join(parts, "/"), nil
}

func (d *pulsar) check(ctx context.Context, topic string) error {
	path, err := d.path(topic)
	if err != nil {
		return err
	}
	var parts struct {
		Partitions int `json:"partitions"`
	}
	if err := d.call(ctx, http.MethodGet, "/admin/v2/"+path+"/partitions", nil, &parts); err != nil {
		return err
	}
	if parts.Partitions > 0 {
		return nil
	}
	err = d.call(ctx, http.MethodGet, "/admin/v2/"+path+"/stats", nil, nil)
	if statusOf(err) == http.StatusNotFound {
		return fmt.Errorf("Pulsar has no topic %s", topic)
	}
	return err
}

func (d *pulsar) send(ctx context.Context, m message) error {
	path, err := d.path(m.topic)
	if err != nil {
		return err
	}
	var out struct {
		Results []struct {
			ID    string `json:"messageId"`
			Code  int    `json:"errorCode"`
			Error string `json:"error"`
		} `json:"messagePublishResults"`
	}
	if err := d.call(ctx, http.MethodPost, "/topics/"+path, map[string]any{"producerName": "vowtro-" + m.id, "messages": []any{
		map[string]any{"key": m.key, "payload": string(m.body), "properties": map[string]string{SignatureHeader: m.signature, "Vowtro-Id": m.id}}}}, &out); err != nil {
		return err
	}
	if len(out.Results) != 1 || out.Results[0].Code != 0 || out.Results[0].ID == "" {
		return errors.New("Pulsar did not say that it kept the message")
	}
	return nil
}

// amazonPost opens one of Amazon's services.
func amazonPost(service string, as func(*web) postman) func(context.Context, *web) (postman, error) {
	return func(_ context.Context, w *web) (postman, error) {
		if err := amazon(w, service); err != nil {
			return nil, err
		}
		return as(w), nil
	}
}

type sqs struct{ *web }

func (d *sqs) queue(ctx context.Context, name string) (string, error) {
	var out struct {
		URL string `json:"QueueUrl"`
	}
	// Someone may paste the whole address of the queue. Only its name matters, and the server comes from the connection.
	name = name[strings.LastIndex(name, "/")+1:]
	err := amazonCall(ctx, d.web, "AmazonSQS.GetQueueUrl", "1.0", map[string]any{"QueueName": name}, &out)
	return out.URL, err
}

func (d *sqs) check(ctx context.Context, topic string) error {
	_, err := d.queue(ctx, topic)
	return err
}

func (d *sqs) send(ctx context.Context, m message) error {
	at, err := d.queue(ctx, m.topic)
	if err != nil {
		return err
	}
	in := map[string]any{"QueueUrl": at, "MessageBody": string(m.body), "MessageAttributes": map[string]any{
		SignatureHeader: map[string]string{"DataType": "String", "StringValue": m.signature}}}
	if strings.HasSuffix(m.topic, ".fifo") {
		in["MessageGroupId"], in["MessageDeduplicationId"] = m.key, m.id
	}
	var out struct {
		ID string `json:"MessageId"`
	}
	if err := amazonCall(ctx, d.web, "AmazonSQS.SendMessage", "1.0", in, &out); err != nil {
		return err
	}
	if out.ID == "" {
		return errors.New("Amazon SQS did not say that it kept the message")
	}
	return nil
}

// sns still takes forms, and answers in XML.
type sns struct{ *web }

func (d *sns) do(ctx context.Context, form url.Values) error {
	form.Set("Version", "2010-03-31")
	_, _, err := d.raw(ctx, http.MethodPost, "/", "application/x-www-form-urlencoded", []byte(form.Encode()))
	return err
}

func (d *sns) check(ctx context.Context, topic string) error {
	return d.do(ctx, url.Values{"Action": {"GetTopicAttributes"}, "TopicArn": {topic}})
}

func (d *sns) send(ctx context.Context, m message) error {
	form := url.Values{"Action": {"Publish"}, "TopicArn": {m.topic}, "Message": {string(m.body)}, "MessageAttributes.entry.1.Name": {SignatureHeader},
		"MessageAttributes.entry.1.Value.DataType": {"String"}, "MessageAttributes.entry.1.Value.StringValue": {m.signature}}
	if strings.HasSuffix(m.topic, ".fifo") {
		form.Set("MessageGroupId", m.key)
		form.Set("MessageDeduplicationId", m.id)
	}
	return d.do(ctx, form)
}

type kinesis struct{ *web }

func (d *kinesis) check(ctx context.Context, topic string) error {
	return amazonCall(ctx, d.web, "Kinesis_20131202.DescribeStreamSummary", "1.1", map[string]any{"StreamName": topic}, nil)
}

func (d *kinesis) send(ctx context.Context, m message) error {
	body, err := m.sealed()
	if err != nil {
		return err
	}
	return amazonCall(ctx, d.web, "Kinesis_20131202.PutRecord", "1.1", map[string]any{"StreamName": m.topic, "PartitionKey": m.key, "Data": body}, nil)
}

type eventBridge struct{ *web }

func (d *eventBridge) check(ctx context.Context, topic string) error {
	return amazonCall(ctx, d.web, "AWSEvents.DescribeEventBus", "1.1", map[string]any{"Name": topic}, nil)
}

func (d *eventBridge) send(ctx context.Context, m message) error {
	body, err := m.sealed()
	if err != nil {
		return err
	}
	var out struct {
		Failed int `json:"FailedEntryCount"`
	}
	if err := amazonCall(ctx, d.web, "AWSEvents.PutEvents", "1.1", map[string]any{"Entries": []any{
		map[string]any{"EventBusName": m.topic, "Source": "vowtro", "DetailType": "Privacy request", "Detail": string(body)}}}, &out); err != nil {
		return err
	}
	if out.Failed > 0 {
		return errors.New("Amazon EventBridge did not take the event")
	}
	return nil
}

// pubsub finds the project in the place of the host, as BigQuery does.
type pubsub struct {
	*web
	project string
}

func openPubSub(n network, k Kind, dsn string) (postOffice, error) {
	a, err := n.readAddress(dsn, k, "endpoint")
	if err != nil {
		return nil, err
	}
	to := a
	if to.host, to.port, to.tls = "pubsub.googleapis.com", "443", "true"; a.options["endpoint"] != "" {
		e, err := url.Parse(a.options["endpoint"])
		if err != nil || !n.allowPrivate || e.Scheme != "http" {
			return nil, errors.New("another endpoint is only for tests, on an instance that may reach private addresses")
		}
		to.host, to.port, to.tls = e.Hostname(), e.Port(), ""
	}
	return func(context.Context) (postman, error) {
		w := n.web(to)
		if a.options["endpoint"] == "" {
			if w.token, err = googleToken(w, "https://www.googleapis.com/auth/pubsub"); err != nil {
				return nil, err
			}
		}
		return &pubsub{w, a.host}, nil
	}, nil
}

func (d *pubsub) path(topic string) string {
	return "/v1/projects/" + url.PathEscape(d.project) + "/topics/" + url.PathEscape(topic)
}

func (d *pubsub) check(ctx context.Context, topic string) error {
	return d.call(ctx, http.MethodGet, d.path(topic), nil, nil)
}

func (d *pubsub) send(ctx context.Context, m message) error {
	return d.call(ctx, http.MethodPost, d.path(m.topic)+":publish", map[string]any{"messages": []any{
		map[string]any{"data": m.body, "attributes": map[string]string{SignatureHeader: m.signature, "Vowtro-Id": m.id}}}}, nil)
}

// serviceBus signs in with the name and the key of a shared access policy.
type serviceBus struct{ *web }

func (d *serviceBus) allow(topic string) {
	at := url.QueryEscape(strings.ToLower("https://" + d.a.host + "/" + topic))
	until := strconv.FormatInt(time.Now().Add(10*time.Minute).Unix(), 10)
	mac := hmac.New(sha256.New, []byte(d.a.password))
	mac.Write([]byte(at + "\n" + until))
	d.headers["Authorization"] = "SharedAccessSignature sr=" + at + "&sig=" + url.QueryEscape(base64.StdEncoding.EncodeToString(mac.Sum(nil))) +
		"&se=" + until + "&skn=" + url.QueryEscape(d.a.user)
}

// check asks for the queue's description. A policy that may only send gets a refusal that says so, which proves enough.
func (d *serviceBus) check(ctx context.Context, topic string) error {
	d.allow(topic)
	_, _, err := d.raw(ctx, http.MethodGet, "/"+url.PathEscape(topic)+"?api-version=2021-05", "", nil)
	if r, ok := errors.AsType[*refused](err); ok && r.status == http.StatusUnauthorized && strings.Contains(string(r.body), "Manage") {
		return nil
	}
	return err
}

func (d *serviceBus) send(ctx context.Context, m message) error {
	d.allow(m.topic)
	properties, err := json.Marshal(map[string]string{"MessageId": m.id})
	if err != nil {
		return err
	}
	d.headers["BrokerProperties"], d.headers[SignatureHeader] = string(properties), `"`+m.signature+`"`
	_, _, err = d.raw(ctx, http.MethodPost, "/"+url.PathEscape(m.topic)+"/messages", "application/json", m.body)
	return err
}

// redisStream shares its connection with the store of keys.
type redisStream struct{ *redisDrawer }

func openRedisStream(n network, k Kind, dsn string) (postOffice, error) {
	open, err := openRedis(n, k, dsn)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) (postman, error) {
		d, err := open(ctx)
		if err != nil {
			return nil, err
		}
		return &redisStream{d.(*redisDrawer)}, nil
	}, nil
}

func (d *redisStream) check(ctx context.Context, topic string) error {
	kind, err := d.client.Type(ctx, topic).Result()
	if err == nil && kind == "none" {
		return fmt.Errorf("there is no stream %s yet; make it together with the group that reads it", topic)
	}
	if err == nil && kind != "stream" {
		return fmt.Errorf("%s is not a stream", topic)
	}
	return d.plain(err)
}

func (d *redisStream) send(ctx context.Context, m message) error {
	return d.plain(d.client.XAdd(ctx, &redis.XAddArgs{Stream: m.topic, Values: []any{"id", m.id, "signature", m.signature, "event", string(m.body)}}).Err())
}
