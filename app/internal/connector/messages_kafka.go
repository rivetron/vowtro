package connector

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl"
	"github.com/twmb/franz-go/pkg/sasl/aws"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"
	"golang.org/x/sync/errgroup"
)

type kafka struct {
	a     address
	c     *kgo.Client
	admin *kadm.Client
}

func openKafka(n network, k Kind, dsn string) (postOffice, error) {
	a, err := n.readAddress(dsn, k, "sasl")
	if err != nil {
		return nil, err
	}
	var how sasl.Mechanism
	if a.user != "" {
		switch a.options["sasl"] {
		case "", "plain":
			how = plain.Auth{User: a.user, Pass: a.password}.AsMechanism()
		case "scram-sha-256":
			how = scram.Auth{User: a.user, Pass: a.password}.AsSha256Mechanism()
		case "scram-sha-512":
			how = scram.Auth{User: a.user, Pass: a.password}.AsSha512Mechanism()
		case "aws-iam":
			how = aws.Auth{AccessKey: a.user, SecretKey: a.password}.AsManagedStreamingIAMMechanism()
		default:
			return nil, errors.New("sasl must be plain, scram-sha-256, scram-sha-512 or aws-iam")
		}
	}
	return func(ctx context.Context) (postman, error) {
		opts := []kgo.Opt{kgo.SeedBrokers(a.hostPort()), kgo.Dialer(n.secure(a)), kgo.ClientID("vowtro"), kgo.RequiredAcks(kgo.AllISRAcks()), kgo.DisableIdempotentWrite(),
			kgo.RecordDeliveryTimeout(20 * time.Second), kgo.RetryTimeout(20 * time.Second), kgo.UnknownTopicRetries(1)}
		if how != nil {
			opts = append(opts, kgo.SASL(how))
		}
		c, err := kgo.NewClient(opts...)
		if err != nil {
			return nil, a.plain(err)
		}
		d := &kafka{a, c, kadm.NewClient(c)}
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if err := c.Ping(ctx); err != nil {
			c.Close()
			return nil, d.plain(err)
		}
		return d, nil
	}, nil
}

func (d *kafka) close() { d.c.Close() }

func (d *kafka) plain(err error) error {
	switch {
	case errors.Is(err, kerr.SaslAuthenticationFailed), errors.Is(err, kerr.TopicAuthorizationFailed), errors.Is(err, kerr.ClusterAuthorizationFailed):
		return errors.New("the server refused this user; check the name, the password and its rights")
	}
	return d.a.plain(err)
}

func (d *kafka) topic(ctx context.Context, topic string) (kadm.TopicDetail, error) {
	all, err := d.admin.ListTopics(ctx, topic)
	if err != nil {
		return kadm.TopicDetail{}, d.plain(err)
	}
	t := all[topic]
	if errors.Is(t.Err, kerr.UnknownTopicOrPartition) || !all.Has(topic) {
		return t, fmt.Errorf("there is no topic %s, or this user may not see it", topic)
	}
	return t, d.plain(t.Err)
}

func (d *kafka) check(ctx context.Context, topic string) error {
	_, err := d.topic(ctx, topic)
	return err
}

func (d *kafka) send(ctx context.Context, m message) error {
	return d.plain(d.c.ProduceSync(ctx, &kgo.Record{Topic: m.topic, Key: []byte(m.key), Value: m.body,
		Headers: []kgo.RecordHeader{{Key: SignatureHeader, Value: []byte(m.signature)}, {Key: "Vowtro-Id", Value: []byte(m.id)}}}).FirstErr())
}

func (d *kafka) checkKeyed(ctx context.Context, topic string) error {
	if err := d.check(ctx, topic); err != nil {
		return err
	}
	all, err := d.admin.DescribeTopicConfigs(ctx, topic)
	if err != nil {
		return d.plain(err)
	}
	conf, err := all.On(topic, nil)
	if err != nil || conf.Err != nil {
		return d.plain(errors.Join(err, conf.Err))
	}
	for _, c := range conf.Configs {
		if c.Key == "cleanup.policy" && c.Value != nil && strings.Contains(*c.Value, "compact") {
			return nil
		}
	}
	return fmt.Errorf("the topic %s is not compacted, so Kafka never removes single records from it; let the topic's retention do it, or tell the services that read it", topic)
}

// holding lists the partitions in which the newest record for a key has a value. It reads the topic to its end as of now.
func (d *kafka) holding(ctx context.Context, topic, key string) ([]int32, error) {
	t, err := d.topic(ctx, topic)
	if err != nil {
		return nil, err
	}
	starts, err := d.admin.ListStartOffsets(ctx, topic)
	if err == nil {
		err = starts.Error()
	}
	if err != nil {
		return nil, d.plain(err)
	}
	ends, err := d.admin.ListEndOffsets(ctx, topic)
	if err == nil {
		err = ends.Error()
	}
	if err != nil {
		return nil, d.plain(err)
	}
	held := make([]atomic.Bool, len(t.Partitions))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	parts := t.Partitions.Sorted()
	for i, p := range parts {
		from, ok1 := starts.Lookup(topic, p.Partition)
		to, ok2 := ends.Lookup(topic, p.Partition)
		if !ok1 || !ok2 || p.Leader < 0 {
			return nil, fmt.Errorf("partition %d of %s cannot be read just now", p.Partition, topic)
		}
		g.Go(func() error {
			return d.read(ctx, t, p, from.Offset, to.Offset, func(r *kgo.Record) {
				if string(r.Key) == key {
					held[i].Store(r.Value != nil)
				}
			})
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	var out []int32
	for i, p := range parts {
		if held[i].Load() {
			out = append(out, p.Partition)
		}
	}
	return out, nil
}

// read visits every record of one partition. The usual consumer cannot say when it has reached the end of a compacted
// topic, and "nothing left" has to be certain here.
func (d *kafka) read(ctx context.Context, t kadm.TopicDetail, p kadm.PartitionDetail, from, to int64, visit func(*kgo.Record)) error {
	unpack := kgo.DefaultDecompressor()
	for tries := 0; from < to; {
		req := kmsg.NewPtrFetchRequest()
		req.MaxWaitMillis, req.MinBytes, req.MaxBytes = 1000, 1, 16<<20
		rt := kmsg.NewFetchRequestTopic()
		rt.Topic, rt.TopicID = t.Topic, t.ID
		rp := kmsg.NewFetchRequestTopicPartition()
		rp.Partition, rp.FetchOffset, rp.PartitionMaxBytes, rp.CurrentLeaderEpoch = p.Partition, from, 16<<20, -1
		rt.Partitions = append(rt.Partitions, rp)
		req.Topics = append(req.Topics, rt)
		answer, err := d.c.Broker(int(p.Leader)).RetriableRequest(ctx, req)
		if err != nil {
			return d.plain(err)
		}
		res := answer.(*kmsg.FetchResponse)
		if err := kerr.ErrorForCode(res.ErrorCode); err != nil {
			return d.plain(err)
		}
		if len(res.Topics) != 1 || len(res.Topics[0].Partitions) != 1 {
			return errors.New("the server left the partition out of its answer")
		}
		got, next := kgo.ProcessFetchPartition(kgo.ProcessFetchPartitionOpts{Offset: from, Topic: t.Topic, Partition: p.Partition}, &res.Topics[0].Partitions[0], unpack, nil)
		if got.Err != nil {
			return d.plain(got.Err)
		}
		for _, r := range got.Records {
			visit(r)
		}
		if next > from {
			from, tries = next, 0
			continue
		}
		if tries++; tries > 5 {
			return fmt.Errorf("partition %d of %s stopped answering before its end", p.Partition, t.Topic)
		}
	}
	return nil
}

func (d *kafka) count(ctx context.Context, topic, key string) (int, error) {
	held, err := d.holding(ctx, topic, key)
	return len(held), err
}

// erase writes an empty record under the person's key. Kafka then drops the earlier ones when it compacts the topic.
func (d *kafka) erase(ctx context.Context, topic, key string) (int, error) {
	held, err := d.holding(ctx, topic, key)
	if err != nil {
		return 0, err
	}
	for i, p := range held {
		// The company's own code chose the partition, and only a record in the same one replaces the others.
		req := &kgo.Record{Topic: topic, Partition: p, Key: []byte(key)}
		if err := d.sendTo(ctx, req); err != nil {
			return i, err
		}
	}
	return len(held), nil
}

func (d *kafka) sendTo(ctx context.Context, r *kgo.Record) error {
	opts := append(d.c.Opts(), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	c, err := kgo.NewClient(opts...)
	if err != nil {
		return d.plain(err)
	}
	defer c.Close()
	return d.plain(c.ProduceSync(ctx, r).FirstErr())
}
