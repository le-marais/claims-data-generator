package main

import (
	"fmt"
	"math"
	"slices"

	"github.com/le-marais/claimsgen/internal/domain/triangle"
)

// criteria picks the reference companies that make a fair benchmark:
// books with clean triangles that did not change their business or their
// reinsurance over the accident years, large enough that their factors are
// not mostly claim sampling noise. The two coefficients of variation are the tests Meyers used
// to select Schedule P triangles (CAS Monograph 1, 2015, appendix A). A zero
// bound switches its rule off.
type criteria struct {
	// MaxPremiumCV bounds the coefficient of variation of net earned premium
	// across the accident years. A book that grew or shrank sharply changed
	// its business.
	MaxPremiumCV float64
	// MaxNetToDirectCV bounds the coefficient of variation of each accident
	// year's net-to-direct earned premium ratio. A moving ratio is a changing
	// reinsurance programme, which moves net losses apart from the business
	// written.
	MaxNetToDirectCV float64
	// MinMeanPremium is the least mean net earned premium per accident year,
	// in the reference's units.
	MinMeanPremium float64
	// Exclude leaves companies out by judgement, keyed by Name, each with its
	// reason.
	Exclude map[string]string
}

// Reason says why c leaves r out, or returns "" when c selects r.
//
// Two data-quality rules always apply, the first two of the dataset
// selection in the multiplicative-error chain ladder paper (reserving-papers,
// appendix "Dataset selection"): no cumulative paid or incurred is negative,
// observed or developed, and no accident year's observed paid or incurred is
// zero throughout. A negative cumulative amount is a reporting error, not
// development, and an empty row is a book too small to have claims. Every
// accident year's net and direct premium must also be positive, because the
// ratios and the loss ratio need them.
func (c criteria) Reason(r company) string {
	if why, ok := c.Exclude[r.Name]; ok {
		return why
	}
	if why := dataQualityReason(r); why != "" {
		return why
	}
	if len(r.EarnedPremium) == 0 || len(r.DirectPremium) != len(r.EarnedPremium) {
		return "no net and direct premium for every accident year"
	}
	ratios := make([]float64, len(r.EarnedPremium))
	for i, net := range r.EarnedPremium {
		if net <= 0 || r.DirectPremium[i] <= 0 {
			return fmt.Sprintf("premium not positive in accident year %d", r.Paid.StartYear+i)
		}
		ratios[i] = net / r.DirectPremium[i]
	}
	if cv := coefficientOfVariation(r.EarnedPremium); c.MaxPremiumCV > 0 && cv >= c.MaxPremiumCV {
		return fmt.Sprintf("net premium varies too much (CV %.3f)", cv)
	}
	if cv := coefficientOfVariation(ratios); c.MaxNetToDirectCV > 0 && cv >= c.MaxNetToDirectCV {
		return fmt.Sprintf("net-to-direct ratio varies too much (CV %.3f)", cv)
	}
	if m := average(r.EarnedPremium); m < c.MinMeanPremium {
		return fmt.Sprintf("too small (mean net premium %.0f)", m)
	}
	return ""
}

// dataQualityReason says why r's triangles are unusable, or returns "".
func dataQualityReason(r company) string {
	measures := []struct {
		name                string
		observed, developed triangle.Triangle
	}{
		{"paid", r.Paid, r.DevelopedPaid},
		{"incurred", r.Incurred, r.DevelopedIncurred},
	}
	for _, m := range measures {
		for _, t := range []triangle.Triangle{m.observed, m.developed} {
			for i, row := range t.Cells {
				for lag, v := range row {
					if v < 0 {
						return fmt.Sprintf("negative cumulative %s in accident year %d at lag %d", m.name, t.StartYear+i, lag+1)
					}
				}
			}
		}
	}
	for _, m := range measures {
		for i, row := range m.observed.Cells {
			if len(row) > 0 && !slices.ContainsFunc(row, func(v float64) bool { return v != 0 }) {
				return fmt.Sprintf("no %s in accident year %d", m.name, m.observed.StartYear+i)
			}
		}
	}
	return ""
}

// selectCompanies returns the companies c selects, in their input order.
func selectCompanies(refs []company, c criteria) []company {
	out := make([]company, 0, len(refs))
	for _, r := range refs {
		if c.Reason(r) == "" {
			out = append(out, r)
		}
	}
	return out
}

// coefficientOfVariation is the population standard deviation of xs over its
// mean, or +Inf when the mean is not positive.
func coefficientOfVariation(xs []float64) float64 {
	m := average(xs)
	if math.IsNaN(m) || m <= 0 {
		return math.Inf(1)
	}
	ss := 0.0
	for _, x := range xs {
		ss += (x - m) * (x - m)
	}
	return math.Sqrt(ss/float64(len(xs))) / m
}

func average(xs []float64) float64 {
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}
