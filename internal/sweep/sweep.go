// Package sweep replays independent payments in parallel for offline reconciliation.
// It retains a compact summary instead of a ledger of all generated postings.
package sweep

import (
	"context"
	"errors"
	"hash/fnv"
	"sync"

	"railtrace/internal/ledger"
	"railtrace/internal/recon"
)

const (
	MaxDeliveries = 2_000_000
	MaxWorkers    = 64
	shardCount    = 128
)

type Input struct {
	Events []ledger.Event `json:"events"`
	Lines  []recon.Line   `json:"lines"`
}

// Digest covers every reconciliation row, in currency/payment order, encoded
// by json.Encoder with a trailing LF per row. It excludes execution metadata.
type Report struct {
	Deliveries int           `json:"deliveries"`
	Rows       int           `json:"rows"`
	Duplicates int           `json:"duplicates"`
	Conflicts  int           `json:"conflicts"`
	Rejected   int           `json:"rejected"`
	Totals     []recon.Total `json:"totals"`
	Top        []recon.Row   `json:"top"`
	Digest     string        `json:"digest"`
}

// Run preserves delivery order within the separate event and bank ID namespaces.
// An invalid record is counted as rejected. A canceled run returns no partial report.
func Run(ctx context.Context, in Input, workers int) (Report, error) {
	if workers < 1 || workers > MaxWorkers {
		return Report{}, errors.New("workers must be between 1 and 64")
	}
	if len(in.Events) > MaxDeliveries-len(in.Lines) {
		return Report{}, errors.New("sweep exceeds 2000000 deliveries")
	}
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	report := Report{Deliveries: len(in.Events) + len(in.Lines), Totals: []recon.Total{}, Top: []recon.Row{}}
	events, err := partition(ctx, in.Events, ledger.Validate, &report,
		func(e ledger.Event) (string, string) { return e.ID, e.Payment })
	if err != nil {
		return Report{}, err
	}
	lines, err := partition(ctx, in.Lines, recon.Validate, &report,
		func(l recon.Line) (string, string) { return l.ID, l.Payment })
	if err != nil {
		return Report{}, err
	}

	jobs := make(chan int, shardCount)
	for i := range shardCount {
		if len(events[i])+len(lines[i]) > 0 {
			jobs <- i
		}
	}
	close(jobs)
	// Each job is the only writer to its result slot. No global booking lock.
	var parts [shardCount]partial
	var wg sync.WaitGroup
	for range min(workers, len(jobs)) {
		wg.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				payments, rejected := post(gather(in.Events, events[i]))
				if ctx.Err() != nil {
					return
				}
				r := recon.Compare(payments, gather(in.Lines, lines[i]))
				parts[i] = partial{r.Rows, r.Totals, rejected}
			}
		})
	}
	wg.Wait()
	if err := reduce(ctx, &report, parts[:]); err != nil {
		return Report{}, err
	}
	return report, nil
}

// Resolve ID reuse before routing by payment: a conflicting delivery may have
// a different payment key. Keep indices so only active shards copy the inputs.
func partition[T comparable](ctx context.Context, items []T, validate func(T) error,
	report *Report, keys func(T) (id, payment string)) ([shardCount][]int, error) {
	var shards [shardCount][]int
	seen := make(map[string]int, len(items))
	for i, item := range items {
		if i%256 == 0 && ctx.Err() != nil {
			return shards, ctx.Err()
		}
		id, payment := keys(item)
		if first, ok := seen[id]; ok {
			if item == items[first] {
				report.Duplicates++
			} else {
				report.Conflicts++
			}
			continue
		}
		if validate(item) != nil {
			report.Rejected++
			continue
		}
		seen[id] = i
		h := fnv.New32a()
		h.Write([]byte(payment))
		n := h.Sum32() % shardCount
		shards[n] = append(shards[n], i)
	}
	return shards, nil
}

func gather[T any](items []T, indices []int) []T {
	out := make([]T, len(indices))
	for i, idx := range indices {
		out[i] = items[idx]
	}
	return out
}

// Let entries, decisions and account balances go before starting comparison.
func post(events []ledger.Event) ([]ledger.Payment, int) {
	r := ledger.Replay(events)
	rejected := 0
	for _, d := range r.Decisions {
		if d.Status == ledger.Rejected {
			rejected++
		}
	}
	return r.Payments, rejected
}
