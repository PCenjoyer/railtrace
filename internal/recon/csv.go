package recon

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const maxCSVRows = 10_000

// ParseCSV reads an all-or-nothing statement with an optional UTF-8 BOM.
// The header must name each column once, in any order. Callers handling
// untrusted uploads should also limit the byte size of the reader.
func ParseCSV(r io.Reader) ([]Line, error) {
	buf := bufio.NewReader(r)
	if prefix, _ := buf.Peek(3); string(prefix) == "\uFEFF" {
		_, _ = buf.Discard(3)
	}
	reader := csv.NewReader(buf)
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("statement header: %w", err)
	}
	required := []string{"id", "payment", "currency", "amount", "at"}
	columns := make(map[string]int, len(required))
	for i, name := range header {
		columns[name] = i
	}
	for _, name := range required {
		if _, ok := columns[name]; !ok || len(header) != len(required) {
			return nil, errors.New("statement header must contain exactly id,payment,currency,amount,at")
		}
	}
	var lines []Line
	for {
		fields, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("statement: %w", err)
		}
		row, _ := reader.FieldPos(0)
		if len(lines) == maxCSVRows {
			return nil, fmt.Errorf("row %d: statement exceeds %d rows", row, maxCSVRows)
		}
		amount, err := strconv.ParseInt(fields[columns["amount"]], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("row %d: amount must be integer minor units", row)
		}
		at, err := strconv.ParseInt(fields[columns["at"]], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("row %d: at must be integer Unix seconds", row)
		}
		line := Line{
			ID:       fields[columns["id"]],
			Payment:  fields[columns["payment"]],
			Currency: fields[columns["currency"]],
			Amount:   amount,
			At:       at,
		}
		if err := Validate(line); err != nil {
			return nil, fmt.Errorf("row %d: %w", row, err)
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return nil, errors.New("statement has no data rows")
	}
	return lines, nil
}

// WriteCSV exports a review report, not a re-importable statement.
// Preserve signed amounts as numbers and guard spreadsheet text cells.
func WriteCSV(w io.Writer, rows []Row) error {
	header := []string{"payment", "currency", "status", "expected", "actual", "delta", "lines"}
	return writeCSV(w, rows, header, nil)
}

// WriteRussianCSV adds a UTF-8 BOM for Excel and localizes the column names
// and statuses. Identifiers and signed minor-unit amounts keep their meaning.
func WriteRussianCSV(w io.Writer, rows []Row) error {
	if _, err := io.WriteString(w, "\uFEFF"); err != nil {
		return err
	}
	header := []string{
		"ID платежа", "Валюта", "Статус", "По учёту (центы или пенсы)",
		"По выписке (центы или пенсы)", "Разница (центы или пенсы)", "ID строк выписки",
	}
	statuses := map[string]string{
		"missing": "Нет в выписке", "bank_only": "Только в банке",
		"short": "Недоплата", "over": "Переплата", "matched": "Совпадает",
	}
	return writeCSV(w, rows, header, statuses)
}

func writeCSV(w io.Writer, rows []Row, header []string, statuses map[string]string) error {
	out := csv.NewWriter(w)
	if err := out.Write(header); err != nil {
		return err
	}
	for _, row := range rows {
		status := row.Status
		if label, ok := statuses[status]; ok {
			status = label
		}
		if err := out.Write([]string{
			csvText(row.Payment), csvText(row.Currency), csvText(status),
			strconv.FormatInt(row.Expected, 10), strconv.FormatInt(row.Actual, 10),
			strconv.FormatInt(row.Delta, 10), csvText(strings.Join(row.Lines, "|")),
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func csvText(s string) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) > 0 && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + s
	}
	return s
}
