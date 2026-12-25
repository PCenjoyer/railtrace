package ledger

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	for _, s := range []string{"", "a/b", "ä", " ", "a\x00b", strings.Repeat("x", 65)} {
		if ValidID(s) {
			t.Errorf("accepted invalid ID %q", s)
		}
	}
	base := Event{strings.Repeat("Z", 64), "a_9.-", Authorize, 1_000_000_000_000, "GBP", math.MaxInt64}
	if err := Validate(base); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Event){
		func(e *Event) { e.ID = "" },
		func(e *Event) { e.Payment = "p p" },
		func(e *Event) { e.Kind = "void" },
		func(e *Event) { e.Amount = 0 },
		func(e *Event) { e.Amount = math.MinInt64 },
		func(e *Event) { e.Amount++ },
		func(e *Event) { e.Currency = "usd" },
		func(e *Event) { e.At = 0 },
	} {
		e := base
		change(&e)
		if Validate(e) == nil {
			t.Errorf("accepted invalid event %+v", e)
		}
	}
}

func TestEmptyReportUsesArrays(t *testing.T) {
	got, err := json.Marshal(Replay(nil))
	if err != nil || string(got) != `{"payments":[],"entries":[],"decisions":[],"balances":[]}` {
		t.Fatalf("unexpected empty report %s: %v", got, err)
	}
}

func TestSameTimeAndPartialAmounts(t *testing.T) {
	// Each tie-break matters. Capture "x" uses most of the hold before "y"
	// can consume it. Refunds do not reduce gross settlement capacity.
	input := []Event{
		{"a", "p", Settle, 60, "EUR", 1},
		{"b", "p", Refund, 20, "EUR", 1},
		{"c", "p", Release, 30, "EUR", 1},
		{"y", "p", Capture, 31, "EUR", 1},
		{"x", "p", Capture, 70, "EUR", 1},
		{"z", "p", Authorize, 100, "EUR", 1},
	}
	original := slices.Clone(input)
	r := Replay(input)
	if !slices.Equal(input, original) {
		t.Fatal("mutated caller's input")
	}
	assertDecisions(t, input, r, Applied, Applied, Applied, Rejected, Applied, Applied)
	want := []Payment{{"p", "EUR", 100, 70, 20, 60, 30}}
	if !slices.Equal(r.Payments, want) {
		t.Fatalf("payments: %+v", r.Payments)
	}
	entries := []Entry{
		{"z", "p", "memo_hold", "memo_offset", "EUR", 100},
		{"x", "p", "memo_offset", "memo_hold", "EUR", 70},
		{"x", "p", "processor_receivable", "merchant_payable", "EUR", 70},
		{"c", "p", "memo_offset", "memo_hold", "EUR", 30},
		{"b", "p", "merchant_payable", "cash", "EUR", 20},
		{"a", "p", "cash", "processor_receivable", "EUR", 60},
	}
	if !slices.Equal(r.Entries, entries) {
		t.Fatalf("entries: %+v", r.Entries)
	}
	balances := []Balance{
		{"cash", "EUR", 40},
		{"memo_hold", "EUR", 0},
		{"memo_offset", "EUR", 0},
		{"merchant_payable", "EUR", -50},
		{"processor_receivable", "EUR", 10},
	}
	if !slices.Equal(r.Balances, balances) {
		t.Fatalf("balances: %+v", r.Balances)
	}
}

func TestFirstValidDeliveryWinsBeforeSorting(t *testing.T) {
	input := []Event{
		{"a", "p", Authorize, 0, "USD", 1}, // Bad shape cannot reserve the ID.
		{"a", "p", Authorize, 50, "USD", 3},
		{"a", "q", Authorize, 70, "USD", 1}, // Earlier occurrence, later delivery.
		{"a", "p", Authorize, 50, "USD", 3},
		{"b", "p", Capture, 40, "USD", 2}, // Business rejection reserves the ID.
		{"b", "p", Capture, 40, "USD", 2},
		{"b", "p", Capture, 40, "USD", 4},
		{"c", "q", Refund, 40, "USD", 5},
	}
	r := Replay(input)
	assertDecisions(t, input, r, Rejected, Applied, Conflict, Duplicate, Rejected, Duplicate, Conflict, Rejected)
	if len(r.Entries) != 1 || !slices.Equal(r.Payments, []Payment{{"p", "USD", 50, 0, 0, 0, 0}}) {
		t.Fatalf("unexpected money movement: %+v", r)
	}
}

func TestRejectedEventsLeaveRemainingCapacityIntact(t *testing.T) {
	input := []Event{
		{"1", "p", Authorize, 100, "USD", 1},
		{"2", "p", Authorize, 100, "USD", 2},
		{"3", "p", Capture, 5, "EUR", 3},
		{"4", "p", Release, 10, "USD", 4},
		{"5", "p", Release, 91, "USD", 5},
		{"6", "p", Capture, 90, "USD", 6},
		{"7", "p", Refund, 30, "USD", 7},
		{"8", "p", Refund, 61, "USD", 8},
		{"9", "p", Refund, 60, "USD", 9},
		{"10", "p", Settle, 30, "USD", 10},
		{"11", "p", Settle, 61, "USD", 11},
		{"12", "p", Settle, 60, "USD", 12},
	}
	r := Replay(input)
	assertDecisions(t, input, r, Applied, Rejected, Rejected, Applied, Rejected, Applied,
		Applied, Rejected, Applied, Applied, Rejected, Applied)
	if !slices.Equal(r.Payments, []Payment{{"p", "USD", 100, 90, 90, 90, 10}}) {
		t.Fatalf("payment: %+v", r.Payments)
	}
	if len(r.Balances) != len(accountNames) {
		t.Fatalf("unexpected currency in balances: %+v", r.Balances)
	}
	for _, balance := range r.Balances {
		if balance.Amount != 0 {
			t.Errorf("nonzero closing balance: %+v", balance)
		}
	}
}

func TestOverflowRollsBackBothCaptureLegs(t *testing.T) {
	p := Payment{ID: "p", Currency: "USD", Authorized: 1}
	for _, initial := range []totals{{processorReceivable: math.MaxInt64}, {merchantPayable: math.MinInt64}} {
		j := journal{payments: map[string]Payment{"p": p}, balances: map[string]totals{"USD": initial}}
		if j.apply(Event{"e", "p", Capture, 1, "USD", 1}) == "" {
			t.Fatal("accepted overflowing capture")
		}
		if len(j.entries) != 0 || j.balances["USD"] != initial || j.payments["p"] != p {
			t.Fatal("overflow left a partial posting")
		}
	}
}

func assertDecisions(t *testing.T, events []Event, r Report, statuses ...string) {
	t.Helper()
	if len(r.Decisions) != len(events) || len(events) != len(statuses) {
		t.Fatalf("expected one decision per delivery, got %+v", r.Decisions)
	}
	for i, d := range r.Decisions {
		if d.ID != events[i].ID || d.Status != statuses[i] || (d.Reason == "") != (d.Status == Applied) {
			t.Errorf("decision %d: expected %s for %s, got %+v", i, statuses[i], events[i].ID, d)
		}
	}
}

func BenchmarkReplay(b *testing.B) {
	// 1,000 payments, one retried capture per payment, scrambled arrivals.
	events := make([]Event, 0, 6000)
	for i := range 1000 {
		id := strconv.Itoa(i)
		at := int64(i + 1)
		events = append(events,
			Event{"a" + id, id, Authorize, 100, "USD", at},
			Event{"c" + id, id, Capture, 90, "USD", at + 1},
			Event{"c" + id, id, Capture, 90, "USD", at + 1},
			Event{"l" + id, id, Release, 10, "USD", at + 2},
			Event{"r" + id, id, Refund, 10, "USD", at + 3},
			Event{"s" + id, id, Settle, 90, "USD", at + 4},
		)
	}
	rng := rand.New(rand.NewPCG(4, 2))
	rng.Shuffle(len(events), func(i, j int) { events[i], events[j] = events[j], events[i] })
	b.ReportAllocs()
	for b.Loop() {
		Replay(events)
	}
	b.ReportMetric(float64(len(events)), "deliveries/op")
}
