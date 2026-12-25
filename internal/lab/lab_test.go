package lab

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"railtrace/internal/journal"
	"railtrace/internal/ledger"
	"railtrace/internal/recon"
)

func open(t *testing.T, path string) (*Store, *journal.Log) {
	t.Helper()
	l, err := journal.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	s, err := New(l)
	if err != nil {
		t.Fatal(err)
	}
	return s, l
}

func demo(t *testing.T) *Store {
	t.Helper()
	s, _ := open(t, filepath.Join(t.TempDir(), "demo.rtj"))
	for i, b := range Demo() {
		if _, err := s.Append(i, b); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestIncident(t *testing.T) {
	s := demo(t)
	a, err := s.Trace(12, "pay_84021", "USD")
	if err != nil || len(a.Steps) != 2 || a.Steps[0].Status != "no_row" || a.Steps[1].Revision != 7 || a.Steps[1].Delta != -328500 {
		t.Fatalf("%+v %v", a, err)
	}
	b, err := s.Trace(12, "pay_84057", "USD")
	if err != nil {
		t.Fatal(err)
	}
	matches := 0
	for _, trial := range b.Trials {
		if trial.Without.Status == "matched" {
			matches++
		}
	}
	if matches != 2 {
		t.Fatalf("expected two plausible explanations, got %+v", b)
	}
	v, err := s.View(12, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(v.Recon.Totals)
	usd := v.Recon.Totals[2]
	if usd.Currency != "USD" || usd.Exceptions != 6 {
		t.Fatal(usd)
	}
	f, err := os.Open("../../examples/late-deposit.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lines, err := recon.ParseCSV(f)
	if err != nil {
		t.Fatal(err)
	}
	batch := Batch{Label: "Correction", Lines: lines}
	next, err := s.View(12, &batch)
	if err != nil || !next.Preview || next.Recon.Totals[2].Exposure != usd.Exposure-328500 || s.Head() != 12 {
		t.Fatalf("bad preview %v", err)
	}
	if _, err := s.Append(12, batch); err != nil {
		t.Fatal(err)
	}
	after, _ := s.View(13, nil)
	prior, _ := s.View(12, nil)
	if !reflect.DeepEqual(next.Recon, after.Recon) || !reflect.DeepEqual(prior.Recon, v.Recon) {
		t.Fatal("preview or historic view changed")
	}
	if _, err := s.View(12, &batch); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
}

func TestConcurrentAppendAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.rtj")
	s, l := open(t, path)
	b := Demo()[0]
	var wg sync.WaitGroup
	var ok atomic.Int32
	for range 24 {
		wg.Go(func() {
			if _, err := s.Append(0, b); err == nil {
				ok.Add(1)
			} else if !errors.Is(err, ErrStale) {
				t.Error(err)
			}
			if _, err := s.View(s.Head(), nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Fatal("expected one winner")
	}
	b.Events[0].Amount = 0
	v, _ := s.View(1, nil)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(1, Demo()[1]); !errors.Is(err, ErrStorage) {
		t.Fatal(err)
	}
	second, _ := open(t, path)
	w, err := second.View(1, nil)
	if err != nil || !reflect.DeepEqual(v, w) {
		t.Fatal("restart changed view")
	}
}

func TestTraceGlobalIDCollision(t *testing.T) {
	for _, tc := range []struct{ source, status string }{
		{"authorize", "bank_only"},
		{"bank", "missing"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			s, _ := open(t, filepath.Join(t.TempDir(), "a.rtj"))
			b := Demo()[0]
			prior := Batch{Label: "Competing delivery"}
			if tc.source == "bank" {
				l := b.Lines[0]
				l.Payment, l.Currency = "foreign", "EUR"
				prior.Lines = []recon.Line{l}
			} else {
				e := b.Events[0]
				e.Payment, e.Currency = "foreign", "EUR"
				prior.Events = []ledger.Event{e}
			}
			if _, err := s.Append(0, prior); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Append(1, b); err != nil {
				t.Fatal(err)
			}
			tr, err := s.Trace(2, "pay_84001", "USD")
			if err != nil || len(tr.Steps) != 1 || tr.Steps[0].Revision != 2 || tr.Steps[0].Status != tc.status {
				t.Fatal(tr, err)
			}
			for _, trial := range tr.Trials {
				if trial.Payment == "foreign" && trial.Currency == "EUR" && trial.Revision == 1 &&
					trial.Source == tc.source && trial.Without.Status == "matched" {
					return
				}
			}
			t.Fatalf("omitting the foreign delivery should restore the match: %+v", tr.Trials)
		})
	}
}

func TestDecodeAmbiguousFields(t *testing.T) {
	for _, raw := range []string{
		`{"events":[{}],"EVENTS":[{}]}`,
		`{"label":"A","label":"B"}`,
		`{"events":[{"kind":"capture","\u004bind":"refund"}]}`,
		`{"lines":[{"Amount":1,"amount":-1}]}`,
	} {
		if _, err := Decode(strings.NewReader(raw)); err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("expected duplicate key error for %s, got %v", raw, err)
		}
	}
	if _, err := Decode(strings.NewReader(`{"lines":[{"amount":1},{"amount":2}]}`)); err != nil {
		t.Fatalf("keys in separate objects must be independent: %v", err)
	}
}

func TestDecodeLimits(t *testing.T) {
	body := "{}" + strings.Repeat(" ", maxBody-2)
	if _, err := Decode(strings.NewReader(body)); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(strings.NewReader(body + " ")); err == nil {
		t.Fatal("accepted oversized batch")
	}
	b := Demo()[0]
	b.Label = strings.Repeat("\xff", 27)
	if _, err := Decode(strings.NewReader(`{"label":"` + b.Label + `"}`)); err == nil {
		t.Fatal("accepted malformed UTF-8 input")
	}
	s, _ := open(t, filepath.Join(t.TempDir(), "a.rtj"))
	if _, err := s.Append(0, b); err == nil || s.Head() != 0 {
		t.Fatal("accepted malformed label through direct API")
	}
}

func TestGrossLimitAcrossRevisions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.rtj")
	s, l := open(t, path)
	const unit = 1_000_000_000_000
	b := Batch{Label: "Repeated bank deliveries"}
	for i := range maxGross / unit {
		line := recon.Line{ID: "duplicate", Payment: "p", Currency: "EUR", Amount: unit, At: 1}
		if i%2 == 0 {
			line.Amount = -unit
		}
		b.Lines = append(b.Lines, line)
	}
	if _, err := s.Append(0, b); err != nil {
		t.Fatal(err)
	}
	last := Batch{Label: "Exact cap", Events: []ledger.Event{{
		ID: "auth", Payment: "p", Kind: "authorize", Currency: "USD", Amount: maxGross % unit, At: 1,
	}}}
	if _, err := s.View(1, &last); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(1, last); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	s, _ = open(t, path)
	last.Events[0].Amount = 1
	if _, err := s.View(2, &last); err == nil {
		t.Fatal("preview over the gross limit succeeded")
	}
	if _, err := s.Append(2, last); err == nil || s.Head() != 2 {
		t.Fatal("committed over the gross limit")
	}
}

func TestBadInput(t *testing.T) {
	s, _ := open(t, filepath.Join(t.TempDir(), "a.rtj"))
	for _, raw := range []string{"{}{}", "null", "[]", "{}", `{"extra":42}`, `{"label":"x","events":[{}]}`, `{"label":"x","lines":[{}]}`} {
		b, err := Decode(strings.NewReader(raw))
		if err == nil {
			_, err = s.Append(0, b)
		}
		if err == nil || s.Head() != 0 {
			t.Fatal(raw)
		}
	}
	if _, err := s.View(1, nil); !errors.Is(err, ErrRevision) {
		t.Fatal(err)
	}
}
