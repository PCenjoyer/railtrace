// Package ledger projects payment deliveries into a deterministic, double-entry
// journal. All amounts use the currency's minor unit. No FX conversions occur.
package ledger

import (
	"cmp"
	"errors"
	"maps"
	"slices"
)

const (
	Authorize = "authorize"
	Capture   = "capture"
	Release   = "release"
	Refund    = "refund"
	Settle    = "settle"

	Applied   = "applied"
	Duplicate = "duplicate"
	Conflict  = "conflict"
	Rejected  = "rejected"
)

// Event describes one delivery. ID is global, Payment groups events, and At is
// the provider's occurrence time in Unix seconds, independent of delivery order.
type Event struct {
	ID       string `json:"id"`
	Payment  string `json:"payment"`
	Kind     string `json:"kind"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	At       int64  `json:"at"`
}

// Payment tracks gross totals. A refund moves cash back to the customer, but
// does not reduce the amount that the processor must eventually settle.
type Payment struct {
	ID         string `json:"id"`
	Currency   string `json:"currency"`
	Authorized int64  `json:"authorized"`
	Captured   int64  `json:"captured"`
	Refunded   int64  `json:"refunded"`
	Settled    int64  `json:"settled"`
	Released   int64  `json:"released"`
}

// Entry is one balanced posting. A capture creates two entries sharing an ID.
type Entry struct {
	ID       string `json:"id"`
	Payment  string `json:"payment"`
	Debit    string `json:"debit"`
	Credit   string `json:"credit"`
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
}

// Decision records the outcome of an individual delivery, including retries.
type Decision struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// Balance is debit-positive. A credit balance has a negative amount.
type Balance struct {
	Account  string `json:"account"`
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
}

// Report keeps decisions in delivery order and entries in accounting order.
// Payments are sorted by ID and balances by currency, then account.
type Report struct {
	Payments  []Payment  `json:"payments"`
	Entries   []Entry    `json:"entries"`
	Decisions []Decision `json:"decisions"`
	Balances  []Balance  `json:"balances"`
}

// Validate checks a single delivery, independently of prior payment state.
func Validate(e Event) error {
	switch {
	case !ValidID(e.ID):
		return errors.New("invalid event ID")
	case !ValidID(e.Payment):
		return errors.New("invalid payment ID")
	case kindOrder(e.Kind) < 0:
		return errors.New("unknown event kind")
	case e.Amount <= 0 || e.Amount > 1_000_000_000_000:
		return errors.New("amount must be between 1 and 1000000000000")
	case e.Currency != "USD" && e.Currency != "EUR" && e.Currency != "GBP":
		return errors.New("currency must be USD, EUR or GBP")
	case e.At <= 0:
		return errors.New("timestamp must be positive")
	}
	return nil
}

// ValidID accepts 1–64 ASCII letters, digits, underscores, dots or hyphens.
func ValidID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
			c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}

// Equal timestamps use a documented tie-break, then lexical event ID.
func kindOrder(kind string) int {
	switch kind {
	case Authorize:
		return 0
	case Capture:
		return 1
	case Release:
		return 2
	case Refund:
		return 3
	case Settle:
		return 4
	}
	return -1
}

// Replay reserves each ID for its first structurally valid delivery, even if
// that event later fails a business rule. Conflicting IDs are the only case
// where delivery order can change the journal. Input is never mutated.
func Replay(events []Event) Report {
	decisions := make([]Decision, len(events))
	seen := make(map[string]int, len(events))
	order := make([]int, 0, len(events))
	maxEntries := 0
	for i, e := range events {
		decisions[i].ID = e.ID
		if first, ok := seen[e.ID]; ok {
			if e == events[first] {
				decisions[i].Status, decisions[i].Reason = Duplicate, "identical delivery"
			} else {
				decisions[i].Status, decisions[i].Reason = Conflict, "event ID reused with different payload"
			}
		} else if err := Validate(e); err != nil {
			decisions[i].Status, decisions[i].Reason = Rejected, err.Error()
		} else {
			seen[e.ID] = i
			order = append(order, i)
			maxEntries++
			if e.Kind == Capture {
				maxEntries++ // Captures also reverse a memo posting.
			}
		}
	}

	slices.SortFunc(order, func(i, j int) int {
		a, b := events[i], events[j]
		if a.At != b.At {
			return cmp.Compare(a.At, b.At)
		}
		return cmp.Or(cmp.Compare(kindOrder(a.Kind), kindOrder(b.Kind)), cmp.Compare(a.ID, b.ID))
	})

	book := journal{
		payments: make(map[string]Payment),
		balances: make(map[string]totals),
		entries:  make([]Entry, 0, maxEntries),
	}
	for _, i := range order {
		if reason := book.apply(events[i]); reason != "" {
			decisions[i].Status, decisions[i].Reason = Rejected, reason
		} else {
			decisions[i].Status = Applied
		}
	}

	payments := make([]Payment, 0, len(book.payments))
	for _, id := range slices.Sorted(maps.Keys(book.payments)) {
		payments = append(payments, book.payments[id])
	}
	balances := make([]Balance, 0, len(book.balances)*len(accountNames))
	for _, currency := range slices.Sorted(maps.Keys(book.balances)) {
		for i, amount := range book.balances[currency] {
			balances = append(balances, Balance{Account: accountNames[i], Currency: currency, Amount: amount})
		}
	}
	return Report{Payments: payments, Entries: book.entries, Decisions: decisions, Balances: balances}
}
