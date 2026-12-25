# Railtrace gRPC API

The `railtrace.v1.Railtrace` service shares the journal with the HTTP workbench.
Its plaintext listener supports reflection and the standard gRPC health service.
Keep the listener on loopback or inside a trusted private network. Anyone who
can reach it can submit evidence.

## Reproduce a $3.00 shortfall

Run these commands from the repository root with a fresh Compose database.
Wait for the app to start before running the client.

```sh
docker compose up -d --build app
go run ./cmd/railctl summary
go run ./cmd/railctl -rev 0 preview api/v1/payment.json
go run ./cmd/railctl -rev 0 append api/v1/payment.json
go run ./cmd/railctl rows
go run ./cmd/railctl trace order-1 USD
go run ./cmd/railctl -rev 0 summary
```

The processor settled 10,000 cents. The statement shows 9,700 cents.
Preview returns exposure of 300 cents without changing the journal.
After the append, the row at revision 1 is `short` with `delta = -300`.
The final command reads the empty state at revision 0. For a populated
database, use the revision from `summary` and choose fresh IDs for the sample.

The client defaults to `-addr 127.0.0.1:9090 -timeout 10s`. Put flags before
the command. A file ending in `.csv` is read as a bank statement. Other
files use the workbench's batch JSON format. The CLI converts input to
protobuf messages and uses the generated Go client. Output is protobuf JSON
with quoted 64-bit amounts. The `rows` command writes one JSON object per line.

## Contract

| Method | Behavior |
|---|---|
| `GetSummary` | Select a revision and return delivery counts, decisions and per-currency totals. |
| `Preview` | Compute a hypothetical summary on the current head. Its revision is the base revision. |
| `AppendBatch` | Submit a complete batch against the current head. Returns the committed revision. |
| `StreamRows` | Stream one immutable snapshot ordered by currency and payment ID. |
| `Trace` | Return the payment timeline and the effect of suppressing each delivery. More than 256 relevant deliveries yields `limited=true`. |

Omitting a read revision selects the latest head. Explicit zero means the empty
journal. Set `base_revision` on both preview and append, including the first
write. Messages are limited to 4 MiB and batches to 10,000 deliveries. Event
amounts are positive. Bank lines are signed. Timestamps are Unix seconds.
The [schema](railtrace.proto) defines each wire field.

An `ABORTED` result indicates a competing append. Fetch a fresh summary and
preview again before deciding to retry. Unknown payments and unavailable read
revisions return `NOT_FOUND`. Invalid fields return `INVALID_ARGUMENT`. After
`UNAVAILABLE` or a client timeout, check the journal before retrying. A write
may already have committed. Retrying against the same base cannot commit twice.

## Regenerate Go bindings

The generated Go files are checked in. To rebuild them, place `protoc` 33.5
and the two pinned Go plugins on your PATH, then run from the project root.

```sh
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.1
protoc --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative api/v1/railtrace.proto
go test ./internal/rpc ./cmd/railctl
```
