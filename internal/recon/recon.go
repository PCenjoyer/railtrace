// Package recon reconciles settled cash with signed bank statement lines.
// Amounts are always integer minor units, grouped by payment and currency.
package recon

import (
	"cmp"
	"errors"
	"slices"

	"railtrace/internal/ledger"
)

// Line is a bank transaction. A positive Amount credits the merchant.
type Line struct {
	ID       string `json:"id"`
	Payment  string `json:"payment"`
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
	At       int64  `json:"at"`
}

// Report preserves delivery order in Decisions. Rows are ordered by currency
// then payment, with the contributing bank IDs in lexical order.
type Report struct {
	Rows      []Row      `json:"rows"`
	Decisions []Decision `json:"decisions"`
	Totals    []Total    `json:"totals"`
}

type Row struct {
	Payment  string   `json:"payment"`
	Currency string   `json:"currency"`
	Status   string   `json:"status"`
	Expected int64    `json:"expected"`
	Actual   int64    `json:"actual"`
	Delta    int64    `json:"delta"`
	Lines    []string `json:"lines"`
}

type Decision = ledger.Decision

// Total measures exposure as the sum of absolute row deltas. A missing
// deposit and an unrelated extra deposit must not cancel each other.
type Total struct {
	Currency   string `json:"currency"`
	Expected   int64  `json:"expected"`
	Actual     int64  `json:"actual"`
	Exposure   int64  `json:"exposure"`
	Matched    int    `json:"matched"`
	Exceptions int    `json:"exceptions"`
}

// Validate checks a statement line independently of previous deliveries.
func Validate(line Line) error {
	switch {
	case !ledger.ValidID(line.ID):
		return errors.New("invalid bank line ID")
	case !ledger.ValidID(line.Payment):
		return errors.New("invalid payment ID")
	case line.Currency != "USD" && line.Currency != "EUR" && line.Currency != "GBP":
		return errors.New("currency must be USD, EUR or GBP")
	case line.Amount == 0 || line.Amount < -1e12 || line.Amount > 1e12:
		return errors.New("amount must be nonzero and within ±1000000000000")
	case line.At <= 0:
		return errors.New("timestamp must be positive")
	}
	return nil
}

// Compare takes the payment snapshot from ledger.Replay. The first valid
// delivery of a bank ID wins, even when a later delivery has an earlier At.
// Callers bound the combined input so all minor-unit sums fit in int64.
func Compare(payments []ledger.Payment, lines []Line) Report {
	type key struct{ payment, currency string }
	type group struct {
		Row
		hasPayment bool
	}
	groups := make(map[key]*group, len(payments))
	for _, p := range payments {
		groups[key{p.ID, p.Currency}] = &group{
			Row: Row{
				Payment: p.ID, Currency: p.Currency,
				Expected: p.Settled - p.Refunded, Lines: []string{},
			},
			hasPayment: true,
		}
	}
	report := Report{
		Decisions: make([]Decision, len(lines)),
		Rows:      make([]Row, 0, len(groups)),
		Totals:    []Total{},
	}
	seen := make(map[string]int, len(lines))
	for i, line := range lines {
		d := &report.Decisions[i]
		d.ID = line.ID
		if first, ok := seen[line.ID]; ok {
			if lines[first] == line {
				d.Status, d.Reason = ledger.Duplicate, "identical delivery"
			} else {
				d.Status, d.Reason = ledger.Conflict, "bank line ID reused with different payload"
			}
			continue
		}
		if err := Validate(line); err != nil {
			d.Status, d.Reason = ledger.Rejected, err.Error()
			continue
		}
		seen[line.ID] = i
		d.Status = ledger.Applied
		k := key{line.Payment, line.Currency}
		g := groups[k]
		if g == nil {
			g = &group{Row: Row{Payment: line.Payment, Currency: line.Currency}}
			groups[k] = g
		}
		g.Actual += line.Amount
		g.Lines = append(g.Lines, line.ID)
	}

	for _, g := range groups {
		g.Delta = g.Actual - g.Expected
		switch {
		case len(g.Lines) == 0 && g.Expected == 0:
			continue
		case len(g.Lines) == 0:
			g.Status = "missing"
		case !g.hasPayment:
			g.Status = "bank_only"
		case g.Delta < 0:
			g.Status = "short"
		case g.Delta > 0:
			g.Status = "over"
		default:
			g.Status = "matched"
		}
		slices.Sort(g.Lines)
		report.Rows = append(report.Rows, g.Row)
	}
	slices.SortFunc(report.Rows, func(a, b Row) int {
		return cmp.Or(cmp.Compare(a.Currency, b.Currency), cmp.Compare(a.Payment, b.Payment))
	})
	for _, row := range report.Rows {
		n := len(report.Totals)
		if n == 0 || report.Totals[n-1].Currency != row.Currency {
			report.Totals = append(report.Totals, Total{Currency: row.Currency})
		}
		t := &report.Totals[len(report.Totals)-1]
		t.Expected += row.Expected
		t.Actual += row.Actual
		t.Exposure += max(row.Delta, -row.Delta)
		if row.Status == "matched" {
			t.Matched++
		} else {
			t.Exceptions++
		}
	}
	return report
}
