package recon

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"railtrace/internal/ledger"
)

func TestCompare(t *testing.T) {
	payments := []ledger.Payment{
		{ID: "split", Currency: "USD", Settled: 500, Refunded: 50},
		{ID: "pending", Currency: "USD", Captured: 800},
		{ID: "extra", Currency: "USD", Settled: 100},
		{ID: "gap", Currency: "USD", Settled: 700},
		{ID: "wrong", Currency: "EUR", Settled: 120},
		{ID: "refund", Currency: "GBP", Refunded: 180},
	}
	lines := []Line{
		{"b", "split", "USD", 300, 11},
		{"c", "split", "USD", -50, 12},
		{"a", "split", "USD", 200, 10},
		{"d", "extra", "USD", 120, 10},
		{"e", "gap", "USD", 680, 10},
		{"f", "wrong", "GBP", 120, 10},
		{"g", "refund", "GBP", -180, 10},
	}
	wantRows := []Row{
		{"wrong", "EUR", "missing", 120, 0, -120, []string{}},
		{"refund", "GBP", "matched", -180, -180, 0, []string{"g"}},
		{"wrong", "GBP", "bank_only", 0, 120, 120, []string{"f"}},
		{"extra", "USD", "over", 100, 120, 20, []string{"d"}},
		{"gap", "USD", "short", 700, 680, -20, []string{"e"}},
		{"split", "USD", "matched", 450, 450, 0, []string{"a", "b", "c"}},
	}
	wantTotals := []Total{
		{"EUR", 120, 0, 120, 0, 1},
		{"GBP", -180, -60, 120, 1, 1},
		{"USD", 1250, 1250, 40, 1, 2},
	}
	for range 2 {
		got := Compare(payments, lines)
		if !reflect.DeepEqual(got.Rows, wantRows) {
			t.Errorf("rows: got %+v, want %+v", got.Rows, wantRows)
		}
		if !slices.Equal(got.Totals, wantTotals) {
			t.Errorf("totals: got %+v, want %+v", got.Totals, wantTotals)
		}
		slices.Reverse(payments)
		slices.Reverse(lines)
	}
}

func TestZeroNet(t *testing.T) {
	// A reversal against an unknown reference still needs investigation.
	payments := []ledger.Payment{{ID: "known", Currency: "USD", Settled: 50, Refunded: 50}}
	lines := []Line{
		{"a", "known", "USD", 50, 1}, {"b", "known", "USD", -50, 2},
		{"c", "unknown", "USD", 50, 1}, {"d", "unknown", "USD", -50, 2},
	}
	got := Compare(payments, lines)
	if len(got.Rows) != 2 || got.Rows[0].Status != "matched" || got.Rows[1].Status != "bank_only" {
		t.Fatalf("unexpected zero-net statuses: %+v", got.Rows)
	}
	if !slices.Equal(got.Totals, []Total{{Currency: "USD", Matched: 1, Exceptions: 1}}) {
		t.Fatalf("unexpected totals: %+v", got.Totals)
	}
}

func TestFirstValidBankLineWins(t *testing.T) {
	first := Line{"bank-1", "p", "EUR", 75, 5}
	lines := []Line{
		{"bank-1", "p", "EUR", 0, 4},
		first, first,
		{"bank-1", "p", "USD", 200, 1},
		{"bank-1", "p", "EUR", 75, 1},
		first,
	}
	got := Compare(nil, lines)
	if len(got.Rows) != 1 || got.Rows[0].Actual != 75 || len(got.Rows[0].Lines) != 1 {
		t.Fatalf("duplicate cash: %+v", got.Rows)
	}
	want := []string{"rejected", "applied", "duplicate", "conflict", "conflict", "duplicate"}
	if len(got.Decisions) != len(want) {
		t.Fatalf("decisions: %+v", got.Decisions)
	}
	for i, d := range got.Decisions {
		if d.ID != lines[i].ID || d.Status != want[i] || (d.Reason == "") != (d.Status == "applied") {
			t.Errorf("decision %d: %+v", i, d)
		}
	}
}

func TestEmptyReportUsesArrays(t *testing.T) {
	data, err := json.Marshal(Compare(nil, nil))
	if err != nil || string(data) != `{"rows":[],"decisions":[],"totals":[]}` {
		t.Fatalf("empty report: %s, %v", data, err)
	}
}

func TestValidate(t *testing.T) {
	for _, line := range []Line{
		{strings.Repeat("a", 64), "._-", "GBP", -1e12, 1},
		{"1", "Z", "USD", 1e12, math.MaxInt64},
	} {
		if err := Validate(line); err != nil {
			t.Errorf("rejected %+v: %v", line, err)
		}
	}
	for _, line := range []Line{
		{"", "Z", "USD", 10, 1},
		{"a", strings.Repeat("p", 65), "USD", 10, 1},
		{"a", "a,b", "USD", 10, 1},
		{"a", "p", "usd", 10, 1},
		{"a", "p", "EUR", 0, 1},
		{"a", "p", "EUR", math.MinInt64, 1},
		{"a", "p", "EUR", 1e12 + 1, 1},
		{"a", "p", "EUR", -10, 0},
	} {
		if Validate(line) == nil {
			t.Errorf("accepted %+v", line)
		}
	}
}

func BenchmarkCompare10K(b *testing.B) {
	const n = 10_000
	lines := make([]Line, n)
	payments := make([]ledger.Payment, n)
	for i := range n {
		id := strconv.Itoa(i)
		payments[i] = ledger.Payment{ID: id, Currency: "USD", Settled: 100}
		lines[i] = Line{id, id, "USD", 100, 1}
	}
	b.ReportAllocs()
	for b.Loop() {
		Compare(payments, lines)
	}
}
