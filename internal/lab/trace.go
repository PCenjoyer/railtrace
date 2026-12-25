package lab

import (
	"errors"
	"slices"

	"railtrace/internal/ledger"
	"railtrace/internal/recon"
)

var ErrPayment = errors.New("payment not found")

// Step is the state known immediately after a revision that touched a payment.
type Step struct {
	Revision int    `json:"revision"`
	Expected int64  `json:"expected"`
	Actual   int64  `json:"actual"`
	Delta    int64  `json:"delta"`
	Status   string `json:"status"`
}

// Trial measures the effect of suppressing exactly one delivery. A zero delta
// may simply mean that the entire payment vanished, so retain the row status.
type Trial struct {
	Source   string `json:"source"`
	ID       string `json:"id"`
	Payment  string `json:"payment"`
	Currency string `json:"currency"`
	Revision int    `json:"revision"`
	Amount   int64  `json:"amount"`
	Without  Step   `json:"without"`
}

type Trace struct {
	Steps   []Step  `json:"steps"`
	Trials  []Trial `json:"trials"`
	Limited bool    `json:"limited"`
}

type evidence struct {
	events []ledger.Event
	lines  []recon.Line
}

// Trace includes foreign deliveries that compete for a relevant global ID.
// Other payments cannot affect this one. This keeps local counterfactuals small.
func (s *Store) Trace(rev int, payment, currency string) (Trace, error) {
	items, err := s.snapshot(rev, nil)
	if err != nil {
		return Trace{}, err
	}
	items = items[:rev]
	ids, banks := map[string]bool{}, map[string]bool{}
	for _, it := range items {
		for _, e := range it.batch.Events {
			if e.Payment == payment {
				ids[e.ID] = true
			}
		}
		for _, l := range it.batch.Lines {
			if l.Payment == payment {
				banks[l.ID] = true
			}
		}
	}
	if len(ids)+len(banks) == 0 {
		return Trace{}, ErrPayment
	}
	t := Trace{Steps: []Step{}, Trials: []Trial{}}
	var data evidence
	var er, lr []int
	for i, it := range items {
		touched := false
		for _, e := range it.batch.Events {
			if ids[e.ID] {
				data.events = append(data.events, e)
				er = append(er, i+1)
				touched = touched || e.Payment == payment
			}
		}
		for _, l := range it.batch.Lines {
			if banks[l.ID] {
				data.lines = append(data.lines, l)
				lr = append(lr, i+1)
				touched = touched || l.Payment == payment
			}
		}
		// Avoid quadratic work on pathological single-payment histories.
		if len(er)+len(lr) > 256 {
			return Trace{Steps: []Step{}, Trials: []Trial{}, Limited: true}, nil
		}
		if touched {
			t.Steps = append(t.Steps, data.project(i+1, payment, currency))
		}
	}
	for i, e := range data.events {
		sub := evidence{slices.Concat(data.events[:i], data.events[i+1:]), data.lines}
		t.Trials = append(t.Trials, Trial{
			Source: e.Kind, ID: e.ID, Payment: e.Payment, Currency: e.Currency,
			Revision: er[i], Amount: e.Amount, Without: sub.project(rev, payment, currency),
		})
	}
	for i, l := range data.lines {
		sub := evidence{data.events, slices.Concat(data.lines[:i], data.lines[i+1:])}
		t.Trials = append(t.Trials, Trial{
			Source: "bank", ID: l.ID, Payment: l.Payment, Currency: l.Currency,
			Revision: lr[i], Amount: l.Amount, Without: sub.project(rev, payment, currency),
		})
	}
	return t, nil
}

func (d evidence) project(rev int, payment, currency string) Step {
	led := ledger.Replay(d.events)
	for _, r := range recon.Compare(led.Payments, d.lines).Rows {
		if r.Payment == payment && r.Currency == currency {
			return Step{rev, r.Expected, r.Actual, r.Delta, r.Status}
		}
	}
	return Step{Revision: rev, Status: "no_row"}
}
