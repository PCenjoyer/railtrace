package ledger

import "math"

type account int

const (
	cash account = iota
	memoHold
	memoOffset
	merchantPayable
	processorReceivable
)

var accountNames = [...]string{
	cash:                "cash",
	memoHold:            "memo_hold",
	memoOffset:          "memo_offset",
	merchantPayable:     "merchant_payable",
	processorReceivable: "processor_receivable",
}

type totals [len(accountNames)]int64
type transfer struct{ debit, credit account }

type journal struct {
	payments map[string]Payment
	balances map[string]totals
	entries  []Entry
}

// apply receives only structurally valid events. It stages the payment and
// commits it only when every posting fits in the corresponding account.
func (j *journal) apply(e Event) string {
	p, exists := j.payments[e.Payment]
	if exists && e.Kind == Authorize {
		return "payment already authorized"
	}
	if !exists && e.Kind != Authorize {
		return "missing authorization"
	}
	if exists && p.Currency != e.Currency {
		return "currency differs from authorization"
	}

	open := p.Authorized - p.Captured - p.Released
	var ok bool
	switch e.Kind {
	case Authorize:
		// Memo accounts track unused holds separately from actual funds.
		p = Payment{ID: e.Payment, Currency: e.Currency, Authorized: e.Amount}
		ok = j.post(e, transfer{memoHold, memoOffset})
	case Capture:
		if e.Amount > open {
			return "capture exceeds open authorization"
		}
		p.Captured += e.Amount
		ok = j.post(e, transfer{memoOffset, memoHold}, transfer{processorReceivable, merchantPayable})
	case Release:
		if e.Amount > open {
			return "release exceeds open authorization"
		}
		p.Released += e.Amount
		ok = j.post(e, transfer{memoOffset, memoHold})
	case Refund:
		if e.Amount > p.Captured-p.Refunded {
			return "refund exceeds unrefunded capture"
		}
		p.Refunded += e.Amount
		// The platform funds refunds immediately, even before gross settlement.
		ok = j.post(e, transfer{merchantPayable, cash})
	case Settle:
		if e.Amount > p.Captured-p.Settled {
			return "settlement exceeds outstanding capture"
		}
		p.Settled += e.Amount
		ok = j.post(e, transfer{cash, processorReceivable})
	}
	if !ok {
		return "account balance overflow"
	}
	j.payments[e.Payment] = p
	return ""
}

func (j *journal) post(e Event, transfers ...transfer) bool {
	next := j.balances[e.Currency] // Fixed-size array copied by value.
	for _, t := range transfers {
		if next[t.debit] > math.MaxInt64-e.Amount || next[t.credit] < math.MinInt64+e.Amount {
			return false
		}
		next[t.debit] += e.Amount
		next[t.credit] -= e.Amount
	}
	j.balances[e.Currency] = next
	for _, t := range transfers {
		j.entries = append(j.entries, Entry{
			ID: e.ID, Payment: e.Payment, Currency: e.Currency, Amount: e.Amount,
			Debit: accountNames[t.debit], Credit: accountNames[t.credit],
		})
	}
	return true
}
