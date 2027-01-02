package transaction

import "github.com/le-marais/claimsgen/internal/domain/shared"

// Position is a claim's state folded from its ledger rows.
type Position struct {
	Paid        shared.Money // payments, gross of recoveries
	Recovered   shared.Money // salvage and subrogation received
	Outstanding shared.Money // the case estimate still held
}

// Positions folds a ledger into each claim's position, by claim ID. A claim
// with no rows is absent, which reads as a zero position.
func Positions(txs []Transaction) map[int]Position {
	out := map[int]Position{}
	for _, tx := range txs {
		p := out[tx.ClaimID]
		switch {
		case tx.Type == Payment:
			p.Paid += tx.Amount
		case tx.Type.IsRecovery():
			p.Recovered += tx.Amount
		default:
			p.Outstanding += tx.Amount
		}
		out[tx.ClaimID] = p
	}
	return out
}
