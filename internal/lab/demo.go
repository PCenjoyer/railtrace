package lab

import (
	"fmt"
	"time"

	"railtrace/internal/ledger"
	"railtrace/internal/recon"
)

// Demo generates a reproducible workday. Money and IDs are entirely synthetic.
func Demo() []Batch {
	start := time.Date(2026, 3, 18, 8, 0, 0, 0, time.UTC).Unix()
	batches := make([]Batch, 12)
	for h := range batches {
		batches[h].Label = fmt.Sprintf("%02d:00 UTC · Clearing cycle", 8+h)
	}
	// Number of USD payments per half hour. A late capture in cycle 7
	// unlocks a previously rejected settlement from cycle 2.
	volumes := []int{3, 5, 4, 8, 7, 9, 12, 10, 14, 9, 7, 8, 5, 9, 11, 10, 14, 17, 13, 9, 10, 7, 6, 4}
	n := 84000
	for slot, count := range volumes {
		b := &batches[slot/2]
		for j := 0; j < count+2; j++ {
			n++
			code := "USD"
			if j >= count {
				code = "EUR"
				if slot%2 != 0 {
					code = "GBP"
				}
			}
			amount := int64(18000 + (n*7919)%83000)
			at := start + int64(slot*1800+j*60)
			key := fmt.Sprintf("pay_%d", n)
			switch n {
			case 84021:
				code = "USD"
				amount = 328500
			case 84057:
				code = "USD"
				amount = 162000
			case 84094, 84118, 84168, 84181:
				code = "USD"
			}
			event := func(kind string, offset, value int64) ledger.Event {
				return ledger.Event{ID: fmt.Sprintf("%s_%d", kind, n), Payment: key, Kind: kind, Currency: code, Amount: value, At: at + offset}
			}
			line := recon.Line{ID: fmt.Sprintf("bank_%d", n), Payment: key, Currency: code, Amount: amount, At: at + 180}
			if n == 84118 {
				line.Amount = 89500
				b.Lines = append(b.Lines, line)
				continue
			}
			auth, capture, settle := event("authorize", 0, amount), event("capture", 42, amount), event("settle", 150, amount)
			b.Events = append(b.Events, auth)
			if n == 84021 {
				batches[6].Events = append(batches[6].Events, capture)
				batches[6].Label = "14:00 UTC · Delayed capture"
			} else {
				b.Events = append(b.Events, capture)
			}
			b.Events = append(b.Events, settle)
			switch n {
			case 84021, 84181:
				continue
			case 84057:
				second := line
				second.ID = "bank_84057_B"
				second.At += 54
				b.Lines = append(b.Lines, second)
			case 84094:
				line.Amount -= 25500
			case 84168:
				line.Amount -= 12850
			default:
				if n%11 == 0 {
					b.Events = append(b.Events, event("refund", 160, 5400))
					line.Amount -= 5400
				}
				if n%23 == 0 {
					b.Events = append(b.Events, capture)
				}
				if n%53 == 0 {
					b.Events = append(b.Events, event("refund", 220, amount+1))
				}
				if n%67 == 0 {
					b.Events = append(b.Events, event("settle", 150, amount+1))
				}
				if n%31 == 0 {
					b.Lines = append(b.Lines, line)
				}
			}
			b.Lines = append(b.Lines, line)
		}
	}
	return batches
}
