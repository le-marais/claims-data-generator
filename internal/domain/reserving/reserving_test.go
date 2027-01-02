package reserving_test

import (
	"errors"
	"math"
	"testing"

	"github.com/le-marais/claimsgen/internal/domain/reserving"
)

// The three-year case: paid develops 1.5 then 1.1, and case plus paid falls by
// 5% in the second year and then holds.
var (
	paid3     = [][]float64{{100, 150, 165}, {110, 165}, {120}}
	incurred3 = [][]float64{{180, 171, 171}, {200, 190}, {210}}
	premium3  = []float64{200, 220, 240}
	actual3   = []float64{170, 200, 230}
)

var ids = []string{"paid_chain_ladder", "incurred_chain_ladder", "paid_cape_cod", "incurred_cape_cod"}

type want struct {
	ultimates            []float64
	reserve              float64
	factors, partFactors []float64
	lossRatio            float64
	unavailable          string
}

func TestProject(t *testing.T) {
	// Incurred Cape Cod: the valuation year is 1/0.95 developed, so its
	// undeveloped share is -1/19.
	incurredRatio := (171.0 + 190 + 210) / (200 + 220 + 240/0.95)
	incurredLast := 210 - incurredRatio*240/19
	// Paid Cape Cod with 360 of premium in the valuation year.
	ratio360 := 450 / (200 + 200 + 360/1.65)
	mid360 := 165 + ratio360*220*(1-1/1.1)
	last360 := 120 + ratio360*360*(1-1/1.65)

	incurred := func(ultimates []float64, reserve float64) want {
		return want{ultimates: ultimates, reserve: reserve, factors: []float64{0.95, 1}, partFactors: []float64{0.95, 1}}
	}
	withRatio := func(w want, ratio float64) want {
		w.lossRatio = ratio
		return w
	}
	paid := func(ultimates []float64, reserve float64) want {
		return want{ultimates: ultimates, reserve: reserve, factors: []float64{1.5, 1.1}, partFactors: []float64{1.5, 1.1}}
	}

	cases := []struct {
		name           string
		data           reserving.Data
		latestPaid     []float64
		latestIncurred []float64
		actualReserve  float64
		methods        []want
	}{
		{
			name: "three full years",
			data: reserving.Data{
				Paid: paid3, Incurred: incurred3, PartPaid: paid3, PartIncurred: incurred3,
				Premium: premium3, Actual: actual3,
			},
			latestPaid:     []float64{165, 165, 120},
			latestIncurred: []float64{171, 190, 210},
			actualReserve:  150,
			methods: []want{
				paid([]float64{165, 181.5, 198}, 94.5),
				incurred([]float64{171, 190, 199.5}, 110.5),
				withRatio(paid([]float64{165, 181.5, 198}, 94.5), 450/(200+200+240/1.65)),
				withRatio(incurred([]float64{171, 190, incurredLast}, 171+190+incurredLast-450), incurredRatio),
			},
		},
		{
			name: "Cape Cod departs from chain ladder when premium does",
			data: reserving.Data{
				Paid: paid3, Incurred: paid3, PartPaid: paid3, PartIncurred: paid3,
				Premium: []float64{200, 220, 360}, Actual: actual3,
			},
			latestPaid:     []float64{165, 165, 120},
			latestIncurred: []float64{165, 165, 120},
			actualReserve:  150,
			methods: []want{
				paid([]float64{165, 181.5, 198}, 94.5),
				paid([]float64{165, 181.5, 198}, 94.5),
				withRatio(paid([]float64{165, mid360, last360}, 165+mid360+last360-450), ratio360),
				withRatio(paid([]float64{165, mid360, last360}, 165+mid360+last360-450), ratio360),
			},
		},
		{
			// Part factors are (100+80)/(50+40) = 2 and 120/100 = 1.2, so the
			// valuation year is 1/2.4 developed and the ratio is 450/500.
			name: "part valuation year",
			data: reserving.Data{
				Paid: paid3, Incurred: paid3,
				PartPaid:     [][]float64{{50, 100, 120}, {40, 80}, {120}},
				PartIncurred: [][]float64{{50, 100, 120}, {40, 80}, {120}},
				Premium:      premium3, Actual: actual3,
			},
			latestPaid:     []float64{165, 165, 120},
			latestIncurred: []float64{165, 165, 120},
			actualReserve:  150,
			methods: []want{
				{ultimates: []float64{165, 181.5, 288}, reserve: 184.5, factors: []float64{1.5, 1.1}, partFactors: []float64{2, 1.2}},
				{ultimates: []float64{165, 181.5, 288}, reserve: 184.5, factors: []float64{1.5, 1.1}, partFactors: []float64{2, 1.2}},
				{ultimates: []float64{165, 183, 246}, reserve: 144, factors: []float64{1.5, 1.1}, partFactors: []float64{2, 1.2}, lossRatio: 0.9},
				{ultimates: []float64{165, 183, 246}, reserve: 144, factors: []float64{1.5, 1.1}, partFactors: []float64{2, 1.2}, lossRatio: 0.9},
			},
		},
		{
			// The short first year would move every factor if counted. Without
			// it nothing sets the last one, which is 1.
			name: "short first year",
			data: reserving.Data{
				Paid:         [][]float64{{10, 40, 50, 60}, {100, 150, 165}, {110, 165}, {120}},
				Incurred:     [][]float64{{10, 40, 50, 60}, {100, 150, 165}, {110, 165}, {120}},
				PartPaid:     [][]float64{{5, 50, 55, 55}, {50, 100, 120}, {40, 80}, {120}},
				PartIncurred: [][]float64{{5, 50, 55, 55}, {50, 100, 120}, {40, 80}, {120}},
				Premium:      []float64{30, 200, 220, 240},
				Actual:       []float64{60, 170, 200, 230},
				ShortFirst:   true,
			},
			latestPaid:     []float64{60, 165, 165, 120},
			latestIncurred: []float64{60, 165, 165, 120},
			actualReserve:  150,
			methods: []want{
				{ultimates: []float64{60, 165, 181.5, 288}, reserve: 184.5, factors: []float64{1.5, 1.1, 1}, partFactors: []float64{2, 1.2, 1}},
				{ultimates: []float64{60, 165, 181.5, 288}, reserve: 184.5, factors: []float64{1.5, 1.1, 1}, partFactors: []float64{2, 1.2, 1}},
				{ultimates: []float64{60, 165, 183, 246}, reserve: 144, factors: []float64{1.5, 1.1, 1}, partFactors: []float64{2, 1.2, 1}, lossRatio: 0.9},
				{ultimates: []float64{60, 165, 183, 246}, reserve: 144, factors: []float64{1.5, 1.1, 1}, partFactors: []float64{2, 1.2, 1}, lossRatio: 0.9},
			},
		},
		{
			// Case plus paid falls by a quarter, to below what has been paid.
			name: "a negative reserve is reported as it is",
			data: reserving.Data{
				Paid:         paid3,
				Incurred:     [][]float64{{200, 150, 150}, {200, 150}, {150}},
				PartPaid:     paid3,
				PartIncurred: [][]float64{{200, 150, 150}, {200, 150}, {150}},
				Premium:      []float64{0, 0, 0}, Actual: actual3,
			},
			latestPaid:     []float64{165, 165, 120},
			latestIncurred: []float64{150, 150, 150},
			actualReserve:  150,
			methods: []want{
				paid([]float64{165, 181.5, 198}, 94.5),
				{ultimates: []float64{150, 150, 112.5}, reserve: -37.5, factors: []float64{0.75, 1}, partFactors: []float64{0.75, 1}},
				{factors: []float64{1.5, 1.1}, partFactors: []float64{1.5, 1.1}, unavailable: "needs earned premium"},
				{factors: []float64{0.75, 1}, partFactors: []float64{0.75, 1}, unavailable: "needs earned premium"},
			},
		},
		{
			name: "nothing claimed",
			data: reserving.Data{
				Paid:         [][]float64{{0, 0, 0}, {0, 0}, {0}},
				Incurred:     [][]float64{{0, 0, 0}, {0, 0}, {0}},
				PartPaid:     [][]float64{{0, 0, 0}, {0, 0}, {0}},
				PartIncurred: [][]float64{{0, 0, 0}, {0, 0}, {0}},
				Premium:      premium3, Actual: []float64{0, 0, 0},
			},
			latestPaid:     []float64{0, 0, 0},
			latestIncurred: []float64{0, 0, 0},
			methods: []want{
				{ultimates: []float64{0, 0, 0}, factors: []float64{1, 1}, partFactors: []float64{1, 1}},
				{ultimates: []float64{0, 0, 0}, factors: []float64{1, 1}, partFactors: []float64{1, 1}},
				{ultimates: []float64{0, 0, 0}, factors: []float64{1, 1}, partFactors: []float64{1, 1}},
				{ultimates: []float64{0, 0, 0}, factors: []float64{1, 1}, partFactors: []float64{1, 1}},
			},
		},
		{
			// Every earlier claim closes at nil, so the valuation year's
			// cumulative factor is 0: its percent developed has nothing to
			// divide by and counts as 1. Paid here has a negative first age.
			name: "zero and negative cumulative amounts",
			data: reserving.Data{
				Paid:         [][]float64{{-5, 10, 10}, {0, 0}, {0}},
				Incurred:     [][]float64{{100, 0, 0}, {100, 0}, {50}},
				PartPaid:     [][]float64{{-5, 10, 10}, {0, 0}, {0}},
				PartIncurred: [][]float64{{100, 0, 0}, {100, 0}, {50}},
				Premium:      premium3, Actual: []float64{10, 0, 0},
			},
			latestPaid:     []float64{10, 0, 0},
			latestIncurred: []float64{0, 0, 50},
			methods: []want{
				{ultimates: []float64{10, 0, 0}, factors: []float64{1, 1}, partFactors: []float64{1, 1}},
				{ultimates: []float64{0, 0, 0}, reserve: -10, factors: []float64{0, 1}, partFactors: []float64{0, 1}},
				{ultimates: []float64{10, 0, 0}, factors: []float64{1, 1}, partFactors: []float64{1, 1}, lossRatio: 10.0 / 660},
				{ultimates: []float64{0, 0, 50}, reserve: 40, factors: []float64{0, 1}, partFactors: []float64{0, 1}, lossRatio: 50.0 / 660},
			},
		},
		{
			// Case movements summed in floating point need not return to
			// exactly zero. What is left over is not an amount to divide by.
			name: "floating point residue is nothing",
			data: reserving.Data{
				Paid:         [][]float64{{1e-13, 500}, {100}},
				Incurred:     [][]float64{{500, 1e-13}, {100}},
				PartPaid:     [][]float64{{1e-13, 500}, {100}},
				PartIncurred: [][]float64{{500, 1e-13}, {100}},
				Premium:      []float64{1000, 1000}, Actual: []float64{500, 100},
			},
			latestPaid:     []float64{500, 100},
			latestIncurred: []float64{1e-13, 100},
			methods: []want{
				{ultimates: []float64{500, 100}, factors: []float64{1}, partFactors: []float64{1}},
				{ultimates: []float64{0, 0}, reserve: -600, factors: []float64{0}, partFactors: []float64{0}},
				{ultimates: []float64{500, 100}, factors: []float64{1}, partFactors: []float64{1}, lossRatio: 0.3},
				{ultimates: []float64{0, 100}, reserve: -500, factors: []float64{0}, partFactors: []float64{0}, lossRatio: 0.05},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := reserving.Project(c.data)
			if err != nil {
				t.Fatal(err)
			}
			near(t, "latest paid", p.LatestPaid, c.latestPaid)
			near(t, "latest incurred", p.LatestIncurred, c.latestIncurred)
			near(t, "actual", p.Actual, c.data.Actual)
			near(t, "actual reserve", []float64{p.ActualReserve}, []float64{c.actualReserve})
			if len(p.Methods) != len(ids) {
				t.Fatalf("got %d methods, want %d", len(p.Methods), len(ids))
			}
			for i, w := range c.methods {
				m := p.Methods[i]
				if m.ID != ids[i] {
					t.Errorf("method %d is %q, want %q", i, m.ID, ids[i])
				}
				if m.Unavailable != w.unavailable {
					t.Errorf("%s unavailable = %q, want %q", m.ID, m.Unavailable, w.unavailable)
				}
				near(t, m.ID+" ultimates", m.Ultimates, w.ultimates)
				near(t, m.ID+" reserve", []float64{m.Reserve}, []float64{w.reserve})
				near(t, m.ID+" factors", m.Factors, w.factors)
				near(t, m.ID+" part factors", m.PartFactors, w.partFactors)
				near(t, m.ID+" loss ratio", []float64{m.LossRatio}, []float64{w.lossRatio})
			}
		})
	}
}

func TestProjectNeedsAFullYearBeforeTheValuationYear(t *testing.T) {
	one := [][]float64{{100}}
	two := [][]float64{{100, 150}, {110}}
	cases := []struct {
		name string
		data reserving.Data
	}{
		{"no years", reserving.Data{}},
		{"one year", reserving.Data{
			Paid: one, Incurred: one, PartPaid: one, PartIncurred: one,
			Premium: []float64{200}, Actual: []float64{150},
		}},
		{"a short year and the valuation year", reserving.Data{
			Paid: two, Incurred: two, PartPaid: two, PartIncurred: two,
			Premium: []float64{200, 220}, Actual: []float64{150, 170}, ShortFirst: true,
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := reserving.Project(c.data); !errors.Is(err, reserving.ErrNoFullYear) {
				t.Errorf("err = %v, want ErrNoFullYear", err)
			}
		})
	}
}

// near compares to 1e-9. NaN and infinities never match.
func near(t *testing.T, what string, got, want []float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s = %v, want %v", what, got, want)
		return
	}
	for i := range got {
		if !(math.Abs(got[i]-want[i]) <= 1e-9) {
			t.Errorf("%s = %v, want %v", what, got, want)
			return
		}
	}
}
