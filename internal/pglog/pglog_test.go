package pglog

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestChainAndOwnership(t *testing.T) {
	l := new(Log)
	want := []string{
		"e01193d7a1da45bc1a9fff2d20cc1995670e0c4cc6fe3ad84ba7e372cf3398d8",
		"706fead7dfd9c3d428d0de97ce549a6e9d2b3c3641c951916a4a1b7e892a5982",
	}
	for i, hash := range want {
		p := []byte(fmt.Sprintf("[%d]", i+1))
		r := l.remember(p, digest(l.head, p))
		if r.Hash != hash || r.Seq != uint64(i+1) {
			t.Fatalf("unexpected chain at %d: %+v", i, r)
		}
	}
	first := l.Records()
	first[0].Payload[0] = 'x'
	first[1].Hash = ""
	if next := l.Records(); string(next[0].Payload) != "[1]" || next[1].Hash != want[1] {
		t.Fatal("snapshot aliased journal")
	}
	for _, invalid := range [][]byte{nil, {'"', 0xff, '"'}, []byte("{}[]"), make([]byte, 8<<20+1)} {
		if valid(invalid) {
			t.Fatal("invalid payload accepted")
		}
	}
}

// Each integration test owns a fresh schema. Never run DDL against the
// caller's default schema, even when the DSN specifies a search path.
func testDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("RAILTRACE_TEST_DSN")
	if dsn == "" {
		t.Skip("set RAILTRACE_TEST_DSN to run PostgreSQL integration tests")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	admin, err := pgx.ConnectConfig(ctx, cfg.ConnConfig)
	if err != nil {
		t.Fatal(err)
	}
	schema := "railtrace_test_" + strings.ToLower(rand.Text())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		defer admin.Close(ctx)
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		return u.String()
	}
	return dsn + " search_path=" + schema
}

func openTest(t *testing.T, dsn string) *Log {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	l, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := l.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := l.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestPostgresOwnershipRestartAndCorruption(t *testing.T) {
	dsn := testDSN(t)
	l := openTest(t, dsn)
	ctx := t.Context()
	if other, err := Open(ctx, dsn); !errors.Is(err, ErrLocked) {
		if other != nil {
			other.Close()
		}
		t.Fatalf("expected writer exclusion, got %v", err)
	}
	for _, p := range []string{" [1]\n", "[2]"} {
		input := []byte(p)
		record, err := l.Append(input)
		if err != nil {
			t.Fatal(err)
		}
		input[0] = 'x'
		record.Payload[0] = 'y'
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(l.Ping(ctx), os.ErrClosed) {
		t.Fatal("closed writer is ready")
	}
	next := openTest(t, dsn)
	if got := next.Records(); !reflect.DeepEqual(got, l.Records()) || string(got[0].Payload) != " [1]\n" {
		t.Fatal("restart changed journal bytes")
	}
	if _, err := next.pool.Exec(ctx, "UPDATE railtrace_batches SET payload = $1 WHERE seq = 2", []byte("[3]")); err != nil {
		t.Fatal(err)
	}
	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
	corrupt, err := Open(ctx, dsn)
	if err == nil {
		corrupt.Close()
		t.Fatal("accepted corrupt chain")
	}
	if !strings.Contains(err.Error(), "revision 2") {
		t.Fatal(err)
	}
}

func TestPostgresLockLoss(t *testing.T) {
	l := openTest(t, testDSN(t))
	if _, err := l.writer.Exec(t.Context(), "SELECT pg_advisory_unlock_all()"); err != nil {
		t.Fatal(err)
	}
	if err := l.Ping(t.Context()); err == nil {
		t.Fatal("unlocked session is ready")
	}
	if _, err := l.Append([]byte("1")); err == nil {
		t.Fatal("appended without writer ownership")
	}
}

func TestPostgresOutboxInsertRollsBackBatch(t *testing.T) {
	l := openTest(t, testDSN(t))
	ctx := t.Context()
	if _, err := l.pool.Exec(ctx, "ALTER TABLE railtrace_outbox ADD CHECK (seq <> 1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Append([]byte("1")); err == nil || len(l.Records()) != 0 {
		t.Fatal("acknowledged rejected outbox insert")
	}
	var n int
	if err := l.pool.QueryRow(ctx, "SELECT count(*) FROM railtrace_batches").Scan(&n); err != nil || n != 0 {
		t.Fatalf("batch committed without outbox entry: count %d, err %v", n, err)
	}
}

func TestPostgresOutboxRetryAndIndependentWriter(t *testing.T) {
	dsn := testDSN(t)
	l := openTest(t, dsn)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first, err := l.Append([]byte("[1]"))
	if err != nil {
		t.Fatal(err)
	}
	retry := errors.New("broker unavailable")
	sent, err := l.PublishNext(ctx, func(ctx context.Context, seq uint64, hash string) error {
		if seq != first.Seq || hash != first.Hash {
			return errors.New("unexpected notification")
		}
		// The callback runs with the oldest row locked. A new append must
		// commit before this broker attempt returns.
		done := make(chan error, 1)
		go func() {
			_, err := l.Append([]byte("[2]"))
			done <- err
		}()
		select {
		case err := <-done:
			if err != nil {
				return err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
		return retry
	})
	if sent || !errors.Is(err, retry) {
		t.Fatalf("expected failed broker send, got %t %v", sent, err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	l = openTest(t, dsn)
	if n, err := l.Pending(ctx); err != nil || n != 2 {
		t.Fatalf("expected 2 pending after restart: %d %v", n, err)
	}
	for _, want := range l.Records() {
		sent, err := l.PublishNext(ctx, func(_ context.Context, seq uint64, hash string) error {
			if seq != want.Seq || hash != want.Hash {
				return fmt.Errorf("expected %d, got %d with hash %s", want.Seq, seq, hash)
			}
			return nil
		})
		if err != nil || !sent {
			t.Fatalf("send failed: %t %v", sent, err)
		}
	}
	if sent, err := l.PublishNext(ctx, nil); err != nil || sent {
		t.Fatalf("expected empty outbox: %t %v", sent, err)
	}
	if n, err := l.Pending(ctx); err != nil || n != 0 {
		t.Fatalf("expected no pending rows: %d %v", n, err)
	}
}
