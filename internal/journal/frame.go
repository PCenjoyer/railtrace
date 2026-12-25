package journal

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

// Frame: magic | length | complement(length) | JSON | SHA256(prev || header || JSON).
// Redundant lengths prevent a damaged length field from masquerading as a
// short write. The initial previous digest is 32 zero bytes.
const (
	magic      = "RTJ1"
	headerSize = 12
	maxPayload = 8 << 20
)

var (
	errEnd  = errors.New("end of journal")
	errTorn = errors.New("incomplete frame")
)

func validate(p []byte) error {
	if len(p) > maxPayload {
		return errors.New("journal payload exceeds 8 MiB")
	}
	if !utf8.Valid(p) || !json.Valid(p) {
		return errors.New("journal payload must be valid UTF-8 JSON")
	}
	return nil
}

func digest(prev [sha256.Size]byte, header, payload []byte) [sha256.Size]byte {
	h := sha256.New()
	h.Write(prev[:])
	h.Write(header)
	h.Write(payload)
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return sum
}

func encodeFrame(prev [sha256.Size]byte, p []byte) ([]byte, [sha256.Size]byte) {
	frame := make([]byte, headerSize+len(p)+sha256.Size)
	copy(frame, magic)
	binary.BigEndian.PutUint32(frame[4:8], uint32(len(p)))
	binary.BigEndian.PutUint32(frame[8:12], ^uint32(len(p)))
	copy(frame[headerSize:], p)
	sum := digest(prev, frame[:headerSize], p)
	copy(frame[headerSize+len(p):], sum[:])
	return frame, sum
}

func readFrame(r io.Reader, prev [sha256.Size]byte) (json.RawMessage, [sha256.Size]byte, error) {
	var header [headerSize]byte
	var sum [sha256.Size]byte
	n, err := io.ReadFull(r, header[:])
	if err == io.EOF {
		return nil, sum, errEnd
	}
	if err != nil && err != io.ErrUnexpectedEOF {
		return nil, sum, err
	}
	if k := min(n, len(magic)); string(header[:k]) != magic[:k] {
		return nil, sum, errors.New("unrecognized journal header")
	}
	if n < headerSize {
		return nil, sum, errTorn
	}
	size := binary.BigEndian.Uint32(header[4:8])
	if size == 0 || size > maxPayload || size != ^binary.BigEndian.Uint32(header[8:12]) {
		return nil, sum, errors.New("invalid frame length")
	}
	body := make([]byte, int(size)+sha256.Size)
	if _, err := io.ReadFull(r, body); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil, sum, errTorn
		}
		return nil, sum, err
	}
	p := body[:size]
	sum = digest(prev, header[:], p)
	if !bytes.Equal(sum[:], body[size:]) {
		return nil, sum, errors.New("journal hash mismatch")
	}
	return p, sum, validate(p)
}
