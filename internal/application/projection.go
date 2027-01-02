package application

import (
	"errors"
	"fmt"
	"time"

	"github.com/le-marais/claimsgen/internal/domain/lob"
	"github.com/le-marais/claimsgen/internal/domain/reserving"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
)

// noBinderProjection is why a book with annual binders has no projection.
const noBinderProjection = "not available for a book with annual binders"

// CoverProjection is the reserving methods' result for one cover.
type CoverProjection struct {
	// Section names the section of cover, and is empty for the whole book.
	Section    string
	Projection reserving.Projection
	// Paid and Incurred are the cumulative triangles behind the projection:
	// a row per accident year, a cell per age it has reached. They are nil
	// when there is no projection.
	Paid     [][]float64
	Incurred [][]float64
	// Unavailable says why there is no projection, and is empty when there is
	// one.
	Unavailable string
}

// ReserveProjection is what the reserving methods would have set at a
// valuation month, beside what the claims went on to cost.
type ReserveProjection struct {
	Valuation shared.Month
	// Years labels the accident years observed by the valuation month.
	Years []string
	Ages  []int // months from 1 January, one per development column
	// Covers holds the whole book, then each section of cover in order.
	Covers []CoverProjection
}

// CheckProjectionDate reports whether a run of the period can be projected at
// date, which must be a month end inside the period.
func CheckProjectionDate(date shared.Date, p shared.Period) error {
	if err := CheckValuationDate(date, p); err != nil {
		return err
	}
	if last := p.To.End(); date.After(last) {
		return fmt.Errorf("valuation date: %s is after the last month of the run ends, %s", date, last)
	}
	return nil
}

// ProjectReserves applies the reserving methods to a run of l over the period,
// as observed at the valuation month. Accident years are calendar years, and
// premium is what each had earned by then, whatever basis the run's own
// aggregates use.
func ProjectReserves(ds Dataset, l lob.LineOfBusiness, p shared.Period, valuation shared.Month) (ReserveProjection, error) {
	if err := p.Validate(); err != nil {
		return ReserveProjection{}, err
	}
	if !p.Contains(valuation.Start()) {
		return ReserveProjection{}, fmt.Errorf("valuation month: %s is outside the period %s", valuation, p)
	}
	observed := shared.Period{From: p.From, To: valuation}
	out := ReserveProjection{
		Valuation: valuation,
		Years:     make([]string, observed.Years()),
		Ages:      make([]int, observed.Years()),
	}
	for i := range out.Years {
		out.Years[i] = observed.YearLabel(observed.StartYear() + i)
		out.Ages[i] = int(valuation.Month()) + 12*i
	}
	var premiums [][]float64
	if !l.Book.AnnualBinders {
		premiums = earnedByCover(ds, observed, len(l.Claims.Sections))
	}
	names := append([]string{""}, sectionNames(l)...)
	out.Covers = make([]CoverProjection, len(names))
	for i, name := range names {
		cover := CoverProjection{Section: name}
		if l.Book.AnnualBinders {
			cover.Unavailable = noBinderProjection
		} else {
			data, err := reservingData(ds, i-1, p, valuation)
			if err != nil {
				return ReserveProjection{}, err
			}
			data.Premium = premiums[i]
			cover.Projection, err = reserving.Project(data)
			switch {
			case errors.Is(err, reserving.ErrNoFullYear):
				cover.Unavailable = err.Error()
			case err != nil:
				return ReserveProjection{}, err
			default:
				cover.Paid, cover.Incurred = data.Paid, data.Incurred
			}
		}
		out.Covers[i] = cover
	}
	return out, nil
}

// earnedByCover is the premium each calendar year of the period earned in it,
// for the whole book and then each section of cover. A book with no policies
// earned nothing on any of them.
func earnedByCover(ds Dataset, p shared.Period, sections int) [][]float64 {
	total, split := triangle.EarnedPremiumBySectionYear(ds.Policies, p)
	earned := append([][]float64{total}, split...)
	for len(earned) < 1+sections {
		earned = append(earned, make([]float64, p.Years()))
	}
	return earned
}

// reservingData is what the methods see of one cover's claims at the
// valuation month, all but the premium: the section of that index, or the
// whole book when it is negative.
func reservingData(ds Dataset, section int, p shared.Period, valuation shared.Month) (reserving.Data, error) {
	claims := ds.Claims
	if section >= 0 {
		claims = claimsOf(ds, []int{section})
	}
	// The accident basis does not read the policies, so they need no narrowing.
	grid, err := triangle.BuildMonthlyGrid(ds.Policies, claims, ds.Transactions, p.From, p.Months(), triangle.AccidentMonth)
	if err != nil {
		return reserving.Data{}, err
	}
	years := grid.AccidentYearsAt(valuation)
	return reserving.Data{
		Paid:         years.Paid,
		Incurred:     years.Incurred,
		PartPaid:     years.PartPaid,
		PartIncurred: years.PartIncurred,
		Actual:       years.Actual,
		ShortFirst:   p.From.Month() != time.January,
	}, nil
}
