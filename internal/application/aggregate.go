package application

import (
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
)

// developmentYears is the depth of the annual triangles the realism gate and
// the UI read: Schedule P triangles have ten development years.
const developmentYears = 10

// Aggregates is everything derived from a dataset by pure aggregation: the
// monthly grid and exposure on the requested origin basis, plus the annual
// triangles and earned premium the realism gate and the UI read.
//
// Annual and EarnedPremium are always on the accident basis whatever Basis is.
// Schedule P is an accident-year presentation, so the realism comparison and
// the UI's triangle tab must not change grain when the origin-basis knob
// moves; the knob governs the monthly output.
type Aggregates struct {
	Basis triangle.OriginBasis
	// Period is what the run covers. The grid and exposure hold its months,
	// and Annual and EarnedPremium the calendar years it touches, a part year
	// holding only its months in the period.
	Period        shared.Period
	Grid          triangle.MonthlyGrid
	Exposure      []triangle.MonthExposure
	Annual        triangle.AnnualSet
	EarnedPremium []float64
}

// Aggregate aggregates a generated dataset. It draws no randomness and mutates
// nothing, so it cannot affect the reproducibility of a run.
func Aggregate(ds Dataset, p shared.Period, basis triangle.OriginBasis) (Aggregates, error) {
	if err := basis.Validate(); err != nil {
		return Aggregates{}, err
	}
	if err := p.Validate(); err != nil {
		return Aggregates{}, err
	}
	start, months := p.From, p.Months()
	grid, err := triangle.BuildMonthlyGrid(ds.Policies, ds.Claims, ds.Transactions, start, months, basis, ds.Premium.Declarations...)
	if err != nil {
		return Aggregates{}, err
	}
	accident := grid
	if basis != triangle.AccidentMonth {
		accident, err = triangle.BuildMonthlyGrid(ds.Policies, ds.Claims, ds.Transactions, start, months, triangle.AccidentMonth)
		if err != nil {
			return Aggregates{}, err
		}
	}
	return Aggregates{
		Basis:         basis,
		Period:        p,
		Grid:          grid,
		Exposure:      triangle.ExposureByMonth(ds.Policies, start, months, basis),
		Annual:        accident.AnnualTriangles(developmentYears),
		EarnedPremium: triangle.EarnedPremiumByYear(ds.Policies, p),
	}, nil
}
