package main

import (
	"math"
	"sort"

	"github.com/le-marais/claimsgen/internal/domain/triangle"
)

// company is one reference company's observed triangles and premium.
//
// Paid and incurred are net of reinsurance, as Schedule P reports them, and
// EarnedPremium is net premium to match, so the loss ratio is net over net.
type company struct {
	// Name is the company's NAIC group or company code, for example "10007".
	Name string
	// Company is the company's name as Schedule P reports it.
	Company string
	Paid    triangle.Triangle
	// Incurred is reported incurred: paid plus case on reported claims,
	// Schedule P incurred less its bulk and IBNR reserves (Part 2 less
	// Part 4), as Meyers (CAS Monograph 1, 2015) defines incurred losses.
	// Its generated counterpart, paid plus case, holds no reserve for
	// claims not yet reported, so neither side does (MR-16). Its developed
	// form is the loss ratio's numerator.
	Incurred triangle.Triangle
	// EarnedPremium is net earned premium by accident year, the loss
	// ratio's denominator.
	EarnedPremium []float64
	// DirectPremium is direct and assumed earned premium by accident year.
	// Its ratio to EarnedPremium tracks the company's reinsurance.
	DirectPremium []float64
	// DevelopedIncurred is Incurred completed with the company's later
	// reported development, so every origin year is valued at the same, full
	// age. The loss ratio is scored on it. The zero value means the later
	// development is not available, and Incurred is used instead.
	DevelopedIncurred triangle.Triangle
	// DevelopedPaid is Paid completed the same way. The paid shares are
	// scored on it; a company without it is left out of their bands.
	DevelopedPaid triangle.Triangle
}

// developedIncurred is the incurred triangle the loss ratio is scored on.
func (r company) developedIncurred() triangle.Triangle {
	if len(r.DevelopedIncurred.Cells) > 0 {
		return r.DevelopedIncurred
	}
	return r.Incurred
}

// bandLoPercentile and bandHiPercentile define the scored band. Widening them
// (towards 0 and 100) loosens the realism check.
const (
	bandLoPercentile = 5.0
	bandHiPercentile = 95.0
)

// percentile returns the linearly-interpolated p-th percentile (p in [0,100])
// of xs, where p=0 is the minimum and p=100 the maximum. It does not modify
// xs. Returns NaN for empty xs.
func percentile(xs []float64, p float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	sorted := append([]float64(nil), xs...)
	sort.Float64s(sorted)
	if len(sorted) == 1 {
		return sorted[0]
	}
	rank := p / 100 * float64(len(sorted)-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	return sorted[lo] + (rank-float64(lo))*(sorted[hi]-sorted[lo])
}

// bandFromValues is the P5-P95 range of the values observed for one metric.
func bandFromValues(xs []float64) triangle.Band {
	return triangle.Band{Lo: percentile(xs, bandLoPercentile), Hi: percentile(xs, bandHiPercentile)}
}

// ataBands returns, per development age, the band of volume-weighted
// age-to-age factors observed across the given triangles.
func ataBands(triangles []triangle.Triangle) []triangle.Band {
	return bandsByAge(triangles, triangle.Triangle.ATAFactors)
}

// bandsByAge returns, per development age, the band of one per-age metric
// observed across the given triangles, skipping NaN values.
func bandsByAge(triangles []triangle.Triangle, metric func(triangle.Triangle) []float64) []triangle.Band {
	var perAge [][]float64
	for _, t := range triangles {
		for age, f := range metric(t) {
			if math.IsNaN(f) {
				continue
			}
			for age >= len(perAge) {
				perAge = append(perAge, nil)
			}
			perAge[age] = append(perAge[age], f)
		}
	}
	bands := make([]triangle.Band, len(perAge))
	for age, xs := range perAge {
		bands[age] = bandFromValues(xs)
	}
	return bands
}

// usable drops reference companies that carry no scorable signal: no
// earned premium, or an all-zero incurred triangle. Percentile bands handle
// ordinary outliers; this is a backstop for degenerate data (for example
// future un-curated per-line-of-business references).
func usable(refs []company) []company {
	out := make([]company, 0, len(refs))
	for _, r := range refs {
		totalEP := 0.0
		for _, ep := range r.EarnedPremium {
			totalEP += ep
		}
		if totalEP <= 0 {
			continue
		}
		latest := 0.0
		for _, row := range r.Incurred.Cells {
			if len(row) > 0 {
				latest += row[len(row)-1]
			}
		}
		if latest <= 0 {
			continue
		}
		out = append(out, r)
	}
	return out
}

// rangesAcross returns the P5-P95 range of each metric the realism check
// compares, across the usable companies.
//
// The paid shares are taken on each company's paid completed with its later
// development (MR-17), and the loss ratio and its drift on its developed
// incurred rather than its latest diagonal, whose recent accident years are
// still immature (MR-4).
//
// The drift is relative to the companies' median drift (MR-15). Accident years
// 1998-2007 span the 2001-2004 hard market, which improved the later accident
// years of most companies alike, so their raw drifts centre below 1; the
// generator models no market cycle. Dividing by the median keeps the spread
// between companies and drops the level they share.
func rangesAcross(companies []company) triangle.ReferenceRanges {
	var paid, incurred, developedPaid []triangle.Triangle
	var ratios, drifts []float64
	for _, c := range usable(companies) {
		paid = append(paid, c.Paid)
		incurred = append(incurred, c.Incurred)
		if len(c.DevelopedPaid.Cells) > 0 {
			developedPaid = append(developedPaid, c.DevelopedPaid)
		}
		if lr, ok := triangle.LossRatio(c.developedIncurred(), c.EarnedPremium); ok {
			ratios = append(ratios, lr)
		}
		if d, ok := triangle.LossRatioDrift(c.developedIncurred(), c.EarnedPremium); ok {
			drifts = append(drifts, d)
		}
	}
	return triangle.ReferenceRanges{
		PaidATA:        ataBands(paid),
		IncurredATA:    ataBands(incurred),
		PaidShares:     bandsByAge(developedPaid, triangle.Triangle.DevelopmentShares),
		LossRatio:      bandFromValues(ratios),
		LossRatioDrift: bandFromValues(relativeToMedian(drifts)),
	}
}

// relativeToMedian divides xs by their median, keeping their spread and
// dropping the level they share. It returns xs unchanged when the median is
// not positive.
func relativeToMedian(xs []float64) []float64 {
	med := percentile(xs, 50)
	if math.IsNaN(med) || med <= 0 {
		return xs
	}
	out := make([]float64, len(xs))
	for i, x := range xs {
		out[i] = x / med
	}
	return out
}
