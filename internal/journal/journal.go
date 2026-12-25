// Package journal stores a sequence of JSON batches in a single-writer file.
// Each frame commits to the previous frame. Detecting removal of a valid suffix
// or a deliberate rewrite requires a trusted copy of the head outside this file.
package journal

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sync"
)

// Record describes a verified batch. Seq starts at 1. Hash is lowercase hex.
type Record struct {
	Seq     uint64          `json:"seq"`
	Hash    string          `json:"hash"`
	Payload json.RawMessage `json:"payload"`
}

// Log is safe for concurrent use. Published records are immutable.
type Log struct {
	mu      sync.RWMutex
	file    *os.File
	records []Record
	head    [sha256.Size]byte
	offset  int64
	failed  error
}

// Open acquires an exclusive writer lock and verifies the entire journal.
// Only an incomplete trailing frame is discarded. The directory must exist.
func Open(path string) (*Log, error) {
	f, err := openExclusive(path)
	if err != nil {
		return nil, err
	}
	l := &Log{file: f}
	if err := l.recover(); err != nil {
		f.Close()
		return nil, fmt.Errorf("journal at byte %d: %w", l.offset, err)
	}
	return l, nil
}

func (l *Log) recover() error {
	info, err := l.file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", l.file.Name())
	}
	r := bufio.NewReader(l.file)
	for {
		payload, hash, err := readFrame(r, l.head)
		switch err {
		case errEnd:
			return nil
		case errTorn:
			if err := l.file.Truncate(l.offset); err != nil {
				return err
			}
			return l.file.Sync()
		case nil:
			l.publish(payload, hash)
		default:
			return err
		}
	}
}

func (l *Log) publish(payload json.RawMessage, hash [sha256.Size]byte) Record {
	rec := Record{uint64(len(l.records)) + 1, hex.EncodeToString(hash[:]), payload}
	l.records = append(l.records, rec)
	l.offset += int64(headerSize + len(payload) + sha256.Size)
	l.head = hash
	return rec
}

// Append persists one JSON value, preserving its original bytes. After an I/O
// error, close and reopen to resolve whether the last frame reached disk.
func (l *Log) Append(payload json.RawMessage) (Record, error) {
	if err := validate(payload); err != nil {
		return Record{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return Record{}, os.ErrClosed
	}
	if l.failed != nil {
		return Record{}, l.failed
	}

	frame, hash := encodeFrame(l.head, payload)
	_, err := l.file.WriteAt(frame, l.offset)
	if err == nil {
		err = l.file.Sync()
	}
	if err != nil {
		l.failed = fmt.Errorf("journal write uncertain, reopen before retrying: %w", err)
		return Record{}, l.failed
	}

	rec := l.publish(frame[headerSize:headerSize+len(payload)], hash)
	rec.Payload = bytes.Clone(rec.Payload)
	return rec, nil
}

// Records returns an owned snapshot, including after Close.
func (l *Log) Records() []Record {
	l.mu.RLock()
	records := l.records
	l.mu.RUnlock()

	out := make([]Record, len(records))
	for i, rec := range records {
		rec.Payload = bytes.Clone(rec.Payload)
		out[i] = rec
	}
	return out
}

// Close releases the writer lock. Repeated calls are safe.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}
