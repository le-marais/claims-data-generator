package main

import (
	"go/parser"
	"go/token"
	"math"
	"strings"
	"testing"

	"github.com/le-marais/claimsgen/internal/domain/triangle"
)

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// flatTriangle builds a fully-developed incurred triangle whose every origin
// year has the same single cumulative value, and a matching earned premium.
func flatTriangle(years int, incurred, premium float64) (triangle.Triangle, []float64) {
	cells := make([][]float64, years)
	ep := make([]float64, years)
	for i := range cells {
		cells[i] = []float64{incurred}
		ep[i] = premium
	}
	return triangle.Triangle{StartYear: 1998, Cells: cells}, ep
}

// The loss ratio band comes from each company's developed incurred when it is
// available, not its immature latest diagonal (MR-4).
func TestLossRatioBandUsesDevelopedIncurred(t *testing.T) {
	ref := func(name string, latest, developed float64) company {
		return company{
			Name:              name,
			Paid:              triangle.Triangle{Cells: [][]float64{{100, 150}}},
			Incurred:          triangle.Triangle{Cells: [][]float64{{140, latest}}},
			DevelopedIncurred: triangle.Triangle{Cells: [][]float64{{140, latest, developed}}},
			EarnedPremium:     []float64{200},
		}
	}
	refs := []company{ref("a", 160, 100), ref("b", 170, 120)}
	report := triangle.Compare(triangle.Comparison{
		Incurred:      triangle.Triangle{Cells: [][]float64{{110, 110}}},
		EarnedPremium: []float64{200},
	}, rangesAcross(refs))
	if b := report.LossRatio.Band; !approx(b.Lo, 0.505) || !approx(b.Hi, 0.595) {
		t.Fatalf("loss ratio band [%v, %v], want P5-P95 of the developed 0.5 and 0.6", b.Lo, b.Hi)
	}

	// Without later development the latest diagonal is used.
	for i := range refs {
		refs[i].DevelopedIncurred = triangle.Triangle{}
	}
	report = triangle.Compare(triangle.Comparison{Incurred: triangle.Triangle{Cells: [][]float64{{110, 110}}}, EarnedPremium: []float64{200}}, rangesAcross(refs))
	if b := report.LossRatio.Band; !approx(b.Lo, 0.8025) || !approx(b.Hi, 0.8475) {
		t.Fatalf("loss ratio band [%v, %v], want P5-P95 of the latest-diagonal 0.8 and 0.85", b.Lo, b.Hi)
	}
}

// driftRef is a reference company whose developed loss ratio is 0.5 over the
// first five accident years and secondHalf/100 over the last five.
func driftRef(name string, secondHalf float64) company {
	cells := make([][]float64, 10)
	for i := range cells {
		v := 50.0
		if i >= 5 {
			v = secondHalf
		}
		cells[i] = []float64{v}
	}
	ep := make([]float64, 10)
	for i := range ep {
		ep[i] = 100
	}
	return company{
		Name: name, Paid: triangle.Triangle{Cells: [][]float64{{1, 2}}},
		Incurred: triangle.Triangle{Cells: [][]float64{{1, 1}}}, DevelopedIncurred: triangle.Triangle{Cells: cells},
		EarnedPremium: ep,
	}
}

// MR-17: a paid pattern inside every age-to-age band can still be extreme as
// a whole. The paid share check scores the compounded pattern and catches it.
func TestPaidSharesCatchAPatternFastAtEveryAge(t *testing.T) {
	ref := func(name string, paid ...float64) company {
		tri := triangle.Triangle{StartYear: 1998, Cells: [][]float64{paid}}
		return company{Name: name, Paid: tri, DevelopedPaid: tri, Incurred: tri, EarnedPremium: []float64{100}}
	}
	// Factors (2, 3), (2.5, 2.5) and (3, 2): fast or slow early, each company
	// reaches about six times its first-year paid.
	refs := []company{ref("a", 10, 20, 60), ref("b", 10, 25, 62.5), ref("c", 10, 30, 60)}
	// Factors (2.2, 2.2) sit inside both factor bands, [2.05, 2.95], but pay
	// a fifth of the total in the first year, against about a sixth.
	gen := triangle.Triangle{StartYear: 1998, Cells: [][]float64{{10, 22, 48.4}}}
	report := triangle.Compare(triangle.Comparison{Paid: gen, Incurred: gen, EarnedPremium: []float64{80}}, rangesAcross(refs))
	for _, c := range append(report.PaidATA, report.IncurredATA...) {
		if !c.Within {
			t.Fatalf("factor at age %d = %v outside %+v, want inside", c.Age, c.Value, c.Band)
		}
	}
	if !report.LossRatio.Within {
		t.Fatalf("loss ratio %v outside %+v, want inside", report.LossRatio.Value, report.LossRatio.Band)
	}
	if len(report.PaidShares) != 2 {
		t.Fatalf("got %d paid share checks, want 2", len(report.PaidShares))
	}
	if s := report.PaidShares[0]; s.Age != 1 || s.Within {
		t.Fatalf("paid share check %+v, want age 1 outside its band", s)
	}
	if report.Pass() {
		t.Fatal("Pass() = true with a paid share outside its band")
	}
}

// MR-13: the drift band is the reference companies' own drift on developed
// incurred, not a fixed tolerance.
func TestDriftBandComesFromReferenceDrift(t *testing.T) {
	refs := []company{driftRef("shrinking", 40), driftRef("flat", 50), driftRef("growing", 75)}
	gen, ep := flatTriangle(10, 60, 100)
	report := triangle.Compare(triangle.Comparison{Incurred: gen, EarnedPremium: ep}, rangesAcross(refs))
	b := report.LossRatioDrift.Band
	if !approx(b.Lo, 0.82) || !approx(b.Hi, 1.45) {
		t.Fatalf("drift band [%v, %v], want P5-P95 of the drifts 0.8, 1 and 1.5", b.Lo, b.Hi)
	}
	if !report.LossRatioDrift.Within {
		t.Fatalf("flat generated drift %v outside the reference band %+v", report.LossRatioDrift.Value, b)
	}
}

// MR-15: the drift band is the reference drifts over their median, so a level
// the reference companies share, such as a market cycle, does not set it.
func TestDriftBandIsRelativeToThePoolMedian(t *testing.T) {
	// Raw drifts 0.8, 0.9 and 1.2, around a median of 0.9.
	refs := []company{driftRef("improving", 40), driftRef("typical", 45), driftRef("worsening", 60)}
	flat, ep := flatTriangle(10, 60, 100)
	report := triangle.Compare(triangle.Comparison{Incurred: flat, EarnedPremium: ep}, rangesAcross(refs))
	b := report.LossRatioDrift.Band
	if !approx(b.Lo, 0.9) || !approx(b.Hi, 1.3) {
		t.Fatalf("drift band [%v, %v], want P5-P95 of the drifts over their median, [0.9, 1.3]", b.Lo, b.Hi)
	}
	if !report.LossRatioDrift.Within {
		t.Fatalf("flat generated drift outside the band %+v", b)
	}
	// A drift of 0.85 is inside the raw drifts' P5-P95, [0.81, 1.17], but
	// below the relative band, [0.90, 1.30].
	improving := make([][]float64, 10)
	for i := range improving {
		v := 60.0
		if i >= 5 {
			v = 51
		}
		improving[i] = []float64{v}
	}
	report = triangle.Compare(triangle.Comparison{Incurred: triangle.Triangle{StartYear: 1998, Cells: improving}, EarnedPremium: ep}, rangesAcross(refs))
	if report.LossRatioDrift.Within {
		t.Fatalf("generated drift %v inside %+v, want outside the relative band", report.LossRatioDrift.Value, report.LossRatioDrift.Band)
	}
}

func TestPercentileInterpolates(t *testing.T) {
	// Values 10..50; percentile does not mutate its argument.
	cases := []struct {
		p    float64
		want float64
	}{
		{5, 12},  // rank 0.2 -> 10 + 0.2*(20-10)
		{50, 30}, // rank 2.0 -> xs[2]
		{95, 48}, // rank 3.8 -> 40 + 0.8*(50-40)
	}
	for _, c := range cases {
		if got := percentile([]float64{50, 10, 30, 20, 40}, c.p); !approx(got, c.want) {
			t.Errorf("percentile(p=%v) = %v, want %v", c.p, got, c.want)
		}
	}
	if got := percentile([]float64{7}, 5); !approx(got, 7) {
		t.Errorf("percentile single = %v, want 7", got)
	}
	if got := percentile(nil, 5); !math.IsNaN(got) {
		t.Errorf("percentile(nil) = %v, want NaN", got)
	}
}

func TestBandsAcrossReferenceSets(t *testing.T) {
	refs := []company{
		{Paid: triangle.Triangle{Cells: [][]float64{{100, 150, 165}}}},
		{Paid: triangle.Triangle{Cells: [][]float64{{100, 200, 210}}}},
	}
	paids := make([]triangle.Triangle, len(refs))
	for i, r := range refs {
		paids[i] = r.Paid
	}
	bands := ataBands(paids)
	if len(bands) != 2 {
		t.Fatalf("got %d bands, want 2", len(bands))
	}
	// P5-P95, interpolated.
	if !approx(bands[0].Lo, 1.525) || !approx(bands[0].Hi, 1.975) {
		t.Errorf("age 0 scored = [%v, %v], want [1.525, 1.975]", bands[0].Lo, bands[0].Hi)
	}
	if !approx(bands[1].Lo, 1.0525) || !approx(bands[1].Hi, 1.0975) {
		t.Errorf("age 1 = %+v, want [1.0525, 1.0975]", bands[1])
	}
}

func TestCompareFiltersDegenerateReferences(t *testing.T) {
	// Two healthy companies plus one with zero earned premium carrying an
	// extreme paid factor. The zero-premium company must not widen the band.
	refs := []company{
		{Name: "good1", Paid: triangle.Triangle{Cells: [][]float64{{100, 150}}},
			Incurred: triangle.Triangle{Cells: [][]float64{{140, 150}}}, EarnedPremium: []float64{200}},
		{Name: "good2", Paid: triangle.Triangle{Cells: [][]float64{{100, 160}}},
			Incurred: triangle.Triangle{Cells: [][]float64{{150, 160}}}, EarnedPremium: []float64{250}},
		{Name: "zeroEP", Paid: triangle.Triangle{Cells: [][]float64{{100, 500}}}, // ATA 5.0
			Incurred: triangle.Triangle{Cells: [][]float64{{100, 500}}}, EarnedPremium: []float64{0}},
	}
	c := triangle.Comparison{
		Paid:          triangle.Triangle{Cells: [][]float64{{100, 155}}},
		Incurred:      triangle.Triangle{Cells: [][]float64{{145, 155}}},
		EarnedPremium: []float64{220},
	}
	report := triangle.Compare(c, rangesAcross(refs))
	if len(report.PaidATA) == 0 {
		t.Fatal("no paid ATA checks")
	}
	if report.PaidATA[0].Band.Hi > 2.0 {
		t.Errorf("paid band upper end = %v; zero-premium company was not filtered out", report.PaidATA[0].Band.Hi)
	}
}

func TestCompareFiltersZeroIncurredReferences(t *testing.T) {
	// Two healthy companies plus one with positive earned premium but an
	// all-zero incurred latest diagonal, carrying an extreme incurred factor
	// via a nonzero paid triangle. The zero-incurred company must not widen
	// the band.
	refs := []company{
		{Name: "good1", Paid: triangle.Triangle{Cells: [][]float64{{100, 150}}},
			Incurred: triangle.Triangle{Cells: [][]float64{{140, 150}}}, EarnedPremium: []float64{200}},
		{Name: "good2", Paid: triangle.Triangle{Cells: [][]float64{{100, 160}}},
			Incurred: triangle.Triangle{Cells: [][]float64{{150, 160}}}, EarnedPremium: []float64{250}},
		{Name: "zeroIncurred", Paid: triangle.Triangle{Cells: [][]float64{{100, 500}}}, // extreme paid ATA 5.0
			Incurred: triangle.Triangle{Cells: [][]float64{{0, 0}}}, EarnedPremium: []float64{200}},
	}
	c := triangle.Comparison{
		Paid:          triangle.Triangle{Cells: [][]float64{{100, 155}}},
		Incurred:      triangle.Triangle{Cells: [][]float64{{145, 155}}},
		EarnedPremium: []float64{220},
	}
	report := triangle.Compare(c, rangesAcross(refs))
	if len(report.PaidATA) == 0 {
		t.Fatal("no paid ATA checks")
	}
	if report.PaidATA[0].Band.Hi > 2.0 {
		t.Errorf("paid band upper end = %v; zero-incurred company was not filtered out", report.PaidATA[0].Band.Hi)
	}
}

// The generated file is valid Go and carries ranges, never a company.
func TestSourceHoldsRangesOnly(t *testing.T) {
	refs := []company{driftRef("shrinking", 40), driftRef("flat", 50), driftRef("growing", 75)}
	for i := range refs {
		refs[i].Company = "Made Up Insurance"
	}
	src, err := source([]line{{constant: "Test", label: "test liability", criteria: criteria{MinMeanPremium: 5000}}}, [][]company{refs})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0); err != nil {
		t.Fatal(err)
	}
	got := string(src)
	for _, want := range []string{"Companies:  3", "MinPremium: 5000000", "LossRatioDrift: triangle.Band{Lo: 0.8200, Hi: 1.4500}"} {
		if !strings.Contains(got, want) {
			t.Errorf("source lacks %q:\n%s", want, got)
		}
	}
	for _, name := range []string{"Made Up", "shrinking"} {
		if strings.Contains(got, name) {
			t.Errorf("source names a company, %q", name)
		}
	}
}

func TestOutwardNeverNarrowsARange(t *testing.T) {
	for _, tc := range []struct{ in, want triangle.Band }{
		{triangle.Band{Lo: 0.99649, Hi: 1.00001}, triangle.Band{Lo: 0.9964, Hi: 1.0001}},
		{triangle.Band{Lo: 0.82, Hi: 1.45}, triangle.Band{Lo: 0.82, Hi: 1.45}},
	} {
		if got := outward(tc.in); !approx(got.Lo, tc.want.Lo) || !approx(got.Hi, tc.want.Hi) {
			t.Errorf("outward(%+v) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
}
