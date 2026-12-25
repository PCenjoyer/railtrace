package sweep

import (
	"container/heap"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"

	"railtrace/internal/recon"
)

type partial struct {
	rows     []recon.Row
	totals   []recon.Total
	rejected int
}

func reduce(ctx context.Context, report *Report, parts []partial) error {
	totals := make(map[string]recon.Total)
	var streams rowHeap
	for _, part := range parts {
		report.Rejected += part.rejected
		report.Rows += len(part.rows)
		if len(part.rows) > 0 {
			streams = append(streams, part.rows)
		}
		for _, t := range part.totals {
			sum := totals[t.Currency]
			sum.Currency = t.Currency
			sum.Matched += t.Matched
			sum.Exceptions += t.Exceptions
			sum.Expected += t.Expected
			sum.Actual += t.Actual
			sum.Exposure += t.Exposure
			totals[t.Currency] = sum
		}
	}
	for _, currency := range slices.Sorted(maps.Keys(totals)) {
		report.Totals = append(report.Totals, totals[currency])
	}

	// Merge already-sorted shard rows directly into the digest. The heap
	// holds at most 128 slice headers, with no second copy of the row set.
	heap.Init(&streams)
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	for i := 0; len(streams) > 0; i++ {
		if i%256 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		row := &streams[0][0]
		if err := enc.Encode(row); err != nil {
			return err
		}
		if row.Status != "matched" {
			report.Top = rank(report.Top, *row)
		}
		if len(streams[0]) == 1 {
			heap.Pop(&streams)
		} else {
			streams[0] = streams[0][1:]
			heap.Fix(&streams, 0)
		}
	}
	report.Digest = hex.EncodeToString(hash.Sum(nil))
	return ctx.Err()
}

// Equal absolute deltas retain the currency/payment order of the merge.
func rank(top []recon.Row, row recon.Row) []recon.Row {
	pos := 0
	for _, r := range top {
		if max(row.Delta, -row.Delta) > max(r.Delta, -r.Delta) {
			break
		}
		pos++
	}
	if pos < 10 {
		top = slices.Insert(top, pos, row)
		top = top[:min(10, len(top))]
	}
	return top
}

type rowHeap [][]recon.Row

func (h rowHeap) Len() int      { return len(h) }
func (h rowHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h rowHeap) Less(i, j int) bool {
	a, b := &h[i][0], &h[j][0]
	if a.Currency != b.Currency {
		return a.Currency < b.Currency
	}
	return a.Payment < b.Payment
}
func (h *rowHeap) Push(x any) { *h = append(*h, x.([]recon.Row)) }
func (h *rowHeap) Pop() any {
	last := len(*h) - 1
	out := (*h)[last]
	*h = (*h)[:last]
	return out
}
