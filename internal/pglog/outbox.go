package pglog

import (
	"context"
	"encoding/hex"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Pending returns the number of unacknowledged revisions, including in-flight sends.
func (l *Log) Pending(ctx context.Context) (int64, error) {
	var n int64
	err := l.pool.QueryRow(ctx,
		"SELECT count(*) FROM railtrace_outbox WHERE published_at IS NULL").Scan(&n)
	return n, err
}

// PublishNext sends the oldest pending revision. A false result with nil error
// means the queue was empty. If a crash follows broker acceptance but precedes
// the database commit, consumers may see the same sequence and hash again.
func (l *Log) PublishNext(ctx context.Context, send func(context.Context, uint64, string) error) (bool, error) {
	var sent bool
	err := pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		var seq int64
		var hash []byte
		// Waiting on the oldest row prevents concurrent relays from overtaking
		// a retry. Appends only insert new rows and do not take this lock.
		err := tx.QueryRow(ctx, `
			SELECT o.seq, b.hash
			FROM railtrace_outbox o JOIN railtrace_batches b USING (seq)
			WHERE o.published_at IS NULL ORDER BY o.seq LIMIT 1
			FOR UPDATE OF o`).Scan(&seq, &hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := send(ctx, uint64(seq), hex.EncodeToString(hash)); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx,
			"UPDATE railtrace_outbox SET published_at = clock_timestamp() WHERE seq = $1", seq)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errors.New("missing outbox row during acknowledgement")
		}
		sent = true
		return nil
	})
	return sent && err == nil, err
}
