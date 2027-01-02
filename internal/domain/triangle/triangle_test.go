package triangle_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/le-marais/claimsgen/internal/domain/claim"
	"github.com/le-marais/claimsgen/internal/domain/policy"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/transaction"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
)

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// annualFrom builds the annual triangles the way the application does: an
// accident-month grid over the window, coarsened back to years.
func annualFrom(t *testing.T, claims []claim.Claim, txs []transaction.Transaction, startYear, years, devs int) triangle.AnnualSet {
	t.Helper()
	g, err := triangle.BuildMonthlyGrid(nil, claims, txs, shared.NewMonth(startYear, time.January), years*12, triangle.AccidentMonth)
	if err != nil {
		t.Fatal(err)
	}
	return g.AnnualTriangles(devs)
}

// Two claims: one occurring 1998 paid over 1998-1999, one occurring 1999
// paid in 1999.
func fixtures() ([]claim.Claim, []transaction.Transaction) {
	claims := []claim.Claim{
		{
			ID:             1,
			PolicyID:       1,
			OccurrenceDate: shared.NewDate(1998, time.March, 1),
			Episodes: []claim.Episode{{
				Open:        shared.NewDate(1998, time.March, 3),
				Close:       shared.NewDate(1999, time.February, 1),
				OpeningCase: shared.FromDollars(1000),
			}},
		},
		{
			ID:             2,
			PolicyID:       2,
			OccurrenceDate: shared.NewDate(1999, time.June, 1),
			Episodes: []claim.Episode{{
				Open:        shared.NewDate(1999, time.June, 2),
				Close:       shared.NewDate(1999, time.July, 1),
				OpeningCase: shared.FromDollars(500),
			}},
		},
	}
	txs := []transaction.Transaction{
		// Claim 1: initial estimate 1000; pay 600 in 1998; revise up; pay 500 at close in 1999.
		{ID: 1, ClaimID: 1, Date: shared.NewDate(1998, time.March, 3), Type: transaction.Estimate, Amount: shared.FromDollars(1000)},
		{ID: 2, ClaimID: 1, Date: shared.NewDate(1998, time.June, 1), Type: transaction.Payment, Amount: shared.FromDollars(600)},
		{ID: 3, ClaimID: 1, Date: shared.NewDate(1998, time.June, 1), Type: transaction.Estimate, Amount: shared.FromDollars(-600)},
		{ID: 4, ClaimID: 1, Date: shared.NewDate(1998, time.December, 1), Type: transaction.Estimate, Amount: shared.FromDollars(100)},
		{ID: 5, ClaimID: 1, Date: shared.NewDate(1999, time.February, 1), Type: transaction.Payment, Amount: shared.FromDollars(500)},
		{ID: 6, ClaimID: 1, Date: shared.NewDate(1999, time.February, 1), Type: transaction.Estimate, Amount: shared.FromDollars(-500)},
		// Claim 2: initial estimate 500; settle 450 in 1999.
		{ID: 7, ClaimID: 2, Date: shared.NewDate(1999, time.June, 2), Type: transaction.Estimate, Amount: shared.FromDollars(500)},
		{ID: 8, ClaimID: 2, Date: shared.NewDate(1999, time.July, 1), Type: transaction.Payment, Amount: shared.FromDollars(450)},
		{ID: 9, ClaimID: 2, Date: shared.NewDate(1999, time.July, 1), Type: transaction.Estimate, Amount: shared.FromDollars(-450)},
		{ID: 10, ClaimID: 2, Date: shared.NewDate(1999, time.July, 1), Type: transaction.Estimate, Amount: shared.FromDollars(-50)},
	}
	return claims, txs
}

func TestAnnualTrianglesPaidAggregatesCumulativePayments(t *testing.T) {
	claims, txs := fixtures()
	tri := annualFrom(t, claims, txs, 1998, 2, 3).Paid
	// Origin 1998: development period 1 (slice index 0) = 600, period 2
	// (index 1) = 1100 (cumulative), period 3 (index 2) = 1100.
	if !approx(tri.Cells[0][0], 600) || !approx(tri.Cells[0][1], 1100) || !approx(tri.Cells[0][2], 1100) {
		t.Errorf("origin 1998 = %v, want [600 1100 1100]", tri.Cells[0])
	}
	// Origin 1999: development period 1 (slice index 0) = 450.
	if !approx(tri.Cells[1][0], 450) {
		t.Errorf("origin 1999 dev 0 = %v, want 450", tri.Cells[1][0])
	}
	if tri.StartYear != 1998 {
		t.Errorf("StartYear = %d, want 1998", tri.StartYear)
	}
}

func TestAnnualTrianglesIncurredIsPaidPlusOutstanding(t *testing.T) {
	claims, txs := fixtures()
	tri := annualFrom(t, claims, txs, 1998, 2, 3).Incurred
	// Origin 1998, development period 1 (slice index 0): paid 600 +
	// outstanding (1000-600+100) = 1100.
	if !approx(tri.Cells[0][0], 1100) {
		t.Errorf("origin 1998 dev 0 = %v, want 1100", tri.Cells[0][0])
	}
	// Development period 2 (slice index 1): claim closed, incurred = paid = 1100.
	if !approx(tri.Cells[0][1], 1100) {
		t.Errorf("origin 1998 dev 1 = %v, want 1100", tri.Cells[0][1])
	}
	// Origin 1999, development period 1 (slice index 0): settled at 450 within the year.
	if !approx(tri.Cells[1][0], 450) {
		t.Errorf("origin 1999 dev 0 = %v, want 450", tri.Cells[1][0])
	}
}

func TestEarnedPremiumSplitsAcrossCalendarYears(t *testing.T) {
	policies := []policy.Policy{
		{
			ID:         1,
			CoverStart: shared.NewDate(1998, time.October, 1),
			CoverEnd:   shared.NewDate(1998, time.October, 1).AddDays(364),
			Premium:    shared.FromDollars(365), // one dollar per cover day
		},
	}
	ep := triangle.EarnedPremiumByYear(policies, shared.CalendarYears(1998, 2))
	// Oct 1 1998 .. Dec 31 1998 = 92 days; rest earned in 1999.
	if !approx(ep[0], 92) {
		t.Errorf("1998 earned premium = %v, want 92", ep[0])
	}
	if !approx(ep[1], 273) {
		t.Errorf("1999 earned premium = %v, want 273", ep[1])
	}
}

func TestATAFactorsAreVolumeWeighted(t *testing.T) {
	tri := triangle.Triangle{
		StartYear: 1998,
		Cells: [][]float64{
			{100, 200, 220},
			{300, 450},
		},
	}
	factors := tri.ATAFactors()
	// Age 0->1: (200+450)/(100+300) = 1.625; only origin 0 has age 1->2: 220/200 = 1.1.
	if len(factors) != 2 || !approx(factors[0], 1.625) || !approx(factors[1], 1.1) {
		t.Errorf("ATA factors = %v, want [1.625 1.1]", factors)
	}
}

func TestAnnualTrianglesNetPaidSubtractsRecoveries(t *testing.T) {
	claims := []claim.Claim{{ID: 1, OccurrenceDate: shared.NewDate(1998, time.March, 1), Episodes: []claim.Episode{{}}}}
	txs := []transaction.Transaction{
		{ID: 1, ClaimID: 1, Date: shared.NewDate(1998, time.April, 1), Type: transaction.Payment, Amount: shared.FromDollars(1000)},
		{ID: 2, ClaimID: 1, Date: shared.NewDate(1999, time.June, 1), Type: transaction.Salvage, Amount: shared.FromDollars(150)},
		{ID: 3, ClaimID: 1, Date: shared.NewDate(2000, time.June, 1), Type: transaction.Subrogation, Amount: shared.FromDollars(300)},
	}
	gross := annualFrom(t, claims, txs, 1998, 3, 3).Paid
	if got := gross.Cells[0]; got[0] != 1000 || got[1] != 1000 || got[2] != 1000 {
		t.Fatalf("gross paid row = %v, want [1000 1000 1000]", got)
	}
	net := annualFrom(t, claims, txs, 1998, 3, 3).NetPaid
	if got := net.Cells[0]; got[0] != 1000 || got[1] != 850 || got[2] != 550 {
		t.Fatalf("net paid row = %v, want [1000 850 550]", got)
	}
}

func TestAnnualTrianglesIncurredSubtractsRecoveries(t *testing.T) {
	claims := []claim.Claim{{ID: 1, OccurrenceDate: shared.NewDate(1998, time.March, 1), Episodes: []claim.Episode{{}}}}
	txs := []transaction.Transaction{
		{ID: 1, ClaimID: 1, Date: shared.NewDate(1998, time.March, 10), Type: transaction.Estimate, Amount: shared.FromDollars(1000)},
		{ID: 2, ClaimID: 1, Date: shared.NewDate(1998, time.April, 1), Type: transaction.Payment, Amount: shared.FromDollars(1000)},
		{ID: 3, ClaimID: 1, Date: shared.NewDate(1998, time.April, 1), Type: transaction.Estimate, Amount: shared.FromDollars(-1000)},
		{ID: 4, ClaimID: 1, Date: shared.NewDate(1999, time.June, 1), Type: transaction.Salvage, Amount: shared.FromDollars(150)},
	}
	incurred := annualFrom(t, claims, txs, 1998, 2, 2).Incurred
	if got := incurred.Cells[0]; got[0] != 1000 || got[1] != 850 {
		t.Fatalf("incurred row = %v, want [1000 850] (gross case + net paid)", got)
	}
}

// Shares are taken over the origins developed to the last age only.
func TestDevelopmentShares(t *testing.T) {
	tri := triangle.Triangle{Cells: [][]float64{{20, 60, 100}, {30, 90, 100}, {50}}}
	got := tri.DevelopmentShares()
	if want := []float64{0.25, 0.75}; len(got) != 2 || !approx(got[0], want[0]) || !approx(got[1], want[1]) {
		t.Fatalf("DevelopmentShares = %v, want %v (50 and 150 of 200)", got, want)
	}
	if got := (triangle.Triangle{Cells: [][]float64{{5}}}).DevelopmentShares(); got != nil {
		t.Errorf("one age: DevelopmentShares = %v, want nil", got)
	}
	if got := (triangle.Triangle{Cells: [][]float64{{5, 0}}}).DevelopmentShares(); got != nil {
		t.Errorf("zero at the last age: DevelopmentShares = %v, want nil", got)
	}
}

func TestCompareFailsWhenGeneratedHasNoPremium(t *testing.T) {
	c := triangle.Comparison{
		Incurred:      triangle.Triangle{Cells: [][]float64{{180, 180}}},
		EarnedPremium: []float64{0}, // no premium -> loss ratio undefined
	}
	report := triangle.Compare(c, triangle.ReferenceRanges{LossRatio: triangle.Band{Lo: 0, Hi: 10}})
	if report.LossRatio.Within {
		t.Error("loss ratio scored as within despite zero generated premium")
	}
}

func TestComparePassesInsideBands(t *testing.T) {
	ref := triangle.ReferenceRanges{
		PaidATA:     []triangle.Band{{Lo: 1.5, Hi: 2}},
		IncurredATA: []triangle.Band{{Lo: 0.95, Hi: 1.08}},
		PaidShares:  []triangle.Band{{Lo: 0.5, Hi: 0.67}},
		LossRatio:   triangle.Band{Lo: 0.75, Hi: 0.8},
	}
	inside := triangle.Comparison{
		Paid:          triangle.Triangle{Cells: [][]float64{{100, 180}}},
		Incurred:      triangle.Triangle{Cells: [][]float64{{180, 180}}},
		EarnedPremium: []float64{230}, // LR ~0.78
	}
	report := triangle.Compare(inside, ref)
	if !report.Pass() {
		t.Errorf("expected pass, got %+v", report)
	}
	if len(report.IncurredATA) != 1 {
		t.Errorf("got %d incurred checks, want 1", len(report.IncurredATA))
	}

	outside := triangle.Comparison{
		Paid:          triangle.Triangle{Cells: [][]float64{{100, 300}}}, // ATA 3.0 outside [1.5, 2.0]
		Incurred:      triangle.Triangle{Cells: [][]float64{{180, 300}}},
		EarnedPremium: []float64{100}, // LR 3.0 outside [0.75, 0.8]
	}
	report = triangle.Compare(outside, ref)
	if report.Pass() {
		t.Errorf("expected failure, got %+v", report)
	}
	if report.String() == "" {
		t.Error("report should describe the comparison")
	}
}

func TestAgeChecksAreOneBased(t *testing.T) {
	ref := triangle.ReferenceRanges{PaidATA: []triangle.Band{{Lo: 1.5, Hi: 1.6}, {Lo: 1, Hi: 1.2}}}
	c := triangle.Comparison{
		Paid:          triangle.Triangle{Cells: [][]float64{{100, 155, 170}}},
		Incurred:      triangle.Triangle{Cells: [][]float64{{145, 155, 170}}},
		EarnedPremium: []float64{220},
	}
	report := triangle.Compare(c, ref)
	if len(report.PaidATA) != 2 {
		t.Fatalf("got %d paid checks, want 2", len(report.PaidATA))
	}
	// The first factor develops development period 1 to 2, so its age is 1.
	if report.PaidATA[0].Age != 1 {
		t.Errorf("first paid check age = %d, want 1", report.PaidATA[0].Age)
	}
	if report.PaidATA[1].Age != 2 {
		t.Errorf("second paid check age = %d, want 2", report.PaidATA[1].Age)
	}
	if !strings.Contains(report.String(), "age 1-2") {
		t.Errorf("report should describe the first factor as age 1-2:\n%s", report.String())
	}
}
