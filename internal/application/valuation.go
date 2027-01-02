package application

import (
	"fmt"
	"time"

	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/transaction"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
)

// Extract is what an insurer would have held at a valuation date: the
// policies incepted, claims reported and transactions dated by then, each
// claim's position, and the aggregates observed by then.
type Extract struct {
	Date       shared.Date
	Dataset    Dataset
	Positions  map[int]transaction.Position
	Aggregates Aggregates
}

// Open counts the claims not closed at the valuation date.
func (e Extract) Open() int {
	n := 0
	for _, c := range e.Dataset.Claims {
		if !c.Closed() {
			n++
		}
	}
	return n
}

// CheckValuationDate reports whether a run starting in startYear can be cut
// at date. Aggregates are monthly, so the date must be a month end, and it
// must leave at least one origin month.
func CheckValuationDate(date shared.Date, startYear int) error {
	if end := date.Month().End(); !date.Equal(end) {
		return fmt.Errorf("valuation date: %s is not a month end; use %s or %s", date, date.Month().Add(-1).End(), end)
	}
	if first := shared.NewMonth(startYear, time.January).End(); date.Before(first) {
		return fmt.Errorf("valuation date: %s is before the first month of the run ends, %s", date, first)
	}
	return nil
}

// CutAt cuts a run at a valuation date. ds and ag are the full run and its
// aggregates, and are not changed. Nothing in the extract depends on what
// happens after the date:
//
//   - claims keep their IDs, which follow report order, so an unreported
//     claim leaves no gap;
//   - transactions are renumbered, because they are numbered claim by claim
//     and the gaps would show how many movements each claim has to come;
//   - the aggregates lose the full run's annual triangles and earned premium,
//     which are fully developed.
//
// A book written through binders is an error: what is known of its policies
// depends on the premium declarations processed, not on inception.
func CutAt(ds Dataset, ag Aggregates, date shared.Date) (Extract, error) {
	if err := CheckValuationDate(date, ag.StartYear); err != nil {
		return Extract{}, err
	}
	if len(ds.Binders) > 0 || ds.Premium.Declarations != nil {
		return Extract{}, fmt.Errorf("valuation date: not supported for a book with binders or premium reporting; filter its files by processed_date instead")
	}
	ex := Extract{Date: date}
	for _, p := range ds.Policies {
		if !p.CoverStart.After(date) {
			ex.Dataset.Policies = append(ex.Dataset.Policies, p)
		}
	}
	for _, c := range ds.Claims {
		if known, ok := c.AsAt(date); ok {
			ex.Dataset.Claims = append(ex.Dataset.Claims, known)
		}
	}
	for _, tx := range ds.Transactions {
		if !tx.Date.After(date) {
			tx.ID = len(ex.Dataset.Transactions) + 1
			ex.Dataset.Transactions = append(ex.Dataset.Transactions, tx)
		}
	}
	ex.Positions = transaction.Positions(ex.Dataset.Transactions)
	ex.Aggregates = ag.observedBy(date.Month())
	return ex, nil
}

// observedBy keeps the origin months up to the valuation month. The date is a
// month end, so the cells on or before its diagonal are exactly what the cut
// ledger adds up to, and the exposure of those months is complete.
func (ag Aggregates) observedBy(month shared.Month) Aggregates {
	origins := min(len(ag.Exposure), shared.MonthsBetween(ag.Grid.StartMonth, month)+1)
	out := ag
	out.Grid = ag.Grid.ObservedBy(month)
	out.Exposure = ag.Exposure[:origins]
	out.Annual = triangle.AnnualSet{}
	out.EarnedPremium = nil
	return out
}
