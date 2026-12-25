package sweep

import (
	"errors"
	"fmt"

	"railtrace/internal/ledger"
	"railtrace/internal/recon"
)

const maxCaseDeliveries = 256

// Extract makes a portable trace for one payment. Include every competing
// delivery of its IDs, even if it belongs to another payment. Omitting an
// earlier competitor could turn a conflict into an applied delivery on replay.
// Only the selected payment's rows are guaranteed to match the full sweep.
func Extract(in Input, payment string) (Input, error) {
	events, err := selectByID(in.Events, payment, maxCaseDeliveries, ledger.Validate,
		func(e ledger.Event) (string, string, int64) { return e.ID, e.Payment, e.At })
	if err != nil {
		return Input{}, fmt.Errorf("events: %w", err)
	}
	lines, err := selectByID(in.Lines, payment, maxCaseDeliveries-len(events), recon.Validate,
		func(l recon.Line) (string, string, int64) { return l.ID, l.Payment, l.At })
	if err != nil {
		return Input{}, fmt.Errorf("bank lines: %w", err)
	}
	if len(events)+len(lines) == 0 {
		return Input{}, errors.New("unknown payment")
	}
	return Input{Events: events, Lines: lines}, nil
}

// One ID namespace per invocation. Discover IDs before scanning for competitors
// so the result preserves arrival order without indexing the entire workload.
func selectByID[T any](items []T, payment string, limit int, validate func(T) error,
	keys func(T) (id, owner string, at int64)) ([]T, error) {
	ids := make(map[string]bool)
	for _, item := range items {
		id, owner, _ := keys(item)
		if owner == payment {
			ids[id] = true
			if len(ids) > limit {
				return nil, fmt.Errorf("trace exceeds %d deliveries", maxCaseDeliveries)
			}
		}
	}
	out := make([]T, 0, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	for i, item := range items {
		id, _, at := keys(item)
		if !ids[id] {
			continue
		}
		if len(out) == limit {
			return nil, fmt.Errorf("trace exceeds %d deliveries", maxCaseDeliveries)
		}
		if err := validate(item); err != nil {
			return nil, fmt.Errorf("delivery %d: %w", i+1, err)
		}
		if at > 253402300799 {
			return nil, fmt.Errorf("delivery %d: year exceeds 9999", i+1)
		}
		out = append(out, item)
	}
	return out, nil
}
