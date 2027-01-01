# HTTP contract

The workbench and the PostgreSQL service expose the same API. Requests use the local host name or a loopback IP. Use a port forward for Kubernetes. Keep the listener private. [gRPC API and CLI](../api/v1/README.md) cover the corresponding typed operations.

| Request | Result |
|---|---|
| `GET /healthz` | Revision and temporary journal flag |
| `GET /api/view?rev=12` | All batch metadata plus deliveries, decisions, payments, entries, balances and reconciliation through revision 12 |
| `GET /api/trace?payment=pay_84057&currency=USD&rev=12` | Payment history and independent single-delivery experiments |
| `GET /api/report.csv?rev=12` | All currencies, integer minor units, signed deltas and contributing bank IDs |
| `POST /api/preview?rev=12` | Private view after a proposed batch, no durable change |
| `POST /api/batches?rev=12` | Atomic append, HTTP 201 and the new revision |
| `GET /readyz` | Service only. Checks the live PostgreSQL writer lock |
| `GET /metrics` | Service only. Prometheus exposition format |

Use `/api/report.csv?lang=ru` to download Russian headers and statuses with a UTF-8 BOM. Omitting `lang` retains the original CSV format. Both exports preserve the same integer amounts, payment IDs and currency codes. Input CSV column names and API records are language-independent.

Omit the revision to read the latest state. Revision 0 is an empty journal. Both write endpoints **require** the current base revision. A stale base returns HTTP 409. Refresh, review the new state and preview again. Do not retry an uncertain write against a newer revision without checking history.

## Two inputs

Use `Content-Type: application/json` for a batch with a nonempty label (up to 80 UTF-8 bytes), plus events and/or statement lines. See [a complete example](../examples/settlement.json). With `Content-Type: text/csv`, send a raw statement body. The header columns may be reordered.

```csv
id,payment,currency,amount,at
bank_84021,pay_84021,USD,328500,1773864000
```

All amounts are minor units (100 = 1.00). Event amounts must be positive, bank amounts are signed and nonzero. The magnitude limit is 10¹² per delivery. Use USD, EUR or GBP. Time is positive Unix seconds through year 9999. IDs and payment references contain 1–64 ASCII letters, digits, periods, underscores or hyphens.

**Validation happens in two stages.** A malformed field prevents the entire import. A well-formed delivery can still be rejected by the payment state machine. That decision remains visible in the journal and can change under a later replay. Duplicate events and bank lines have separate ID namespaces. The first valid payload owns each ID. Exact retries are skipped. Different payloads under the same ID are conflicts.

## Try a round trip

These requests assume a new temporary demo. The report CSV is an export for review, with a different schema from statement input.

```sh
curl -fsS -H 'Content-Type: text/csv' --data-binary @examples/late-deposit.csv 'http://127.0.0.1:8080/api/preview?rev=12'
curl -fsS -H 'Content-Type: text/csv' --data-binary @examples/late-deposit.csv 'http://127.0.0.1:8080/api/batches?rev=12'
curl -fsS 'http://127.0.0.1:8080/api/trace?payment=pay_84021&currency=USD'
```

## Accounting rules

For each revision, reserve IDs in arrival order, then process unique events in timestamp order. Ties use the order below and finally the event ID. The ledger records debit-positive balances.

| Event | Rule | Debit | Credit |
|---|---|---|---|
| authorize | One authorization per payment | memo_hold | memo_offset |
| capture | Up to the remaining authorization | memo_offset and processor_receivable | memo_hold and merchant_payable |
| release | Up to the unused hold | memo_offset | memo_hold |
| refund | Up to captured less already refunded | merchant_payable | cash |
| settle | Up to captured less already settled | cash | processor_receivable |

A capture creates two balanced postings. Memo accounts never count as bank cash. Expected cash is gross settled less refunded. Statement cash is the sum of accepted signed lines. Delta is statement cash minus expected cash. Exposure is the sum of absolute row deltas by currency. A single bank-only line in the wrong currency cannot cover a missing payment in another currency.

An omitted delivery can make the whole cash row disappear. The trace returns `no_row` in that case. Only `matched` means a surviving row reconciles.
