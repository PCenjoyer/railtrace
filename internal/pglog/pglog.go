// Package pglog stores Railtrace batches and notification intents atomically in
// PostgreSQL. Each schema supports one primary app on a dedicated DB session.
package pglog

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"railtrace/internal/journal"
)

//go:embed migrations/001_journal.sql
var schemaSQL string

var ErrLocked = errors.New("railtrace already has a writer in this schema")

// Log serializes appends on writer. A separate pool handles potentially slow
// outbox delivery, leaving the writer free while a broker acknowledges a send.
type Log struct {
	mu      sync.Mutex
	writer  *pgx.Conn
	pool    *pgxpool.Pool
	records []journal.Record
	head    [sha256.Size]byte
	failed  error
}

// Open bootstraps the current schema and verifies all existing batches. Use
// direct connections or session pooling: a transaction pool cannot pin a lock.
func Open(ctx context.Context, dsn string) (*Log, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	writer, err := pgx.ConnectConfig(ctx, cfg.ConnConfig.Copy())
	if err != nil {
		return nil, err
	}
	l := &Log{writer: writer}
	if err := l.initialize(ctx, cfg); err != nil {
		l.Close()
		return nil, fmt.Errorf("open PostgreSQL journal: %w", err)
	}
	return l, nil
}

func (l *Log) initialize(ctx context.Context, cfg *pgxpool.Config) error {
	// Scope the two-part advisory key to Railtrace and the schema OID. Acquire
	// before running DDL so concurrent first starts do not race CREATE TABLE.
	var schema string
	var locked bool
	err := l.writer.QueryRow(ctx, `
		SELECT nspname, pg_try_advisory_lock(1381255729, oid::int)
		FROM pg_catalog.pg_namespace WHERE nspname = current_schema()`).Scan(&schema, &locked)
	if err != nil {
		return err
	}
	if !locked {
		return ErrLocked
	}
	// Pin both paths to the same namespace even if the DSN lists several.
	path := pgx.Identifier{schema}.Sanitize()
	cfg.ConnConfig.RuntimeParams["search_path"] = path
	if _, err := l.writer.Exec(ctx, "SET search_path TO "+path); err != nil {
		return err
	}
	if _, err := l.writer.Exec(ctx, schemaSQL); err != nil {
		return err
	}
	if err := l.load(ctx); err != nil {
		return err
	}
	l.pool, err = pgxpool.NewWithConfig(ctx, cfg)
	return err
}

func (l *Log) load(ctx context.Context) error {
	rows, err := l.writer.Query(ctx, `
		SELECT b.seq, b.payload, b.hash, o.seq IS NOT NULL
		FROM railtrace_batches b LEFT JOIN railtrace_outbox o USING (seq)
		ORDER BY b.seq`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var seq int64
		var payload, stored []byte
		var queued bool
		if err := rows.Scan(&seq, &payload, &stored, &queued); err != nil {
			return err
		}
		hash := digest(l.head, payload)
		if seq != int64(len(l.records))+1 || !valid(payload) || !bytes.Equal(stored, hash[:]) {
			return fmt.Errorf("invalid journal chain at revision %d", seq)
		}
		if !queued {
			return fmt.Errorf("missing outbox entry at revision %d", seq)
		}
		l.remember(payload, hash)
	}
	return rows.Err()
}

func valid(p []byte) bool {
	return len(p) <= 8<<20 && utf8.Valid(p) && json.Valid(p)
}

func digest(previous [sha256.Size]byte, payload []byte) [sha256.Size]byte {
	h := sha256.New()
	h.Write(previous[:])
	h.Write(payload)
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return sum
}

func (l *Log) remember(payload []byte, hash [sha256.Size]byte) journal.Record {
	r := journal.Record{
		Seq: uint64(len(l.records)) + 1, Payload: payload, Hash: hex.EncodeToString(hash[:]),
	}
	l.head = hash
	l.records = append(l.records, r)
	return r
}

// Records returns an owned snapshot, including after Close.
func (l *Log) Records() []journal.Record {
	l.mu.Lock()
	records := l.records
	l.mu.Unlock()
	out := make([]journal.Record, len(records))
	for i, r := range records {
		r.Payload = bytes.Clone(r.Payload)
		out[i] = r
	}
	return out
}

// checkWriter verifies the existing session lock without reacquiring it. A
// lost session must reopen and replay before it can assign a sequence again.
func (l *Log) checkWriter(ctx context.Context) error {
	if l.writer == nil {
		return os.ErrClosed
	}
	if l.failed != nil {
		return l.failed
	}
	var held bool
	if err := l.writer.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pg_catalog.pg_locks
			WHERE locktype = 'advisory' AND pid = pg_backend_pid() AND granted
			  AND classid = 1381255729 AND objsubid = 2 AND mode = 'ExclusiveLock'
			  AND objid = (SELECT oid FROM pg_catalog.pg_namespace WHERE nspname = current_schema())
		)`).Scan(&held); err != nil {
		return err
	}
	if !held {
		return errors.New("PostgreSQL writer lock lost")
	}
	return nil
}

// Ping checks the primary writer, not a replaceable pool connection.
func (l *Log) Ping(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.checkWriter(ctx)
}

// Append commits the batch and the intent to publish in the same transaction.
// On an uncertain commit, fail closed until the journal is reopened.
func (l *Log) Append(payload json.RawMessage) (journal.Record, error) {
	if !valid(payload) {
		return journal.Record{}, errors.New("expected UTF-8 JSON up to 8 MiB")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := l.checkWriter(ctx); err != nil {
		return journal.Record{}, err
	}
	seq := int64(len(l.records)) + 1
	hash := digest(l.head, payload)
	err := pgx.BeginFunc(ctx, l.writer, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO railtrace_batches (seq, payload, hash) VALUES ($1, $2, $3)`,
			seq, []byte(payload), hash[:]); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO railtrace_outbox (seq) VALUES ($1)", seq)
		return err
	})
	if err != nil {
		l.failed = fmt.Errorf("reopen PostgreSQL journal after failed append: %w", err)
		return journal.Record{}, l.failed
	}
	r := l.remember(bytes.Clone(payload), hash)
	r.Payload = bytes.Clone(r.Payload)
	return r, nil
}

// Close releases the session lock and drains the worker pool. Cancel the
// publisher context first so an in-flight broker call can finish promptly.
func (l *Log) Close() error {
	l.mu.Lock()
	w := l.writer
	l.writer = nil
	l.mu.Unlock()
	if w == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Wait for server-side unlock before a caller immediately reopens.
	_, _ = w.Exec(ctx, "SELECT pg_advisory_unlock_all()")
	err := w.Close(ctx)
	if l.pool != nil {
		l.pool.Close()
	}
	return err
}
