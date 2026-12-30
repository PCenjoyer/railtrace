# Reproducing the sweep

The offline tool partitions payment histories into 128 logical shards. It resolves duplicate and conflicting IDs in delivery order first, because a conflicting ID can move between payment keys. A bounded worker pool reuses the same ledger and reconciliation rules as the interactive server. A heap merges sorted shards in currency/payment order, feeds a SHA-256 digest and retains the ten largest absolute discrepancies.

## Local measurements

One run per process on Windows amd64, Intel Core i7-13620H, 16 logical processors, Go 1.25.4. Five runs per configuration after a warm-up, alternating order. Wall-clock time covers partitioning, replay, reconciliation, reduction and the digest. It excludes process startup, synthetic input generation, JSON input and report output. No HTTP, disk journal, database or broker participated.

| Workers | Times in milliseconds, rounded | Median | Deliveries per second at median |
|---:|---|---:|---:|
| 1 | 1141, 1123, 1283, 873, 876 | 1123 ms | 891,000 |
| 16 | 807, 824, 628, 601, 525 | 628 ms | 1,593,000 |

The two medians differ by a factor of about 1.79. The shared machine was under varying load. The serial ID pass, merge and allocation overhead limit parallel speedup. One worker still uses all 128 shards.

Every report matched byte-for-byte. The deterministic dataset has 1,000,000 deliveries, 252,500 reconciliation rows, 22,500 exceptions, 5,000 duplicates, 5,000 conflicts and 2,500 rejected deliveries. The digest covers all rows as Go JSON with one trailing LF per row.

```text
2fca4a5dee50d91dcafa29f9fb5179a1758e96192a080a25900dd353c295e321
```

## Repeat

```sh
go build -o sweep ./cmd/sweep
./sweep -payments 250000 -workers 1 > one.json
./sweep -payments 250000 -workers 16 > many.json
cmp one.json many.json
```

On Windows use `bin\sweep.exe` and compare the two files with `Get-FileHash`. Timing goes to standard error. Redirect standard output with a UTF-8 capable shell. In Windows PowerShell 5.1 use `cmd /c "bin\sweep.exe -case pay-161606 > case.json"` so that redirection produces UTF-8.

## Data contract

`-input path.json` or `-input -` accepts a single object with `events` and `lines` arrays. Use the same records as [HTTP batches](api.md), omitting the label. Use trusted, well-formed JSON with distinct keys. Invalid deliveries count as rejected. Input is decoded into memory before the 2,000,000 delivery limit is checked. No streaming or cross-machine distribution is implied.

`-case PAYMENT` emits one labeled import batch. It preserves all deliveries for that payment and all competitors for those event and bank IDs, up to 256 deliveries. Competing payments can be incomplete. Only the requested payment's reconciliation state is preserved. The extracted file contains original data and should be handled accordingly.
