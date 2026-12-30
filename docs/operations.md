# Operations and failure drill

## Choose a storage mode

| Executable | Persistence | Intended use |
|---|---|---|
| `railtrace` | Temporary demo or a local `.rtj` file with `-data` | Single-user investigation |
| `railtraced` | PostgreSQL with a transactional outbox | Private HTTP and gRPC service |
| `railctl` | None | Typed gRPC client |
| `sweep` | None | Offline, bounded parallel reconciliation |

Each desktop file records framed JSON with a length, its complement and a hash chained to the previous frame. Reopening truncates a torn final frame. Corrupt complete frames fail verification. PostgreSQL stores the serialized batch as bytes with a separate chain of hashes. Neither chain proves authenticity or detects removal of a valid suffix without an external trusted checkpoint.

### Server configuration

The Compose file starts a single-node Kafka KRaft broker, PostgreSQL 17, Redis 7 and the Go app. Only the application ports are forwarded to host loopback. The app container has a read-only filesystem and runs as an unprivileged user.

| Variable | Meaning |
|---|---|
| RAILTRACE_DSN | Required PostgreSQL DSN when running the daemon directly |
| RAILTRACE_KAFKA | Comma-separated bootstrap addresses |
| RAILTRACE_TOPIC | Dedicated single-partition topic, default `railtrace.revisions.v1` |
| RAILTRACE_REDIS | Redis host and port |
| RAILTRACE_HTTP, RAILTRACE_GRPC | Bind addresses for the daemon |
| RAILTRACE_HTTP_PORT, RAILTRACE_GRPC_PORT | Compose host ports, default 8080 and 9090 |
| RAILTRACE_SEED | Set to `true` for synthetic data on an empty journal only |
| RAILTRACE_PG_PASSWORD | Local Compose database password. Use a URL-safe value before first startup |

The Compose defaults are disposable development credentials. The Kubernetes sandbox uses ephemeral volumes. See [the deployment notes](../deploy/k8s/README.md) and [monitoring setup](../deploy/monitoring/README.md).

## Reproduce a dependency outage

Use a **fresh, isolated** Compose project with free ports. The commands below run in a POSIX shell. Keep the same environment throughout the drill.

```sh
export RAILTRACE_SEED=true
docker compose -p railtrace-drill up -d --wait --build app
docker compose -p railtrace-drill exec -T app /railctl summary
docker compose -p railtrace-drill stop kafka redis
go run ./cmd/railctl -rev 12 append examples/late-deposit.csv
curl -fsS http://127.0.0.1:8080/metrics
docker compose -p railtrace-drill start kafka redis
```

1. During the outage the app can accept revision 13. The PostgreSQL outbox shows one pending notice. Reading the head falls back to local replay.
2. Poll `/metrics` until the pending gauge returns to zero and the consumer catches up. The publisher marks a revision sent only after Kafka acknowledges it. A crash between those steps can produce duplicates.
3. Restart the app and compare the two revisions. Counters reset on process restart. Journal contents survive.

```sh
docker compose -p railtrace-drill restart app
go run ./cmd/railctl summary
go run ./cmd/railctl -rev 12 summary
docker compose -p railtrace-drill down
```

On the seeded journal the expected USD exposure is 364189 cents at revision 13 and 692689 at revision 12. The Redis projection expires after ten minutes. Previews and historical reads bypass it. A failed projection blocks its Kafka offset until retry, preserving order. Investigate sustained stream errors and mismatched head hashes. Use a dedicated topic per journal, including after a restore.

## Boundaries and recovery

- One writer owns a PostgreSQL session-level advisory lock per schema. Direct connections or session pooling are required. The server checks its lock and exits if the session fails. Restart with the same database to replay committed evidence. A Kubernetes rollout uses Recreate to release the lock before starting its successor.
- The interactive store has limits of 500 imports, 50,000 deliveries overall, 10,000 per import, 4 MiB HTTP bodies and 2⁵²−1 cumulative gross minor units. A trace examines at most 256 related deliveries. Normal reads replay a snapshot in memory or serve the verified current cache entry.
- Use [sweep](performance.md) for larger offline workloads. The service does not provide active-active writes, continuous archival or unlimited retention.
- Kafka and Redis are private plaintext dependencies. The web service and gRPC listener have no identity layer. Keep the stack isolated. For external operation, plan authentication and authorization, transport protection, data retention, tested backups, secret rotation and independent audit checkpoints. Use synthetic data for this setup.
