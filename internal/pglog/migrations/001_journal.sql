-- Exact JSON bytes are part of the digest. JSONB would rewrite the payload.
CREATE TABLE IF NOT EXISTS railtrace_batches (
    seq         bigint PRIMARY KEY CHECK (seq > 0),
    payload     bytea NOT NULL CHECK (octet_length(payload) BETWEEN 1 AND 8388608),
    hash        bytea NOT NULL CHECK (octet_length(hash) = 32),
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- Only the delivery status is mutable. The message references immutable data.
CREATE TABLE IF NOT EXISTS railtrace_outbox (
    seq          bigint PRIMARY KEY REFERENCES railtrace_batches(seq),
    published_at timestamptz
);

CREATE INDEX IF NOT EXISTS railtrace_outbox_pending
    ON railtrace_outbox (seq) WHERE published_at IS NULL;
