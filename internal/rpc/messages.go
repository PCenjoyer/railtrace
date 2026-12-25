package rpc

import (
	"fmt"
	"slices"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	v1 "railtrace/api/v1"
	"railtrace/internal/lab"
	"railtrace/internal/ledger"
	"railtrace/internal/recon"
)

var kinds = [...]string{
	v1.EventKind_EVENT_KIND_AUTHORIZE: ledger.Authorize,
	v1.EventKind_EVENT_KIND_CAPTURE:   ledger.Capture,
	v1.EventKind_EVENT_KIND_RELEASE:   ledger.Release,
	v1.EventKind_EVENT_KIND_REFUND:    ledger.Refund,
	v1.EventKind_EVENT_KIND_SETTLE:    ledger.Settle,
}

// BatchRequest converts a local import to a typed request for the Go client.
func BatchRequest(base int32, b lab.Batch) (*v1.BatchRequest, error) {
	req := &v1.BatchRequest{BaseRevision: &base, Label: b.Label}
	for i, e := range b.Events {
		kind := slices.Index(kinds[:], e.Kind)
		if kind < 1 {
			return nil, fmt.Errorf("event %d: unknown kind %q", i+1, e.Kind)
		}
		req.Events = append(req.Events, &v1.Event{
			Id: e.ID, Payment: e.Payment, Kind: v1.EventKind(kind),
			Amount: e.Amount, Currency: e.Currency, At: e.At,
		})
	}
	for _, l := range b.Lines {
		req.Lines = append(req.Lines, &v1.Line{
			Id: l.ID, Payment: l.Payment, Currency: l.Currency, Amount: l.Amount, At: l.At,
		})
	}
	return req, nil
}

func batch(req *v1.BatchRequest) (lab.Batch, error) {
	if req.BaseRevision == nil || req.GetBaseRevision() < 0 {
		return lab.Batch{}, status.Error(codes.InvalidArgument, "supply a nonnegative base_revision")
	}
	if len(req.Events)+len(req.Lines) > 10_000 {
		return lab.Batch{}, status.Error(codes.InvalidArgument, "too many deliveries in batch")
	}
	b := lab.Batch{Label: req.Label}
	for i, e := range req.Events {
		k := int(e.GetKind())
		if k < 1 || k >= len(kinds) || kinds[k] == "" {
			return lab.Batch{}, status.Errorf(codes.InvalidArgument, "event %d: invalid kind", i+1)
		}
		b.Events = append(b.Events, ledger.Event{
			ID: e.Id, Payment: e.Payment, Kind: kinds[k],
			Amount: e.Amount, Currency: e.Currency, At: e.At,
		})
	}
	for _, l := range req.Lines {
		b.Lines = append(b.Lines, recon.Line{
			ID: l.GetId(), Payment: l.GetPayment(), Currency: l.GetCurrency(),
			Amount: l.GetAmount(), At: l.GetAt(),
		})
	}
	return b, nil
}

func summary(v lab.View) *v1.Summary {
	out := &v1.Summary{
		Revision: int32(v.Revision), Preview: v.Preview, Events: int32(len(v.Events)),
		Lines: int32(len(v.Lines)), Payments: int32(len(v.Ledger.Payments)),
	}
	for _, t := range v.Recon.Totals {
		out.Totals = append(out.Totals, &v1.Total{
			Currency: t.Currency, Expected: t.Expected, Actual: t.Actual, Exposure: t.Exposure,
			Matched: int32(t.Matched), Exceptions: int32(t.Exceptions),
		})
	}
	for _, decisions := range [][]ledger.Decision{v.Ledger.Decisions, v.Recon.Decisions} {
		for _, d := range decisions {
			switch d.Status {
			case ledger.Duplicate:
				out.Duplicates++
			case ledger.Conflict:
				out.Conflicts++
			case ledger.Rejected:
				out.Rejected++
			}
		}
	}
	return out
}
