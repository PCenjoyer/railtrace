package recon

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

const csvHeader = "id,payment,currency,amount,at\n"

func TestParseCSV(t *testing.T) {
	input := "\uFEFF\"amount\",currency,at,payment,id\r\n" +
		"\"-100\",GBP,1771000000,p-1,a\r\n120,USD,123,p-2,b\r\n"
	want := []Line{{"a", "p-1", "GBP", -100, 1771000000}, {"b", "p-2", "USD", 120, 123}}
	got, err := ParseCSV(strings.NewReader(input))
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestParseCSVRejectsWholeStatement(t *testing.T) {
	valid := csvHeader + "a,p,USD,1,1\n"
	for _, tt := range []struct{ input, reason string }{
		{"", "header"},
		{csvHeader, "no data"},
		{"id,id,currency,amount,at\n", "header"},
		{"id,payment,currency,amount,at,extra\n", "header"},
		{valid + "b,p,EUR,10\n", "line 3"},
		{valid + "\nb,p,EUR,10.00,1\n", "row 4: amount"},
		{valid + "b,p,EUR,2,today\n", "row 3: at"},
		{valid + "b,p,EUR,9223372036854775808,1\n", "row 3: amount"},
		{valid + "b,p,JPY,10,1\n", "row 3: currency"},
		{valid + "b,p,EUR,0,1\n", "row 3: amount"},
		{valid + "b,\"a\nb\",EUR,10,1\n", "row 3: invalid payment"},
		{valid + "b,\"oops,EUR,10,1\n", "line 3"},
	} {
		got, err := ParseCSV(strings.NewReader(tt.input))
		if got != nil || err == nil || !strings.Contains(err.Error(), tt.reason) {
			t.Errorf("input %q: got %+v and %v, want nil and %q", tt.input, got, err, tt.reason)
		}
	}

	r := io.MultiReader(strings.NewReader(valid), iotest.ErrReader(io.ErrUnexpectedEOF))
	if got, err := ParseCSV(r); got != nil || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("read failure: got %+v and %v", got, err)
	}
}

func TestParseCSVRowLimit(t *testing.T) {
	const line = "a,p,USD,1,1\n"
	input := csvHeader + strings.Repeat(line, maxCSVRows)
	if got, err := ParseCSV(strings.NewReader(input)); err != nil || len(got) != maxCSVRows {
		t.Fatalf("got %d rows: %v", len(got), err)
	}
	if got, err := ParseCSV(strings.NewReader(input + line)); got != nil || err == nil {
		t.Fatalf("expected rejection, got %d rows: %v", len(got), err)
	}
}

func TestWriteCSV(t *testing.T) {
	var out bytes.Buffer
	rows := []Row{{"-42", "GBP", "short", -80, -100, -20, []string{"-abc", "def"}}}
	if err := WriteCSV(&out, rows); err != nil {
		t.Fatal(err)
	}
	want := "payment,currency,status,expected,actual,delta,lines\n'-42,GBP,short,-80,-100,-20,'-abc|def\n"
	if got := out.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	r, w := io.Pipe()
	r.Close()
	defer w.Close()
	if err := WriteCSV(w, rows); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("ignored write failure")
	}
}

func TestWriteRussianCSV(t *testing.T) {
	rows := []Row{
		{Payment: "-p", Currency: "GBP", Status: "short", Expected: 100, Actual: 80, Delta: -20, Lines: []string{"-abc", "def"}},
		{Status: "matched"}, {Status: "missing"}, {Status: "bank_only"}, {Status: "over"},
	}
	var out bytes.Buffer
	if err := WriteRussianCSV(&out, rows); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(&out).ReadAll()
	if err != nil || len(records) != len(rows)+1 {
		t.Fatalf("unexpected CSV: %v %v", records, err)
	}
	if records[0][0] != "\uFEFFID платежа" || !strings.Contains(records[0][5], "центы или пенсы") {
		t.Fatalf("unexpected header: %v", records[0])
	}
	if got := strings.Join(records[1], ","); got != "'-p,GBP,Недоплата,100,80,-20,'-abc|def" {
		t.Fatalf("unexpected first row: %s", got)
	}
	for i, want := range []string{"Недоплата", "Совпадает", "Нет в выписке", "Только в банке", "Переплата"} {
		if got := records[i+1][2]; got != want {
			t.Errorf("row %d: got %q, want %q", i+1, got, want)
		}
	}
	r, w := io.Pipe()
	r.Close()
	defer w.Close()
	if err := WriteRussianCSV(w, rows); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("ignored BOM write failure")
	}
}

func TestWriteCSVEscapesFormulas(t *testing.T) {
	var out bytes.Buffer
	rows := []Row{{Payment: "=1+2", Currency: "+cmd", Status: "@sum", Lines: []string{"\t=SUM(1,2)"}}}
	if err := WriteCSV(&out, rows); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(&out).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 1, 2, 6} {
		if !strings.HasPrefix(records[1][i], "'") {
			t.Errorf("unescaped formula %q", records[1][i])
		}
	}
}
