// Package reserving applies standard reserving methods to accident-year
// triangles, mechanically and with no judgement.
package reserving

import (
	"errors"
	"math"
	"slices"
)

// Data is what the methods see at a valuation date. The triangles are
// cumulative and share one shape: row i has one cell fewer than row i-1, and
// the last row, the valuation year, has one cell. Premium holds one value per
// accident year.
type Data struct {
	Paid     [][]float64
	Incurred [][]float64
	// PartPaid and PartIncurred hold only claims from the months the
	// valuation year has. Their factors develop the valuation year.
	PartPaid     [][]float64
	PartIncurred [][]float64
	Premium      []float64 // earned by the valuation date, per accident year
	Actual       []float64 // what each year's claims go on to cost, per accident year
	ShortFirst   bool      // the first year is short: left out of the factors and the Cape Cod ratio
}

// The methods' IDs, as Method.ID holds them.
const (
	PaidChainLadder     = "paid_chain_ladder"
	IncurredChainLadder = "incurred_chain_ladder"
	PaidCapeCod         = "paid_cape_cod"
	IncurredCapeCod     = "incurred_cape_cod"
)

// Method is one method's result.
type Method struct {
	ID        string
	Ultimates []float64
	Reserve   float64 // the ultimates less gross paid to date
	// Factors and PartFactors are age-to-age, from all claims and from the
	// part year's months.
	Factors     []float64
	PartFactors []float64
	LossRatio   float64 // Cape Cod only
	// Unavailable says why there is no result, and is empty when there is one.
	Unavailable string
}

// Projection is every method's result beside the actual.
type Projection struct {
	LatestPaid     []float64
	LatestIncurred []float64
	Actual         []float64
	ActualReserve  float64  // actual less gross paid to date
	Methods        []Method // paid and incurred chain ladder, then paid and incurred Cape Cod
}

// ErrNoFullYear is returned when there is no older year to take factors from.
var ErrNoFullYear = errors.New("needs at least one full accident year before the valuation year")

// halfCent is the smallest amount that is not floating point residue from
// summing amounts in cents.
const halfCent = 0.005

// Project applies the four methods.
func Project(d Data) (Projection, error) {
	first := 0
	if d.ShortFirst {
		first = 1
	}
	if len(d.Paid)-first < 2 {
		return Projection{}, ErrNoFullYear
	}
	p := Projection{
		LatestPaid:     latest(d.Paid),
		LatestIncurred: latest(d.Incurred),
		Actual:         slices.Clone(d.Actual),
	}
	paidToDate := sum(p.LatestPaid)
	p.ActualReserve = sum(p.Actual) - paidToDate

	paid := develop(d.Paid, d.PartPaid, first)
	incurred := develop(d.Incurred, d.PartIncurred, first)
	p.Methods = []Method{
		paid.chainLadder(PaidChainLadder, p.LatestPaid),
		incurred.chainLadder(IncurredChainLadder, p.LatestIncurred),
		paid.capeCod(PaidCapeCod, p.LatestPaid, d.Premium, first),
		incurred.capeCod(IncurredCapeCod, p.LatestIncurred, d.Premium, first),
	}
	for i := range p.Methods {
		if m := &p.Methods[i]; m.Unavailable == "" {
			m.Reserve = sum(m.Ultimates) - paidToDate
		}
	}
	return p, nil
}

// development is the factors of one pair of triangles and what they make of
// each accident year.
type development struct {
	factors, partFactors []float64
	cumulative           []float64 // from each year's latest age to the last age
}

// develop takes factors from rows first onwards. The last row is the
// valuation year and is developed with the part factors.
func develop(full, part [][]float64, first int) development {
	years := len(full)
	dev := development{
		factors:     ageToAge(full[first:], years-1),
		partFactors: ageToAge(part[first:], years-1),
		cumulative:  make([]float64, years),
	}
	for i, row := range full {
		factors := dev.factors
		if i == years-1 {
			factors = dev.partFactors
		}
		c := 1.0
		for _, f := range factors[len(row)-1:] {
			c *= f
		}
		dev.cumulative[i] = c
	}
	return dev
}

// ageToAge returns n volume-weighted factors over all years. A factor with
// nothing to divide by is 1.
func ageToAge(cells [][]float64, n int) []float64 {
	factors := make([]float64, n)
	for k := range factors {
		var from, to float64
		for _, row := range cells {
			if len(row) > k+1 {
				from += row[k]
				to += row[k+1]
			}
		}
		if math.Abs(to) < halfCent {
			to = 0
		}
		factors[k] = 1
		if from >= halfCent {
			factors[k] = to / from
		}
	}
	return factors
}

func (d development) chainLadder(id string, latest []float64) Method {
	m := Method{ID: id, Factors: slices.Clone(d.factors), PartFactors: slices.Clone(d.partFactors)}
	m.Ultimates = make([]float64, len(latest))
	for i, v := range latest {
		m.Ultimates[i] = v * d.cumulative[i]
	}
	return m
}

// percentDeveloped is one over the cumulative factor. A cumulative factor
// that is not positive gives nothing to divide by, and counts as 1.
func (d development) percentDeveloped(i int) float64 {
	if d.cumulative[i] > 0 {
		return 1 / d.cumulative[i]
	}
	return 1
}

// capeCod takes the loss ratio from rows first onwards. A year before first
// keeps its latest amount.
func (d development) capeCod(id string, latest, premium []float64, first int) Method {
	m := Method{ID: id, Factors: slices.Clone(d.factors), PartFactors: slices.Clone(d.partFactors)}
	var claims, used float64
	for i := first; i < len(latest); i++ {
		claims += latest[i]
		used += premium[i] * d.percentDeveloped(i)
	}
	if used <= 0 {
		m.Unavailable = "needs earned premium"
		return m
	}
	m.LossRatio = claims / used
	m.Ultimates = slices.Clone(latest)
	for i := first; i < len(latest); i++ {
		m.Ultimates[i] += m.LossRatio * premium[i] * (1 - d.percentDeveloped(i))
	}
	return m
}

// latest returns each row's last cell.
func latest(cells [][]float64) []float64 {
	out := make([]float64, len(cells))
	for i, row := range cells {
		out[i] = row[len(row)-1]
	}
	return out
}

func sum(values []float64) float64 {
	total := 0.0
	for _, v := range values {
		total += v
	}
	return total
}
