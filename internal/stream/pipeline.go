// Package stream publishes journal revisions to Kafka and projects the
// current revision into Redis. Both are optional to serving a local replay.
package stream

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"

	"railtrace/internal/lab"
)

// Outbox acknowledges the oldest pending revision only when send succeeds.
// A crash between Kafka's acknowledgement and that update can cause redelivery.
type Outbox interface {
	PublishNext(ctx context.Context, send func(context.Context, uint64, string) error) (bool, error)
}

type producer interface {
	WriteMessages(context.Context, ...kafka.Message) error
	Close() error
}

type consumer interface {
	FetchMessage(context.Context) (kafka.Message, error)
	CommitMessages(context.Context, ...kafka.Message) error
	Close() error
}

type cache interface {
	Get(context.Context, string) *redis.StringCmd
	Set(context.Context, string, any, time.Duration) *redis.StatusCmd
	Close() error
}

type Pipeline struct {
	*lab.Store
	outbox Outbox
	writer producer
	reader consumer
	config kafka.ReaderConfig
	cache  cache

	published, consumed, hits, misses, failures atomic.Uint64
}

type Stats struct {
	Published uint64 `json:"published"`
	Consumed  uint64 `json:"consumed"`
	Hits      uint64 `json:"hits"`
	Misses    uint64 `json:"misses"`
	Errors    uint64 `json:"errors"`
}

func (p *Pipeline) Stats() Stats {
	return Stats{
		Published: p.published.Load(), Consumed: p.consumed.Load(),
		Hits: p.hits.Load(), Misses: p.misses.Load(), Errors: p.failures.Load(),
	}
}

// New connects to a dedicated single-partition topic and a private Redis
// endpoint. Use plaintext addresses only on an isolated local network.
func New(store *lab.Store, outbox Outbox, brokers []string, topic string, redisAddr string) *Pipeline {
	return &Pipeline{
		Store: store, outbox: outbox,
		writer: &kafka.Writer{
			Addr: kafka.TCP(brokers...), Topic: topic, AllowAutoTopicCreation: true,
			Balancer:     kafka.BalancerFunc(func(kafka.Message, ...int) int { return 0 }),
			RequiredAcks: kafka.RequireAll, BatchSize: 1, MaxAttempts: 2,
			WriteTimeout: 2 * time.Second, ReadTimeout: 2 * time.Second,
		},
		config: kafka.ReaderConfig{
			Brokers: brokers, Topic: topic, GroupID: "railtrace-view-v1-" + topic,
			StartOffset: kafka.FirstOffset, CommitInterval: 0, QueueCapacity: 8,
			MaxWait: 500 * time.Millisecond, JoinGroupBackoff: time.Second,
			Dialer:                &kafka.Dialer{Timeout: 3 * time.Second},
			WatchPartitionChanges: true, PartitionWatchInterval: 5 * time.Second,
		},
		cache: redis.NewClient(&redis.Options{
			Addr: redisAddr, MaxRetries: -1, DialerRetries: 1, ContextTimeoutEnabled: true,
			DialTimeout: cacheTimeout, ReadTimeout: cacheTimeout, WriteTimeout: cacheTimeout,
			PoolTimeout: cacheTimeout,
		}),
	}
}

// Run starts one publisher and one consumer. Cancel ctx and wait for Run to
// return before closing the clients. The caller owns the store and outbox.
func (p *Pipeline) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { p.publish(ctx) })
	wg.Go(func() { p.consume(ctx) })
	wg.Wait()
}

func (p *Pipeline) Close() error {
	var err error
	if p.reader != nil {
		err = p.reader.Close()
	}
	return errors.Join(err, p.writer.Close(), p.cache.Close())
}

type notice struct {
	Seq  uint64 `json:"seq"`
	Hash string `json:"hash"`
}

func (p *Pipeline) send(ctx context.Context, seq uint64, hash string) error {
	payload, err := json.Marshal(notice{Seq: seq, Hash: hash})
	if err != nil {
		return err
	}
	return p.writer.WriteMessages(ctx, kafka.Message{Key: []byte(hash), Value: payload})
}

func (p *Pipeline) publish(ctx context.Context) {
	var delay time.Duration
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
		sent, err := p.outbox.PublishNext(attempt, p.send)
		cancel()
		if err != nil {
			delay = p.retry(ctx, "publish", delay, err)
			continue
		}
		delay = 0
		if sent {
			p.published.Add(1)
		} else {
			wait(ctx, 250*time.Millisecond)
		}
	}
}

func (p *Pipeline) consume(ctx context.Context) {
	var delay time.Duration
	// NewReader joins the group immediately. On a brand-new topic Kafka
	// can finalize an empty assignment before partition zero has a leader.
	// Let the publisher create the topic and defer the join until it exists.
	for i := 0; p.reader == nil && ctx.Err() == nil; i++ {
		cfg := p.config
		probe, cancel := context.WithTimeout(ctx, 3*time.Second)
		_, err := cfg.Dialer.LookupLeader(probe, "tcp", cfg.Brokers[i%len(cfg.Brokers)], cfg.Topic, 0)
		cancel()
		if err != nil {
			delay = p.retry(ctx, "discover partition", delay, err)
			continue
		}
		p.reader = kafka.NewReader(cfg)
	}
	delay = 0
	for ctx.Err() == nil {
		msg, err := p.reader.FetchMessage(ctx)
		if err != nil {
			delay = p.retry(ctx, "fetch", delay, err)
			continue
		}
		delay = 0
		// Kafka commits the entire prefix through the acknowledged offset.
		// Do not fetch a later record while this one is still outstanding.
		for ctx.Err() == nil {
			if err := p.project(ctx, msg); err != nil {
				delay = p.retry(ctx, "project", delay, err)
				continue
			}
			p.consumed.Add(1)
			delay = 0
			break
		}
	}
}

func (p *Pipeline) project(ctx context.Context, msg kafka.Message) error {
	var n notice
	if err := json.Unmarshal(msg.Value, &n); err != nil {
		return err
	}
	if _, err := hex.DecodeString(n.Hash); err != nil || len(n.Hash) != 64 || n.Seq == 0 {
		return errors.New("invalid Kafka revision")
	}
	head := p.Head()
	switch {
	case n.Seq > uint64(head):
		return errors.New("waiting for journal revision")
	case n.Seq == uint64(head):
		if p.HeadHash() != n.Hash {
			return errors.New("Kafka and journal revision hashes differ")
		}
		v, err := p.Store.View(head, nil)
		if err != nil {
			return err
		}
		if err := p.save(ctx, n.Hash, v); err != nil {
			return err
		}
	}
	// Older revisions need no warming. A duplicate head just rewrites
	// the same content-addressed key with the same deterministic view.
	commit, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return p.reader.CommitMessages(commit, msg)
}

func (p *Pipeline) retry(ctx context.Context, operation string, delay time.Duration, err error) time.Duration {
	if ctx.Err() != nil {
		return 0
	}
	p.failures.Add(1)
	if delay == 0 {
		slog.Warn("stream operation failed, retrying", "operation", operation, "error", err)
	}
	delay = min(5*time.Second, max(100*time.Millisecond, delay*2))
	wait(ctx, delay)
	return delay
}

func wait(ctx context.Context, delay time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(delay):
	}
}
