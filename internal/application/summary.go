package application

import (
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/transaction"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
)

// YearSummary aggregates one calendar year of the run, or the months of it in
// the run's period: policies by cover start, claims and paid amounts by
// occurrence. Every claim runs to closure, so Paid is the ultimate and equals
// final incurred (gross of recoveries). NilClaims counts claims closed without
// payment at their first close.
type YearSummary struct {
	Year int
	// Label names the year, with its months when the period holds only part
	// of it (see shared.Period.YearLabel).
	Label         string
	Policies      int
	Claims        int
	NilClaims     int
	EarnedPremium float64
	Paid          float64
	// Recovered is salvage plus subrogation received, by occurrence year.
	Recovered float64
	// Reopened counts claims with a reopen episode, by occurrence year.
	Reopened int
}

// LossRatio is Paid over EarnedPremium; ok is false when there is no premium.
func (s YearSummary) LossRatio() (float64, bool) {
	if s.EarnedPremium <= 0 {
		return 0, false
	}
	return s.Paid / s.EarnedPremium, true
}

// SummaryReport is the per-year table plus a grand total row (Total.Year and
// Total.Label are unused).
type SummaryReport struct {
	Years []YearSummary
	Total YearSummary
}

// Summarize aggregates the dataset per calendar year the period touches,
// counting only what falls in the period: a policy counts when its cover
// starts in it, so one written before it adds premium but no count.
func Summarize(ds Dataset, period shared.Period) SummaryReport {
	startYear := period.StartYear()
	rows := make([]YearSummary, period.Years())
	for i := range rows {
		rows[i].Year = startYear + i
		rows[i].Label = period.YearLabel(startYear + i)
	}
	for _, p := range ds.Policies {
		if period.Contains(p.CoverStart) {
			rows[p.CoverStart.Year()-startYear].Policies++
		}
	}
	for i, ep := range triangle.EarnedPremiumByYear(ds.Policies, period) {
		rows[i].EarnedPremium = ep
	}
	occurrenceYear := make(map[int]int, len(ds.Claims))
	for _, c := range ds.Claims {
		if period.Contains(c.OccurrenceDate) {
			i := c.OccurrenceDate.Year() - startYear
			occurrenceYear[c.ID] = c.OccurrenceDate.Year()
			rows[i].Claims++
			if c.Nil() {
				rows[i].NilClaims++
			}
			if c.Reopened() {
				rows[i].Reopened++
			}
		}
	}
	for _, tx := range ds.Transactions {
		year, ok := occurrenceYear[tx.ClaimID]
		if !ok {
			continue
		}
		i := year - startYear
		switch {
		case tx.Type == transaction.Payment:
			rows[i].Paid += tx.Amount.Dollars()
		case tx.Type.IsRecovery():
			rows[i].Recovered += tx.Amount.Dollars()
		}
	}
	var total YearSummary
	for _, r := range rows {
		total.Policies += r.Policies
		total.Claims += r.Claims
		total.NilClaims += r.NilClaims
		total.EarnedPremium += r.EarnedPremium
		total.Paid += r.Paid
		total.Recovered += r.Recovered
		total.Reopened += r.Reopened
	}
	return SummaryReport{Years: rows, Total: total}
}
