package sweep

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"railtrace/internal/ledger"
	"railtrace/internal/recon"
)

// serial deliberately does no partitioning, deduplication or heap merging.
func serial(in Input) Report {
	book := ledger.Replay(in.Events)
	review := recon.Compare(book.Payments, in.Lines)
	want := Report{
		Deliveries: len(in.Events) + len(in.Lines),
		Rows:       len(review.Rows), Totals: review.Totals, Top: []recon.Row{},
	}
	for _, d := range append(book.Decisions, review.Decisions...) {
		switch d.Status {
		case ledger.Rejected:
			want.Rejected++
		case ledger.Duplicate:
			want.Duplicates++
		case ledger.Conflict:
			want.Conflicts++
		}
	}
	hash := sha256.New()
	for _, r := range review.Rows {
		line, _ := json.Marshal(r)
		hash.Write(append(line, '\n'))
		if r.Status != "matched" {
			want.Top = append(want.Top, r)
		}
	}
	slices.SortFunc(want.Top, func(a, b recon.Row) int {
		return cmp.Or(
			cmp.Compare(max(b.Delta, -b.Delta), max(a.Delta, -a.Delta)),
			cmp.Compare(a.Currency, b.Currency),
			cmp.Compare(a.Payment, b.Payment),
		)
	})
	want.Top = want.Top[:min(10, len(want.Top))]
	want.Digest = hex.EncodeToString(hash.Sum(nil))
	return want
}

func TestSweepMatchesSerial(t *testing.T) {
	in := Generate(2000)
	// Malformed first deliveries cannot reserve an ID. A later invalid
	// payload with a reserved ID conflicts with its first valid delivery.
	e, l := in.Events[0], in.Lines[0]
	e.Amount, l.Amount = 0, 0
	in.Events = append([]ledger.Event{e}, append(in.Events, e)...)
	in.Lines = append([]recon.Line{l}, append(in.Lines, l)...)
	// Include a bank ID also used by the provider, plus a split payment.
	in.Lines = append(in.Lines,
		recon.Line{ID: e.ID, Payment: "unknown", Currency: "GBP", Amount: -100, At: 1},
		recon.Line{ID: "part", Payment: l.Payment, Currency: l.Currency, Amount: 100, At: 1},
	)
	before := Input{Events: slices.Clone(in.Events), Lines: slices.Clone(in.Lines)}
	want := serial(in)
	for _, workers := range []int{1, 2, 7, 16, 64} {
		t.Run(fmt.Sprint(workers), func(t *testing.T) {
			got, err := Run(t.Context(), in, workers)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, %v\nwant %+v", got, err, want)
			}
		})
	}
	if !reflect.DeepEqual(in, before) {
		t.Fatal("sweep mutated its input")
	}
}

func TestTieBreakingAndEmptyInputs(t *testing.T) {
	var ties Input
	for i := 19; i >= 0; i-- {
		currency := []string{"USD", "EUR", "GBP"}[i%3]
		id := fmt.Sprintf("p-%02d", i)
		ties.Lines = append(ties.Lines, recon.Line{
			ID: id, Payment: id, Currency: currency, Amount: int64(1 - 2*(i%2)), At: 1,
		})
	}
	for _, input := range []Input{{}, ties, {Events: Generate(3).Events}} {
		got, err := Run(t.Context(), input, MaxWorkers)
		want := serial(input)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, %v\nwant %+v", got, err, want)
		}
	}
}

func TestConcurrentSweepsShareReadOnlyInput(t *testing.T) {
	in := Generate(500)
	want := serial(in)
	for i := 1; i <= 5; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			got, err := Run(t.Context(), in, i)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("parallel sweep differs: %+v, %v", got, err)
			}
		})
	}
}

func TestGenerateSchedule(t *testing.T) {
	in := Generate(100)
	if !reflect.DeepEqual(in, Generate(100)) {
		t.Fatal("generation was not deterministic")
	}
	got, err := Run(t.Context(), in, 4)
	if err != nil || got.Deliveries != 400 || got.Duplicates != 2 || got.Conflicts != 2 ||
		got.Rejected != 1 || got.Rows != 101 || len(got.Top) != 9 {
		t.Fatalf("unexpected generated workload: %+v, %v", got, err)
	}
	for _, n := range []int{-1, MaxDeliveries/4 + 1} {
		in := Generate(n)
		if len(in.Events)+len(in.Lines) != 0 {
			t.Errorf("generated %d out-of-range payments", n)
		}
	}
}

func TestValidationAndCancellation(t *testing.T) {
	for _, n := range []int{-1, 0, MaxWorkers + 1} {
		if _, err := Run(t.Context(), Input{}, n); err == nil {
			t.Fatalf("accepted worker count %d", n)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := Run(ctx, Generate(100), 1); !errors.Is(err, context.Canceled) || !reflect.DeepEqual(got, Report{}) {
		t.Fatalf("unexpected canceled result: %+v, %v", got, err)
	}
}
