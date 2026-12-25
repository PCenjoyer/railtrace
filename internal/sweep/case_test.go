package sweep

import (
	"reflect"
	"slices"
	"testing"

	"railtrace/internal/ledger"
	"railtrace/internal/recon"
)

func paymentRows(in Input, payment string) []recon.Row {
	book := ledger.Replay(in.Events)
	review := recon.Compare(book.Payments, in.Lines)
	return slices.DeleteFunc(review.Rows, func(r recon.Row) bool { return r.Payment != payment })
}

func TestExtractIncludesOnlyDirectCompetitors(t *testing.T) {
	in := Generate(1)
	auth, settle, capture := in.Events[0], in.Events[1], in.Events[2]
	line := in.Lines[0]
	foreignEvent, foreignLine := settle, line
	foreignEvent.Payment, foreignLine.Payment = "other", "other"
	late := capture
	late.Payment = "late"
	extra := line
	extra.ID, extra.Amount = "extra", 33
	in.Events = []ledger.Event{
		foreignEvent, {ID: line.ID, Payment: "other"}, // Wrong namespace, malformed, irrelevant.
		auth, settle, capture, capture, late,
	}
	in.Lines = []recon.Line{
		foreignLine, line, {ID: auth.ID, Payment: "other"}, extra, foreignLine,
	}
	got, err := Extract(in, auth.Payment)
	if err != nil {
		t.Fatal(err)
	}
	want := Input{
		Events: []ledger.Event{foreignEvent, auth, settle, capture, capture, late},
		Lines:  []recon.Line{foreignLine, line, extra, foreignLine},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	full := paymentRows(in, auth.Payment)
	if len(full) != 1 || full[0].Delta != 33 || !reflect.DeepEqual(paymentRows(got, auth.Payment), full) {
		t.Fatalf("case failed to reproduce selected row: %+v", full)
	}
	got.Events[0].Payment = "edited"
	got.Lines[0].Payment = "edited"
	if in.Events[0] != foreignEvent || in.Lines[0] != foreignLine {
		t.Fatal("case aliases the full workload")
	}
}

func TestExtractGeneratedTopException(t *testing.T) {
	in := Generate(1000)
	report, err := Run(t.Context(), in, 5)
	if err != nil || len(report.Top) == 0 {
		t.Fatalf("sweep: %+v, %v", report, err)
	}
	top := report.Top[0]
	example, err := Extract(in, top.Payment)
	if err != nil {
		t.Fatal(err)
	}
	rows := paymentRows(example, top.Payment)
	if !reflect.DeepEqual(rows, paymentRows(in, top.Payment)) ||
		!slices.ContainsFunc(rows, func(r recon.Row) bool { return reflect.DeepEqual(r, top) }) {
		t.Fatalf("top exception %+v missing from %+v", top, rows)
	}
}

func TestExtractRejectsUnusableCases(t *testing.T) {
	in := Generate(1)
	event, line := in.Events[0], in.Lines[0]
	bad := line
	bad.Payment, bad.Amount = "competitor", 0
	futureEvent, futureLine := event, line
	futureEvent.At, futureLine.At = 253402300800, 253402300800
	for name, input := range map[string]Input{
		"unknown":              {},
		"bad event":            {Events: []ledger.Event{{Payment: event.Payment}}},
		"malformed competitor": {Lines: []recon.Line{line, bad}},
		"late event":           {Events: []ledger.Event{futureEvent}},
		"late line":            {Lines: []recon.Line{futureLine}},
		"oversized":            {Events: slices.Repeat([]ledger.Event{event}, 256), Lines: []recon.Line{line}},
	} {
		got, err := Extract(input, event.Payment)
		if err == nil || !reflect.DeepEqual(got, Input{}) {
			t.Errorf("%s: expected error and no partial result", name)
		}
	}
	line.At = 253402300799
	for _, input := range []Input{
		{Events: slices.Repeat([]ledger.Event{event}, 255), Lines: []recon.Line{line}},
		{Lines: []recon.Line{line}}, {Events: []ledger.Event{event}},
	} {
		got, err := Extract(input, event.Payment)
		if err != nil || !slices.Equal(got.Events, input.Events) || !slices.Equal(got.Lines, input.Lines) {
			t.Fatalf("valid boundary case failed: %v", err)
		}
	}
}
