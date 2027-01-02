package triangle_test

import (
	"math"
	"testing"
	"time"

	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
)

// blankGrid is a full accident-basis grid with every cell zero.
func blankGrid(start shared.Month, origins, devs int) triangle.MonthlyGrid {
	cells := func() [][]float64 {
		out := make([][]float64, origins)
		for i := range out {
			out[i] = make([]float64, devs)
		}
		return out
	}
	reported := make([][]int, origins)
	for i := range reported {
		reported[i] = make([]int, devs)
	}
	return triangle.MonthlyGrid{
		Basis: triangle.AccidentMonth, StartMonth: start, DevPeriods: devs,
		Paid: cells(), PaidNet: cells(), Incurred: cells(), Reported: reported,
	}
}

// filledGrid starts in July 1998, so its first accident year is short, and
// runs to December 2001. Every cell holds a different amount, with recoveries.
func filledGrid() triangle.MonthlyGrid {
	g := blankGrid(shared.NewMonth(1998, time.July), 42, 30)
	for o := range g.Paid {
		for d := range g.Paid[o] {
			g.Paid[o][d] = float64(1000*(o+1) + d)
			g.PaidNet[o][d] = g.Paid[o][d] - float64(o+d)
			g.Incurred[o][d] = float64(500*(o+1) + 7*d)
		}
	}
	return g
}

func TestAccidentYearsAtHandWorked(t *testing.T) {
	g := blankGrid(jan1998, 24, 14)
	put := func(origin, d int, paid, net, caseAndNet float64) {
		g.Paid[origin][d], g.PaidNet[origin][d], g.Incurred[origin][d] = paid, net, caseAndNet
	}
	put(2, 0, 100, 90, 120) // March 1998, paid that month: 10 recovered
	put(2, 10, 50, 50, 5)   // the same claims, paid January 1999
	put(10, 0, 30, 30, 40)  // November 1998
	put(13, 0, 20, 20, 25)  // February 1999
	put(21, 0, 7, 7, 9)     // October 1999, after the valuation

	got := g.AccidentYearsAt(shared.NewMonth(1999, time.September))

	if got.StartYear != 1998 {
		t.Errorf("start year = %d, want 1998", got.StartYear)
	}
	// At September 1998 only the March claims exist. Gross incurred is
	// case and net paid plus what was recovered.
	sameCells(t, "paid", got.Paid, [][]float64{{100, 180}, {20}})
	sameCells(t, "incurred", got.Incurred, [][]float64{{130, 175}, {25}})
	// The November claims are not in the January to September part.
	sameCells(t, "part paid", got.PartPaid, [][]float64{{100, 150}, {20}})
	sameCells(t, "part incurred", got.PartIncurred, [][]float64{{130, 135}, {25}})
	sameCells(t, "actual", [][]float64{got.Actual}, [][]float64{{180, 20}})
}

func TestAccidentYearsAtDecemberIsTheAnnualTriangle(t *testing.T) {
	g := filledGrid()
	got := g.AccidentYearsAt(shared.NewMonth(2000, time.December))
	annual := g.AnnualTriangles(10)

	var paid, incurred [][]float64
	for i := range 3 {
		var p, in []float64
		for k := range 3 - i {
			p = append(p, annual.Paid.Cells[i][k])
			in = append(in, annual.Incurred.Cells[i][k]+annual.Paid.Cells[i][k]-annual.NetPaid.Cells[i][k])
		}
		paid, incurred = append(paid, p), append(incurred, in)
	}
	sameCells(t, "paid", got.Paid, paid)
	sameCells(t, "incurred", got.Incurred, incurred)
	sameCells(t, "part paid", got.PartPaid, paid)
	sameCells(t, "part incurred", got.PartIncurred, incurred)
}

func TestAccidentYearsAtMatchesADirectSum(t *testing.T) {
	g := filledGrid()
	cases := []struct {
		name      string
		valuation shared.Month
		years     int
	}{
		{"September", shared.NewMonth(2000, time.September), 3},
		// The first year has no claims at its own March, which precedes the
		// start month.
		{"before the start month's place in the year", shared.NewMonth(2000, time.March), 3},
		{"last month of the grid", shared.NewMonth(2001, time.December), 4},
		{"the first year alone", shared.NewMonth(1998, time.September), 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// sum adds the cells of one accident year's claims occurring by
			// the valuation month and no later in the year than lastMonth,
			// over movements up to the by month.
			sum := func(cells [][]float64, year int, lastMonth time.Month, by shared.Month) float64 {
				total := 0.0
				for o := range g.Paid {
					origin := g.StartMonth.Add(o)
					if origin.Year() != year || origin.Month() > lastMonth || shared.MonthsBetween(origin, c.valuation) < 0 {
						continue
					}
					for d := range g.DevPeriods {
						if shared.MonthsBetween(origin.Add(d), by) >= 0 {
							total += cells[o][d]
						}
					}
				}
				return total
			}
			gross := func(year int, lastMonth time.Month, by shared.Month) float64 {
				return sum(g.Incurred, year, lastMonth, by) + sum(g.Paid, year, lastMonth, by) - sum(g.PaidNet, year, lastMonth, by)
			}

			var paid, incurred, partPaid, partIncurred [][]float64
			var actual []float64
			for i := range c.years {
				year := 1998 + i
				var p, in, pp, pin []float64
				for k := range c.years - i {
					by := shared.NewMonth(year+k, c.valuation.Month())
					p = append(p, sum(g.Paid, year, time.December, by))
					in = append(in, gross(year, time.December, by))
					pp = append(pp, sum(g.Paid, year, c.valuation.Month(), by))
					pin = append(pin, gross(year, c.valuation.Month(), by))
				}
				paid, incurred = append(paid, p), append(incurred, in)
				partPaid, partIncurred = append(partPaid, pp), append(partIncurred, pin)
				// Paid in full, however late: past the grid's last cell.
				actual = append(actual, sum(g.Paid, year, time.December, g.StartMonth.Add(1000)))
			}

			got := g.AccidentYearsAt(c.valuation)
			sameCells(t, "paid", got.Paid, paid)
			sameCells(t, "incurred", got.Incurred, incurred)
			sameCells(t, "part paid", got.PartPaid, partPaid)
			sameCells(t, "part incurred", got.PartIncurred, partIncurred)
			sameCells(t, "actual", [][]float64{got.Actual}, [][]float64{actual})
		})
	}
}

func sameCells(t *testing.T, what string, got, want [][]float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s = %v, want %v", what, got, want)
		return
	}
	for i := range got {
		if len(got[i]) != len(want[i]) {
			t.Errorf("%s = %v, want %v", what, got, want)
			return
		}
		for k := range got[i] {
			if math.Abs(got[i][k]-want[i][k]) > 1e-6 {
				t.Errorf("%s = %v, want %v", what, got, want)
				return
			}
		}
	}
}
