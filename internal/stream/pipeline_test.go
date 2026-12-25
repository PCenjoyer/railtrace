package stream

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"

	"railtrace/internal/journal"
	"railtrace/internal/lab"
	"railtrace/internal/recon"
)

func testStore(t *testing.T, label string) *lab.Store {
	t.Helper()
	log, err := journal.Open(filepath.Join(t.TempDir(), "journal"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	s, err := lab.New(log)
	if err != nil {
		t.Fatal(err)
	}
	appendLine(t, s, label)
	return s
}

func appendLine(t *testing.T, s *lab.Store, label string) {
	t.Helper()
	n := s.Head()
	b := lab.Batch{Label: label, Lines: []recon.Line{
		{ID: label, Payment: "p", Currency: "USD", At: 1, Amount: 100},
	}}
	if _, err := s.Append(n, b); err != nil {
		t.Fatal(err)
	}
}

type testCache struct {
	getErr, setErr error
	onGet          func()
	key, value     string
}

func (c *testCache) Get(ctx context.Context, key string) *redis.StringCmd {
	if c.onGet != nil {
		c.onGet()
	}
	if c.getErr != nil {
		return redis.NewStringResult("", c.getErr)
	}
	if c.key != key {
		return redis.NewStringResult("", redis.Nil)
	}
	return redis.NewStringResult(c.value, nil)
}

func (c *testCache) Set(ctx context.Context, key string, value any, ttl time.Duration) *redis.StatusCmd {
	if c.setErr == nil {
		c.key, c.value = key, string(value.([]byte))
	}
	return redis.NewStatusResult("OK", c.setErr)
}

func (c *testCache) Close() error { return nil }

func TestReadThroughAndCorruption(t *testing.T) {
	s := testStore(t, "a")
	c := &testCache{}
	p := &Pipeline{Store: s, cache: c}
	check := func() {
		t.Helper()
		want, _ := s.View(1, nil)
		got, err := p.View(1, nil)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("cached view differs from replay: %+v, %v", got, err)
		}
	}
	check()
	if c.key != cacheKey(s.HeadHash()) || c.value == "" {
		t.Fatal("miss did not populate head key")
	}
	check()
	c.value = strings.ReplaceAll(c.value, `"actual":100`, `"actual":999`)
	check() // Still valid JSON, with a damaged amount.
	check()
	c.getErr = errors.New("offline")
	check()
	if got := p.Stats(); got != (Stats{Hits: 2, Misses: 3, Errors: 2}) {
		t.Fatalf("stats: %+v", got)
	}
}

func TestAppendDuringReadAndBypass(t *testing.T) {
	s := testStore(t, "a")
	c := &testCache{}
	p := &Pipeline{Store: s, cache: c}
	if _, err := p.View(1, nil); err != nil {
		t.Fatal(err)
	}
	c.onGet = func() { appendLine(t, s, "b") }
	v, err := p.View(1, nil)
	if err != nil || len(v.History) != 2 || len(v.Lines) != 1 || p.Stats().Hits != 0 {
		t.Fatalf("stale history: %+v, %v", v, err)
	}
	c.onGet = func() { t.Fatal("historical view or preview reached cache") }
	if _, err := p.View(1, nil); err != nil {
		t.Fatal(err)
	}
	preview, err := p.View(2, &lab.Batch{Label: "preview", Lines: v.Lines})
	if err != nil || !preview.Preview {
		t.Fatalf("preview: %+v, %v", preview, err)
	}
}

type testReader struct {
	commits int
}

func (r *testReader) FetchMessage(context.Context) (kafka.Message, error) {
	panic("unexpected fetch")
}
func (r *testReader) CommitMessages(context.Context, ...kafka.Message) error {
	r.commits++
	return nil
}
func (r *testReader) Close() error { return nil }

func TestCommitOnlyAfterWarmingOrObsolescence(t *testing.T) {
	s := testStore(t, "a")
	c := &testCache{setErr: errors.New("offline")}
	r := &testReader{}
	p := &Pipeline{Store: s, reader: r, cache: c}
	project := func(seq uint64, hash string) error {
		data, _ := json.Marshal(notice{Seq: seq, Hash: hash})
		return p.project(t.Context(), kafka.Message{Value: data})
	}
	first := s.HeadHash()
	if project(1, first) == nil || r.commits != 0 {
		t.Fatal("acknowledged failed cache write")
	}
	c.setErr = nil
	if project(2, first) == nil || project(1, strings.Repeat("a", 64)) == nil || r.commits != 0 {
		t.Fatal("acknowledged future or mismatched revision")
	}
	if project(1, first) != nil || r.commits != 1 || c.key != cacheKey(first) {
		t.Fatal("expected a warmed cache and committed offset")
	}
	appendLine(t, s, "b")
	c.setErr = errors.New("offline")
	if project(1, first) != nil || r.commits != 2 {
		t.Fatal("obsolete revision should not require Redis")
	}
}

// loopback injects a transient producer failure and a failed offset commit.
// The consumer must retry that commit before advancing to the next message.
type loopback struct {
	messages chan kafka.Message
	writes   int
	offsets  []int64
}

func (b *loopback) WriteMessages(ctx context.Context, messages ...kafka.Message) error {
	b.writes++
	if b.writes == 1 {
		return errors.New("broker unavailable")
	}
	m := messages[0]
	m.Offset = int64(b.writes - 2)
	select {
	case b.messages <- m:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *loopback) FetchMessage(ctx context.Context) (kafka.Message, error) {
	select {
	case m := <-b.messages:
		return m, nil
	case <-ctx.Done():
		return kafka.Message{}, ctx.Err()
	}
}

func (b *loopback) CommitMessages(ctx context.Context, messages ...kafka.Message) error {
	b.offsets = append(b.offsets, messages[0].Offset)
	if len(b.offsets) == 1 {
		return errors.New("commit failed")
	}
	return nil
}

func (b *loopback) Close() error { return nil }

func TestRunRetriesSameOffsetAndStops(t *testing.T) {
	s := testStore(t, "a")
	head := notice{Seq: 1, Hash: s.HeadHash()}
	queue := pending{head, head}
	b := &loopback{messages: make(chan kafka.Message, 2)}
	p := &Pipeline{Store: s, outbox: &queue, reader: b, writer: b, cache: &testCache{}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Run(ctx)
	}()
	for ctx.Err() == nil && (p.Stats().Published < 2 || p.Stats().Consumed < 2) {
		wait(ctx, 10*time.Millisecond)
	}
	cancel()
	<-done
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if got := p.Stats(); got != (Stats{Published: 2, Consumed: 2, Errors: 2}) ||
		!reflect.DeepEqual(b.offsets, []int64{0, 0, 1}) || len(queue) != 0 {
		t.Fatalf("stats %+v, offset attempts %v, pending %d", got, b.offsets, len(queue))
	}
}
