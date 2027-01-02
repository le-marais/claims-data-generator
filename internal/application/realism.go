package application

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/le-marais/claimsgen/internal/domain/claim"
	"github.com/le-marais/claimsgen/internal/domain/lob"
	"github.com/le-marais/claimsgen/internal/domain/policy"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/transaction"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
)

// RealismCheck is an optional check of a run against published data: the
// Schedule P reference line to compare it with, and the sections of cover to
// compare, together and by name. The user chooses both. It is evaluation, not
// simulation, so neither a line of business nor a preset carries one.
type RealismCheck struct {
	Line     string
	Sections []string
}

// SectionIndices resolves the check's sections to their indices among l's
// sections of cover, in the check's order. Choosing no section, one l does
// not have, or the same one twice is an error.
func (c RealismCheck) SectionIndices(l lob.LineOfBusiness) ([]int, error) {
	if len(c.Sections) == 0 {
		return nil, fmt.Errorf("sections: choose at least one of %s", strings.Join(sectionNames(l), ", "))
	}
	out := make([]int, 0, len(c.Sections))
	for _, name := range c.Sections {
		i := slices.IndexFunc(l.Claims.Sections, func(s lob.SectionParams) bool { return s.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("sections: %s has no section %q; choose from %s", l.Name, name, strings.Join(sectionNames(l), ", "))
		}
		if slices.Contains(out, i) {
			return nil, fmt.Errorf("sections: %q is listed twice", name)
		}
		out = append(out, i)
	}
	return out, nil
}

// Reference returns the reference line the check names.
func (c RealismCheck) Reference() (ReferenceLine, error) {
	lines := ReferenceLines()
	ids := make([]string, len(lines))
	for i, l := range lines {
		if l.ID == c.Line {
			return l, nil
		}
		ids[i] = l.ID
	}
	return ReferenceLine{}, fmt.Errorf("reference: unknown line %q; choose from %s", c.Line, strings.Join(ids, ", "))
}

func sectionNames(l lob.LineOfBusiness) []string {
	names := make([]string, len(l.Claims.Sections))
	for i, s := range l.Claims.Sections {
		names[i] = s.Name
	}
	return names
}

// RealismResult is the outcome of a RealismCheck.
type RealismResult struct {
	Report    triangle.Report
	Reference ReferenceLine
	Sections  []string
	// PaidShare is the share of the run's gross paid that is on the checked
	// sections' claims in the checked years: how much of the run the result
	// speaks for.
	PaidShare float64
	// LeftOut labels the part years of the period, which the check does not
	// compare.
	LeftOut []string
}

// RunRealismCheck compares a run of l over the period with the reference and
// on the sections the check names. It compares the period's whole calendar
// years only.
func RunRealismCheck(ds Dataset, l lob.LineOfBusiness, p shared.Period, check RealismCheck) (RealismResult, error) {
	ref, err := check.Reference()
	if err != nil {
		return RealismResult{}, err
	}
	sections, err := check.SectionIndices(l)
	if err != nil {
		return RealismResult{}, err
	}
	report, err := EvaluateRealism(ds, p, sections, ref.Ranges)
	if err != nil {
		return RealismResult{}, err
	}
	whole, _ := p.WholeYears() // there are some, or EvaluateRealism failed
	var leftOut []string
	for year := p.StartYear(); year < p.StartYear()+p.Years(); year++ {
		if !whole.Contains(shared.NewDate(year, time.January, 1)) {
			leftOut = append(leftOut, p.YearLabel(year))
		}
	}
	return RealismResult{
		Report:    report,
		Reference: ref,
		Sections:  slices.Clone(check.Sections),
		PaidShare: paidShare(ds, sections, whole),
		LeftOut:   leftOut,
	}, nil
}

// paidShare is the share of a dataset's gross paid that is on the given
// sections' claims occurring in the period, 0 when nothing was paid.
func paidShare(ds Dataset, sections []int, p shared.Period) float64 {
	in := make(map[int]bool, len(ds.Claims))
	for _, c := range ds.Claims {
		in[c.ID] = slices.Contains(sections, c.Section) && p.Contains(c.OccurrenceDate)
	}
	var checked, total float64
	for _, tx := range ds.Transactions {
		if tx.Type != transaction.Payment {
			continue
		}
		total += tx.Amount.Dollars()
		if in[tx.ClaimID] {
			checked += tx.Amount.Dollars()
		}
	}
	if total == 0 {
		return 0
	}
	return checked / total
}

// EvaluateRealism scores the scored sections of a dataset against the bands
// observed across the reference companies (see SectionComparison). sections
// are the indices of the scored sections; empty scores the whole book. It
// backs the optional realism check, and the test gate that keeps the shipped
// presets calibrated.
func EvaluateRealism(ds Dataset, p shared.Period, sections []int, ref triangle.ReferenceRanges) (triangle.Report, error) {
	c, err := SectionComparison(ds, p, sections)
	if err != nil {
		return triangle.Report{}, err
	}
	return triangle.Compare(c, ref), nil
}

// CheckRealismPeriod reports whether a run of the period can be checked: the
// references are accident years, so it needs a whole January to December year.
// Callers ask before spending time on the run.
func CheckRealismPeriod(p shared.Period) error {
	if _, ok := p.WholeYears(); !ok {
		return fmt.Errorf("realism check: needs at least one whole calendar year, got %s", p)
	}
	return nil
}

// SectionComparison builds what the realism gate scores: the accident-year
// triangles and earned premium of the given sections of cover together, their
// claims against each policy's premium for those sections, or of the whole
// book when sections is empty. A motor book is compared on its third-party
// sections, because the Schedule P auto references are liability lines with
// no physical damage in them, so own-damage claims are left out rather than
// bent to liability development speed. Only the period's whole calendar years
// are compared, and a period with none is an error. Paid is net of salvage
// and subrogation to match Schedule P, which reports paid losses net of
// recoveries. Incurred is paid plus case, the counterpart of the reference's
// reported incurred (MR-16).
//
// The triangles are the monthly grid coarsened to annual, like every other
// aggregate view. Schedule P is an accident-year presentation, so the
// comparison is always on the accident basis. It values every company at age
// 10, so development after age 10 is dropped rather than folded into the last
// age as the UI's triangles do (MR-18): the last factors, the paid shares and
// the loss ratio then compare the same age on both sides, on a long-tail line
// as on a short one.
func SectionComparison(ds Dataset, p shared.Period, sections []int) (triangle.Comparison, error) {
	if err := p.Validate(); err != nil {
		return triangle.Comparison{}, err
	}
	if err := CheckRealismPeriod(p); err != nil {
		return triangle.Comparison{}, err
	}
	whole, _ := p.WholeYears()
	policies, claims := ds.Policies, ds.Claims
	if len(sections) > 0 {
		policies, claims = sectionsOf(ds, sections)
	}
	grid, err := triangle.BuildMonthlyGrid(policies, claims, ds.Transactions, whole.From, whole.Months(), triangle.AccidentMonth)
	if err != nil {
		return triangle.Comparison{}, err
	}
	annual := grid.Coarsen(triangle.Annual, developmentYears, false)
	return triangle.Comparison{
		Paid:          annual.Cumulative(triangle.MeasurePaidNet),
		Incurred:      annual.Cumulative(triangle.MeasureIncurred),
		EarnedPremium: triangle.EarnedPremiumByYear(policies, whole),
	}, nil
}

// sectionsOf narrows a dataset to some sections of cover: every policy
// carrying only those sections' premium, and their claims. The grid builder
// skips transactions of claims it is not given, so the full ledger can be
// passed alongside.
func sectionsOf(ds Dataset, sections []int) ([]policy.Policy, []claim.Claim) {
	policies := make([]policy.Policy, len(ds.Policies))
	for i, p := range ds.Policies {
		p.Premium = 0
		for _, s := range sections {
			p.Premium += p.SectionPremiums[s]
		}
		policies[i] = p
	}
	return policies, claimsOf(ds, sections)
}

// claimsOf is a dataset's claims on some sections of cover, in their order.
func claimsOf(ds Dataset, sections []int) []claim.Claim {
	var claims []claim.Claim
	for _, c := range ds.Claims {
		if slices.Contains(sections, c.Section) {
			claims = append(claims, c)
		}
	}
	return claims
}

// Reference line IDs: the Schedule P lines a run can be checked against.
const (
	PrivatePassengerAuto = "private_passenger_auto"
	CommercialAuto       = "commercial_auto"
)

// ReferenceLine is a Schedule P line a run can be checked against: the range
// of each metric across its selected companies, how many there are, and the
// least net premium each writes a year, in dollars.
type ReferenceLine struct {
	ID         string
	Label      string
	Companies  int
	MinPremium float64
	Ranges     triangle.ReferenceRanges
}

// ReferenceLines lists the lines a run can be checked against. The ranges are
// constants, derived by tools/reference-ranges: the repository holds no
// company's data.
func ReferenceLines() []ReferenceLine { return slices.Clone(referenceLines) }
