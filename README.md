# Railtrace

[![Test](https://github.com/PCenjoyer/railtrace/actions/workflows/test.yml/badge.svg)](https://github.com/PCenjoyer/railtrace/actions/workflows/test.yml)
[![Stack](https://github.com/PCenjoyer/railtrace/actions/workflows/stack.yml/badge.svg)](https://github.com/PCenjoyer/railtrace/actions/workflows/stack.yml)

**Find the payment that broke settlement. Rewind to the import that changed it. Replay the evidence without one delivery at a time.**

Railtrace is a Go service for comparing processor events to bank statements. A delayed capture can make a previously rejected settlement valid. Two deposits can carry different bank IDs and still look like the same payment. Railtrace keeps the original evidence, shows what each revision meant, and makes competing explanations testable.

[Run locally](#run-locally) · [Service stack](#service-stack) · [Million-delivery sweep](#million-delivery-sweep) · [API](docs/api.md) · [Failure drill](docs/operations.md)

![Railtrace reviewing one synthetic clearing day with six unresolved USD payments](docs/overview.png)

## Run locally

Use Go 1.25 or newer. The standalone command embeds its web assets and uses only the Go standard library. On Windows, double-click **Start demo.cmd** in the [release](https://github.com/PCenjoyer/railtrace/releases) or the checkout.

```sh
go run ./cmd/railtrace
```

Open [Railtrace in English](http://127.0.0.1:8080/?lang=en) or [по-русски](http://127.0.0.1:8080/?lang=ru). The interface starts in Russian. Use **RU / EN** to switch in place. The browser remembers the choice for that address. The default journal is temporary. For a persistent empty journal, start with `-data review.rtj`. Add `-demo` to seed a new file.

<details>
<summary>Русская версия · как начать</summary>

Откройте **Start demo.cmd** на Windows или выполните `go run ./cmd/railtrace`. В разделе **Сверка** выберите платёж **pay_84057**, чтобы сравнить результаты без каждой из двух банковских записей. Затем закройте карточку и выберите **Импорт → Пример задержанного зачисления → Проверить**. Нажмите **Загрузить**, чтобы сохранить новую версию. Предыдущий результат останется доступен на шкале версий.

![Сверка платежей в русской версии](docs/overview-ru.png)
</details>

### Investigate two different failures

1. Open **pay_84021**. At revision 2 the settlement has arrived, but the capture is missing. Revision 7 delivers the earlier capture. Replay now recognizes a $3,285.00 receivable settlement with no corresponding deposit.
2. Open **pay_84057**. The bank shows two $1,620.00 lines with distinct IDs. Suppressing either produces a match. Both are leads. Neither justifies deleting a transaction.
3. At the latest revision, choose **Import batch → Use delayed deposit example → Preview**. USD exposure drops from $6,926.89 to $3,641.89. Append it and rewind from revision 13 to 12. Both results are reproducible.

<details>
<summary>See the single-delivery experiments for pay_84057</summary>

![Five independent counterfactuals, two of which produce a match](docs/trace.png)
</details>

## Service stack

Run Docker Compose with Linux containers. The persistent service starts with an **empty** PostgreSQL database by default. It binds HTTP and gRPC to loopback on the host.

```sh
docker compose up -d --wait --build app
go run ./cmd/railctl -rev 0 preview examples/settlement.json
go run ./cmd/railctl -rev 0 append examples/settlement.json
go run ./cmd/railctl trace pay_split USD
docker compose exec -T app /railctl summary
```

A $90.50 settlement arrives as two bank lines worth $60.00 and $30.00. The HTTP console and gRPC client now show the same $0.50 shortfall. On an existing journal use its current revision and fresh IDs.

```mermaid
flowchart LR
  UI[Browser / CSV] --> HTTP[HTTP API]
  CLI[railctl] --> RPC[gRPC API]
  HTTP --> Lab[Revision store]
  RPC --> Lab
  Lab -->|one transaction| PG[(PostgreSQL journal + outbox)]
  PG -->|pending revisions| Relay[Publisher]
  Relay -->|sequence + hash| Kafka[Kafka]
  Kafka --> Warm[Replay consumer]
  Warm --> Redis[(Redis head cache)]
  Lab -->|read latest| Redis
  Lab -->|rebuild| Engine[Ledger + reconciliation]
```

| Component | Responsibility |
|---|---|
| [Ledger](internal/ledger) | Canonical event-time ordering, delivery decisions and double-entry postings using integer minor units |
| [Reconciliation](internal/recon) | Signed, split bank lines grouped by payment and currency. Absolute differences never cancel across rows |
| [Replay](internal/lab) | Historical revisions, optimistic append, private preview and counterfactual traces |
| [PostgreSQL](internal/pglog) | Session-scoped single-writer lock, verified journal and transactional outbox |
| [Kafka and Redis](internal/stream) | At-least-once notifications and a disposable projection keyed by revision hash |
| [gRPC](api/v1) | Typed writes, previews, summaries, payment traces and server-streamed rows |
| [Kubernetes](deploy/k8s) | Kustomize base and isolated kind overlay, readiness checks and single-writer rollout |
| [Monitoring](deploy/monitoring) | Prometheus metrics, Grafana dashboard and JSON service logs |

## Million-delivery sweep

```sh
go run ./cmd/sweep -payments 250000 -workers 16
go run ./cmd/sweep -payments 250000 -case pay-161606 > case.json
```

The first command generates a reproducible workload with retries, conflicting IDs, short deposits, currency mismatches and invalid transitions. The second extracts the largest discrepancy and its competing deliveries. Import the JSON in a fresh workbench, choose EUR and inspect **pay-161606**. The missing amount is €2,504.95. See [measurements and limitations](docs/performance.md).

## Verify

```sh
go vet ./...
go test -count=1 -cover ./...
go test -race ./...
go test ./internal/ledger -fuzz FuzzReplay -fuzztime 10s
docker compose run --build --rm integration
```

The race detector requires a supported platform and C toolchain. CI runs race checks on Linux, unit tests on Linux, Windows and macOS, plus real container integration and a disposable Kubernetes deployment.

**Operating boundary.** Use synthetic or de-identified data on a trusted machine. The included listeners have no user authentication or TLS. This is a reconciliation service with no ability to initiate payments. It models immediate refunds and gross settlement, omitting fees, FX and dispute timelines. Review the [design](docs/design.md) and [operating limits](docs/operations.md) before adapting it.
