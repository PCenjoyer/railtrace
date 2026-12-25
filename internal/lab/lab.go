// Package lab owns the revision boundary between durable evidence and derived state.
package lab

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"railtrace/internal/journal"
	"railtrace/internal/ledger"
	"railtrace/internal/recon"
)

const (
	maxRevisions  = 500
	maxDeliveries = 50000
	maxBatch      = 10000
)

var (
	ErrStale    = errors.New("revision changed, reload before submitting")
	ErrRevision = errors.New("revision does not exist")
	ErrStorage  = errors.New("journal write failed, reopen to verify last revision")
)

// Batch is the atomic unit of import. Both lists use delivery order.
type Batch struct {
	Label  string         `json:"label"`
	Events []ledger.Event `json:"events,omitempty"`
	Lines  []recon.Line   `json:"lines,omitempty"`
}

type Revision struct {
	Seq    int    `json:"seq"`
	Label  string `json:"label"`
	Hash   string `json:"hash"`
	Events int    `json:"events"`
	Lines  int    `json:"lines"`
}

type View struct {
	Revision int            `json:"revision"`
	History  []Revision     `json:"history"`
	Preview  bool           `json:"preview"`
	Events   []ledger.Event `json:"events"`
	Lines    []recon.Line   `json:"lines"`
	Ledger   ledger.Report  `json:"ledger"`
	Recon    recon.Report   `json:"recon"`
}

type item struct {
	batch Batch
	rev   Revision
}

// Store publishes immutable batches only after the backing log acknowledges a write.
type Store struct {
	mu    sync.RWMutex
	log   *journal.Log
	items []item
	count int
}

func Decode(r io.Reader) (Batch, error) {
	var b Batch
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(&b); err != nil {
		return b, fmt.Errorf("batch: %w", err)
	}
	if d.Decode(new(any)) != io.EOF {
		return b, errors.New("expected a single JSON object")
	}
	return b, nil
}

func New(log *journal.Log) (*Store, error) {
	s := &Store{log: log}
	for _, r := range log.Records() {
		b, err := Decode(bytes.NewReader(r.Payload))
		if err == nil {
			err = s.validate(b)
		}
		if err != nil {
			return nil, fmt.Errorf("revision %d: %w", r.Seq, err)
		}
		s.publish(b, r.Hash)
	}
	return s, nil
}

func (s *Store) validate(b Batch) error {
	n := len(b.Events) + len(b.Lines)
	if n == 0 || n > maxBatch {
		return errors.New("expected 1 to 10000 deliveries per batch")
	}
	if len(s.items) >= maxRevisions || s.count+n > maxDeliveries {
		return errors.New("local lab limit reached (500 revisions or 50000 deliveries)")
	}
	if strings.TrimSpace(b.Label) == "" || len(b.Label) > 80 {
		return errors.New("label must be 1 to 80 bytes")
	}
	for i, e := range b.Events {
		if err := ledger.Validate(e); err != nil {
			return fmt.Errorf("event %d: %w", i+1, err)
		}
		if e.At > 253402300799 {
			return errors.New("event year exceeds 9999")
		}
	}
	for i, l := range b.Lines {
		if err := recon.Validate(l); err != nil {
			return fmt.Errorf("line %d: %w", i+1, err)
		}
		if l.At > 253402300799 {
			return errors.New("bank line year exceeds 9999")
		}
	}
	return nil
}

func (s *Store) publish(b Batch, hash string) {
	rev := Revision{len(s.items) + 1, b.Label, hash, len(b.Events), len(b.Lines)}
	s.items = append(s.items, item{b, rev})
	s.count += len(b.Events) + len(b.Lines)
}

func (s *Store) Head() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.items)
}

// Append uses optimistic concurrency. If two people preview the same head,
// only one of them can append to it.
func (s *Store) Append(base int, b Batch) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if base != len(s.items) {
		return 0, ErrStale
	}
	if err := s.validate(b); err != nil {
		return 0, err
	}
	data, err := json.Marshal(b)
	if err != nil {
		return 0, err
	}
	r, err := s.log.Append(data)
	if err != nil {
		return 0, ErrStorage
	}
	b.Events = slices.Clone(b.Events)
	b.Lines = slices.Clone(b.Lines)
	s.publish(b, r.Hash)
	return len(s.items), nil
}

func (s *Store) snapshot(rev int, extra *Batch) ([]item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if rev < 0 || rev > len(s.items) {
		return nil, ErrRevision
	}
	if extra != nil {
		if rev != len(s.items) {
			return nil, ErrStale
		}
		if err := s.validate(*extra); err != nil {
			return nil, err
		}
	}
	return slices.Clone(s.items), nil
}

// View snapshots references under a read lock. Replay never blocks a writer.
// A preview is private to the caller and carries the revision it is based on.
func (s *Store) View(rev int, extra *Batch) (View, error) {
	items, err := s.snapshot(rev, extra)
	if err != nil {
		return View{}, err
	}
	v := View{Revision: rev, History: make([]Revision, len(items)), Events: []ledger.Event{}, Lines: []recon.Line{}, Preview: extra != nil}
	for i, it := range items {
		v.History[i] = it.rev
		if i < rev {
			v.Events = append(v.Events, it.batch.Events...)
			v.Lines = append(v.Lines, it.batch.Lines...)
		}
	}
	if extra != nil {
		v.Events = append(v.Events, extra.Events...)
		v.Lines = append(v.Lines, extra.Lines...)
	}
	v.Ledger = ledger.Replay(v.Events)
	v.Recon = recon.Compare(v.Ledger.Payments, v.Lines)
	return v, nil
}
