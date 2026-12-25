package ledger

import (
	"maps"
	"slices"
	"strconv"
	"testing"
)

func FuzzReplay(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0, 0, 100, 1, 1, 0, 90, 2, 2, 0, 10, 3, 3, 0, 60, 4, 4, 0, 30, 5})
	f.Add([]byte{0, 1, 50, 1, 0, 2, 30, 1, 1, 1, 51, 2, 1, 2, 30, 2, 3, 2, 20, 2})
	f.Fuzz(func(t *testing.T, data []byte) {
		// Four bytes per event. Distinct event IDs make reversal unambiguous.
		kinds := [...]string{Authorize, Capture, Release, Refund, Settle, "unknown"}
		currencies := [...]string{"USD", "EUR", "GBP"}
		var events []Event
		for i := 0; i+4 <= len(data) && len(events) < 128; i += 4 {
			events = append(events, Event{
				ID:       strconv.Itoa(i),
				Kind:     kinds[data[i]%6],
				Payment:  strconv.Itoa(int(data[i+1] % 6)),
				Currency: currencies[data[i+1]%3],
				Amount:   int64(data[i+2]),
				At:       int64(data[i+3]),
			})
		}
		report := Replay(events)
		slices.Reverse(events)
		retried := Replay(slices.Concat(events, events))
		if !slices.Equal(report.Entries, retried.Entries) ||
			!slices.Equal(report.Payments, retried.Payments) ||
			!slices.Equal(report.Balances, retried.Balances) {
			t.Fatal("reordering and redelivery changed the journal")
		}

		// Independently derive account positions from gross payment totals.
		type key struct{ currency, account string }
		want := make(map[key]int64)
		for _, p := range report.Payments {
			hold := p.Authorized - p.Captured - p.Released
			if hold < 0 || p.Refunded > p.Captured || p.Settled > p.Captured {
				t.Fatalf("invalid payment state: %+v", p)
			}
			want[key{p.Currency, "cash"}] += p.Settled - p.Refunded
			want[key{p.Currency, "memo_hold"}] += hold
			want[key{p.Currency, "memo_offset"}] -= hold
			want[key{p.Currency, "merchant_payable"}] += p.Refunded - p.Captured
			want[key{p.Currency, "processor_receivable"}] += p.Captured - p.Settled
		}
		got := make(map[key]int64)
		for _, b := range report.Balances {
			got[key{b.Currency, b.Account}] = b.Amount
		}
		if !maps.Equal(got, want) {
			t.Fatalf("unreconciled accounts: got %v, want %v", got, want)
		}
	})
}
