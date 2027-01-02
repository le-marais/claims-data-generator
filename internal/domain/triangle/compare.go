package triangle

import (
	"fmt"
	"math"
	"strings"
)

// Comparison is a generated dataset's aggregates, ready to score.
type Comparison struct {
	Paid Triangle
	// Incurred is reported incurred, paid plus case, the counterpart of the
	// reference's Schedule P incurred less its bulk and IBNR reserves (MR-16).
	// Its value at the last age is the loss ratio's numerator.
	Incurred      Triangle
	EarnedPremium []float64
}

// Band is the P5-P95 range of one metric observed across reference companies.
type Band struct {
	Lo, Hi float64
}

func (b Band) contains(v float64) bool {
	return v >= b.Lo && v <= b.Hi
}

// ReferenceRanges is what a run is compared with: the range of each metric
// across a pool of reference companies. It holds no company's own figures.
// tools/reference-ranges derives it.
type ReferenceRanges struct {
	// PaidATA and IncurredATA are by the age a factor develops from, and
	// PaidShares by the age the share is taken at, each from age 1.
	PaidATA, IncurredATA, PaidShares []Band
	LossRatio                        Band
	// LossRatioDrift is relative to the pool's median drift, which leaves out
	// the market cycle the companies share (MR-15): the generator has none.
	LossRatioDrift Band
}

// AgeCheck scores one development age against a band. Age is 1-based: for a
// factor, the development period it develops from, so age 1 is the factor
// from period 1 to 2; for a share, the period the share is taken at.
type AgeCheck struct {
	Age    int
	Value  float64
	Band   Band
	Within bool
}

// Check scores one scalar metric against a band.
type Check struct {
	Value  float64
	Band   Band
	Within bool
}

// Report is the outcome of comparing generated data to the reference set.
type Report struct {
	PaidATA     []AgeCheck
	IncurredATA []AgeCheck
	// PaidShares scores paid to date at each age as a share of paid at the
	// last age (MR-17). Each factor can sit inside its own band while the
	// pattern they compound to does not.
	PaidShares     []AgeCheck
	LossRatio      Check
	LossRatioDrift Check
}

// Pass reports whether every checked metric fell inside its band.
func (r Report) Pass() bool {
	outside, _ := r.Outside()
	return outside == 0
}

// Outside counts the checked metrics that fell outside their band, and all
// the checked metrics.
func (r Report) Outside() (outside, total int) {
	count := func(within bool) {
		total++
		if !within {
			outside++
		}
	}
	for _, checks := range [][]AgeCheck{r.PaidATA, r.IncurredATA, r.PaidShares} {
		for _, c := range checks {
			count(c.Within)
		}
	}
	count(r.LossRatio.Within)
	count(r.LossRatioDrift.Within)
	return outside, total
}

func (r Report) String() string {
	var b strings.Builder
	writeChecks := func(name string, checks []AgeCheck) {
		for _, c := range checks {
			fmt.Fprintf(&b, "%s ATA age %d-%d: %.4f in [%.4f, %.4f] = %v\n",
				name, c.Age, c.Age+1, c.Value, c.Band.Lo, c.Band.Hi, c.Within)
		}
	}
	writeChecks("paid", r.PaidATA)
	writeChecks("incurred", r.IncurredATA)
	for _, c := range r.PaidShares {
		fmt.Fprintf(&b, "paid share at age %d: %.4f in [%.4f, %.4f] = %v\n",
			c.Age, c.Value, c.Band.Lo, c.Band.Hi, c.Within)
	}
	fmt.Fprintf(&b, "ultimate loss ratio: %.4f in [%.4f, %.4f] = %v\n",
		r.LossRatio.Value, r.LossRatio.Band.Lo, r.LossRatio.Band.Hi, r.LossRatio.Within)
	fmt.Fprintf(&b, "loss ratio drift (2nd half / 1st half): %.4f in [%.4f, %.4f] = %v\n",
		r.LossRatioDrift.Value, r.LossRatioDrift.Band.Lo, r.LossRatioDrift.Band.Hi, r.LossRatioDrift.Within)
	return b.String()
}

// Compare scores the generated aggregates against a reference's ranges:
// volume-weighted age-to-age factors for paid and incurred, paid to date at
// each age as a share of paid at the last age, the overall ultimate loss
// ratio, and the loss-ratio drift between the two halves of the accident
// years. Only ages present in both generated and reference data are checked.
//
// Every generated accident year is valued to the last age, and the reference
// ranges were taken the same way, so the shares and the loss ratio compare
// full squares (MR-4, MR-17). The check is a realism bound, not a guard
// against systematic drift in the model; that guard is a test that switches
// the model's noise off (TestPresetHasNoSystematicLossRatioDrift).
func Compare(c Comparison, ref ReferenceRanges) Report {
	report := Report{
		PaidATA:     checkAges(c.Paid.ATAFactors(), ref.PaidATA),
		IncurredATA: checkAges(c.Incurred.ATAFactors(), ref.IncurredATA),
		PaidShares:  checkAges(c.Paid.DevelopmentShares(), ref.PaidShares),
	}
	value, ok := LossRatio(c.Incurred, c.EarnedPremium)
	report.LossRatio = Check{Value: value, Band: ref.LossRatio, Within: ok && ref.LossRatio.contains(value)}
	drift, ok := LossRatioDrift(c.Incurred, c.EarnedPremium)
	report.LossRatioDrift = Check{Value: drift, Band: ref.LossRatioDrift, Within: !ok || ref.LossRatioDrift.contains(drift)}
	return report
}

func checkAges(factors []float64, bands []Band) []AgeCheck {
	var checks []AgeCheck
	for age, f := range factors {
		if math.IsNaN(f) || age >= len(bands) {
			continue
		}
		checks = append(checks, AgeCheck{
			Age: age + 1, Value: f, Band: bands[age], Within: bands[age].contains(f),
		})
	}
	return checks
}

// LossRatio is total latest incurred over total earned premium.
func LossRatio(incurred Triangle, earnedPremium []float64) (float64, bool) {
	totalIncurred := 0.0
	for _, v := range incurred.latestDiagonal() {
		totalIncurred += v
	}
	totalEP := 0.0
	for _, ep := range earnedPremium {
		totalEP += ep
	}
	if totalEP <= 0 {
		return 0, false
	}
	return totalIncurred / totalEP, true
}

// LossRatioDrift measures loss-ratio drift across accident years: the ratio of
// the second-half aggregate loss ratio to the first-half one, on each origin
// year's latest value. A value near 1 means a flat loss-ratio trend. Scored on
// developed values for the reference, so neither side is immature. ok is false
// when there are too few years or no first-half signal.
func LossRatioDrift(incurred Triangle, earnedPremium []float64) (float64, bool) {
	latest := incurred.latestDiagonal()
	n := len(latest)
	if n < 2 || len(earnedPremium) < n {
		return 0, false
	}
	half := n / 2
	sum := func(lo, hi int) (inc, ep float64) {
		for i := lo; i < hi; i++ {
			inc += latest[i]
			ep += earnedPremium[i]
		}
		return
	}
	inc1, ep1 := sum(0, half)
	inc2, ep2 := sum(n-half, n)
	if ep1 <= 0 || ep2 <= 0 || inc1 <= 0 {
		return 0, false
	}
	return (inc2 / ep2) / (inc1 / ep1), true
}
