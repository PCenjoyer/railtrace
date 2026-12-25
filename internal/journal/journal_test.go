package journal

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func openTest(t testing.TB, path string) *Log {
	t.Helper()
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := l.Close(); err != nil {
			t.Error(err)
		}
	})
	return l
}

func TestRefuseDevice(t *testing.T) {
	if l, err := Open(os.DevNull); err == nil {
		l.Close()
		t.Fatal("opened a device as a journal")
	}
}

func TestRoundTripAndOwnership(t *testing.T) {
	path := filepath.Join(t.TempDir(), "railtrace.log")
	l := openTest(t, path)
	if got := l.Records(); got == nil || len(got) != 0 {
		t.Fatalf("new journal: %#v", got)
	}
	if second, err := Open(path); err == nil {
		second.Close()
		t.Fatal("second writer acquired the journal")
	}
	want := []Record{
		{1, "0708cecc1294699eff5459f22b4a4eec054761ec47e99310ac569efc564c08b6", []byte("[1]")},
		{2, "7ede25d7481ca5b223c820d57359f7ba240f9286cbbb7492f652778b740b9dff", []byte("[2]")},
	}
	for _, w := range want {
		input := bytes.Clone(w.Payload)
		got, err := l.Append(input)
		if err != nil || !reflect.DeepEqual(got, w) {
			t.Fatalf("append: %#v, %v", got, err)
		}
		input[0] = 'x'
		got.Payload[1] = 'x'
	}
	snapshot := l.Records()
	snapshot[0].Payload[2] = 'x'
	snapshot[1].Hash = ""
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Append([]byte("1")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("append after close: %v", err)
	}
	reopened := openTest(t, path)
	for _, log := range []*Log{l, reopened} {
		if got := log.Records(); !reflect.DeepEqual(got, want) {
			t.Fatalf("snapshot: %#v", got)
		}
	}
}

func TestPayloadBoundaries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data")
	l := openTest(t, path)
	maximum := bytes.Repeat([]byte(" "), maxPayload)
	maximum[0] = '0'
	for _, p := range [][]byte{nil, []byte("1 2"), {'"', 0xff, '"'}, append(maximum, ' ')} {
		if _, err := l.Append(p); err == nil {
			t.Fatalf("accepted invalid payload of %d bytes", len(p))
		}
	}
	got, err := l.Append(maximum)
	if err != nil || got.Seq != 1 {
		t.Fatalf("maximum-sized append: seq %d, err %v", got.Seq, err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	s := openTest(t, path).Records()
	if len(s) != 1 || !bytes.Equal(s[0].Payload, maximum) {
		t.Fatal("payload did not round-trip exactly")
	}
}

func TestTornTailAtEveryByte(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data")
	first, head := encodeFrame([32]byte{}, []byte("1"))
	last, _ := encodeFrame(head, []byte("[2,3]"))
	for n := range len(last) {
		if err := os.WriteFile(path, append(first, last[:n]...), 0600); err != nil {
			t.Fatal(err)
		}
		l := openTest(t, path)
		if got := l.Records(); len(got) != 1 || string(got[0].Payload) != "1" {
			t.Fatalf("cut at %d: unexpected records %v", n, got)
		}
		info, err := l.file.Stat()
		if err != nil || info.Size() != int64(len(first)) {
			t.Fatalf("cut at %d: tail not truncated, %v", n, err)
		}
		if n == len(last)-1 {
			if rec, err := l.Append([]byte("4")); err != nil || rec.Seq != 2 {
				t.Fatalf("append after recovery: seq %d, err %v", rec.Seq, err)
			}
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	}
	got := openTest(t, path).Records()
	if len(got) != 2 || string(got[1].Payload) != "4" {
		t.Fatalf("post-recovery journal: %v", got)
	}
}

func TestCorruptionIsNeverRepaired(t *testing.T) {
	first, head := encodeFrame([32]byte{}, []byte("1"))
	second, _ := encodeFrame(head, []byte("2"))
	malformed, _ := encodeFrame(head, []byte("["))
	cases := map[string][]byte{
		"wrong predecessor": first,
		"invalid JSON":      malformed,
		"foreign bytes":     []byte("xyz"),
	}
	for name, i := range map[string]int{
		"magic": 0, "length": 7, "complement": 10, "JSON": headerSize, "digest": len(second) - 1,
	} {
		frame := bytes.Clone(second)
		frame[i] ^= 2
		cases[name] = frame
	}
	for name, bad := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "data")
			want := append(first, bad...)
			if err := os.WriteFile(path, want, 0600); err != nil {
				t.Fatal(err)
			}
			if l, err := Open(path); err == nil {
				l.Close()
				t.Fatal("opened corrupt journal")
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("corrupt file changed or still locked: %v", err)
			}
		})
	}
}

func TestIOErrorStopsAppends(t *testing.T) {
	l := openTest(t, filepath.Join(t.TempDir(), "data"))
	if err := l.file.Close(); err != nil {
		t.Fatal(err)
	}
	_, first := l.Append([]byte("1"))
	_, second := l.Append([]byte("2"))
	if first == nil || second != first || len(l.Records()) != 0 {
		t.Fatalf("I/O failure did not stop the writer: %v, %v", first, second)
	}
	l.file = nil // The injected failure already closed the descriptor.
}

func TestConcurrentSnapshots(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data")
	l := openTest(t, path)
	const count = 32
	var wg sync.WaitGroup
	for i := range count {
		wg.Go(func() {
			rec, err := l.Append([]byte(fmt.Sprint(i)))
			if err != nil {
				t.Error(err)
				return
			}
			s := l.Records()
			if uint64(len(s)) < rec.Seq || !reflect.DeepEqual(rec, s[rec.Seq-1]) {
				t.Errorf("missing acknowledged record %d", rec.Seq)
			}
		})
	}
	wg.Wait()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	want := l.Records()
	got := openTest(t, path).Records()
	if len(got) != count || !reflect.DeepEqual(got, want) {
		t.Fatal("recovered records differ from the committed snapshot")
	}
}

func BenchmarkAppendSync(b *testing.B) {
	l := openTest(b, filepath.Join(b.TempDir(), "data"))
	payload := []byte(`[{"id":"evt_1","amount":4500,"currency":"USD"}]`)
	b.SetBytes(int64(len(payload)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := l.Append(payload); err != nil {
			b.Fatal(err)
		}
	}
}
