package stream

import (
	"context"
	"crypto/rand"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"
)

type pending []notice

func (q *pending) PublishNext(ctx context.Context, send func(context.Context, uint64, string) error) (bool, error) {
	if len(*q) == 0 {
		return false, nil
	}
	n := (*q)[0]
	if err := send(ctx, n.Seq, n.Hash); err != nil {
		return false, err
	}
	*q = (*q)[1:]
	return true, nil
}

// TestKafkaRedis uses a fresh topic and a unique journal head per invocation.
// The broker must allow topic creation with a single default partition.
func TestKafkaRedis(t *testing.T) {
	broker, addr := os.Getenv("RAILTRACE_TEST_KAFKA"), os.Getenv("RAILTRACE_TEST_REDIS")
	if broker == "" || addr == "" {
		t.Skip("set RAILTRACE_TEST_KAFKA and RAILTRACE_TEST_REDIS to run the integration test")
	}
	topic := "railtrace-test-" + rand.Text()
	brokers := strings.Split(broker, ",")
	s := testStore(t, topic)
	first := notice{Seq: 1, Hash: s.HeadHash()}
	appendLine(t, s, "second")
	head := notice{Seq: 2, Hash: s.HeadHash()}
	queue := pending{first, head, head} // Obsolete event followed by a redelivery.
	p := New(s, &queue, brokers, topic, addr)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
		if err := p.Close(); err != nil {
			t.Error(err)
		}
		client := kafka.Client{Addr: kafka.TCP(brokers...), Timeout: 3 * time.Second}
		if _, err := client.DeleteTopics(t.Context(), &kafka.DeleteTopicsRequest{Topics: []string{topic}}); err != nil {
			t.Logf("temporary topic cleanup: %v", err)
		}
	}()

	for p.Stats().Consumed < 3 || p.Stats().Published < 3 {
		if ctx.Err() != nil {
			t.Fatalf("pipeline did not catch up: %+v", p.Stats())
		}
		wait(ctx, 100*time.Millisecond)
	}
	view, err := p.View(2, nil)
	want, _ := s.View(2, nil)
	if err != nil || !reflect.DeepEqual(view, want) || p.Stats().Hits != 1 {
		t.Fatalf("expected a Redis hit reproducing the current head: %+v, %v", p.Stats(), err)
	}
}
