package triangle

import "github.com/le-marais/claimsgen/internal/domain/shared"

// AccidentYears is a grid read at one month of every year, gross of
// recoveries. Row i is accident year StartYear+i; cell [i][k] is the
// cumulative amount of that year's claims by the valuation month of year
// StartYear+i+k, so the rows run from one cell per year down to one cell for
// the valuation year. Only claims occurring by the valuation month count. The
// Part triangles hold only claims from the months the valuation year has.
type AccidentYears struct {
	StartYear int
	Paid      [][]float64
	Incurred  [][]float64 // case outstanding plus gross paid
	// PartPaid and PartIncurred hold claims occurring no later in their year
	// than the valuation month.
	PartPaid     [][]float64
	PartIncurred [][]float64
	Actual       []float64 // gross paid in full, by claims occurring by the valuation month
}

// AccidentYearsAt reads a full accident-basis grid at the valuation month of
// every year from the grid's first to the valuation year.
func (g MonthlyGrid) AccidentYearsAt(valuation shared.Month) AccidentYears {
	startYear := g.StartMonth.Year()
	years := max(valuation.Year()-startYear+1, 0)
	shape := func() [][]float64 {
		cells := make([][]float64, years)
		for i := range cells {
			cells[i] = make([]float64, years-i)
		}
		return cells
	}
	out := AccidentYears{
		StartYear:    startYear,
		Paid:         shape(),
		Incurred:     shape(),
		PartPaid:     shape(),
		PartIncurred: shape(),
		Actual:       make([]float64, years),
	}
	origins := max(min(g.Origins(), shared.MonthsBetween(g.StartMonth, valuation)+1), 0)
	for o := range origins {
		origin := g.StartMonth.Add(o)
		i := origin.Year() - startYear
		inPart := origin.Month() <= valuation.Month()
		for _, paid := range g.Paid[o] {
			out.Actual[i] += paid
		}
		for k := range out.Paid[i] {
			// The number of development months of this origin month that
			// have passed by the valuation month of year StartYear+i+k.
			cutoff := shared.NewMonth(startYear+i+k, valuation.Month())
			n := max(min(shared.MonthsBetween(origin, cutoff)+1, g.DevPeriods), 0)
			var paid, incurred float64
			for d := range n {
				paid += g.Paid[o][d]
				// Incurred cells are case plus net paid, so recoveries are
				// added back.
				incurred += g.Incurred[o][d] + g.Paid[o][d] - g.PaidNet[o][d]
			}
			out.Paid[i][k] += paid
			out.Incurred[i][k] += incurred
			if inPart {
				out.PartPaid[i][k] += paid
				out.PartIncurred[i][k] += incurred
			}
		}
	}
	return out
}
