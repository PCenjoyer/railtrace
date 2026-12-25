package sweep

import (
	"strconv"

	"railtrace/internal/ledger"
	"railtrace/internal/recon"
)

// Generate builds exactly four deterministic deliveries per payment, with a
// repeating fault schedule. Out-of-range requests return an empty input.
func Generate(payments int) Input {
	if payments < 0 || payments > MaxDeliveries/4 {
		return Input{}
	}
	in := Input{Events: make([]ledger.Event, 3*payments), Lines: make([]recon.Line, payments)}
	currencies := [...]string{"USD", "EUR", "GBP"}
	for i := range payments {
		id := strconv.Itoa(i + 1)
		payment := "pay-" + id
		currency := currencies[i%3]
		amount := 500 + int64(i)*7919%250_000
		at := int64(1_770_000_000 + i*10)
		auth := ledger.Event{
			ID: "auth-" + id, Payment: payment, Kind: ledger.Authorize,
			Amount: amount, Currency: currency, At: at,
		}
		capture, settle := auth, auth
		capture.ID, capture.Kind, capture.At = "cap-"+id, ledger.Capture, at+1
		settle.ID, settle.Kind, settle.At = "set-"+id, ledger.Settle, at+2
		line := recon.Line{ID: "bank-" + id, Payment: payment, Currency: currency, Amount: amount, At: at + 3}
		switch i % 100 {
		case 1:
			line.Amount -= 125
		case 2:
			line.Amount += 125
		case 3:
			line.Currency = currencies[(i+1)%3]
		case 4:
			settle = capture // Exact provider retry instead of a settlement.
		case 5:
			line = in.Lines[i-1] // Exact statement retry, leaving a gap.
		case 6:
			settle.ID = in.Events[3*(i-1)].ID // ID reused across payments.
		case 7:
			line.ID = in.Lines[i-1].ID
		case 8:
			settle.Amount++ // Business-rule rejection.
		case 9:
			settle.Kind, settle.ID = ledger.Refund, "ref-"+id
			line.Amount = -amount
		}
		// Out-of-order delivery exercises canonical posting order.
		in.Events[3*i], in.Events[3*i+1], in.Events[3*i+2] = auth, settle, capture
		in.Lines[i] = line
	}
	return in
}
