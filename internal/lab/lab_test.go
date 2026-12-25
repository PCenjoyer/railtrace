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
	s, _ := open(t, filepath.Join(t.TempDir(), "a.rtj"))
	b := Demo()[0]
	x := b.Events[0]
	x.Payment = "foreign"
	b.Events = append([]ledger.Event{x}, b.Events...)
	if _, err := s.Append(0, b); err != nil {
		t.Fatal(err)
	}
	tr, err := s.Trace(1, "pay_84001", "USD")
	if err != nil || tr.Steps[0].Status != "bank_only" {
		t.Fatal(tr, err)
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
