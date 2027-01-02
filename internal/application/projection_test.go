package application_test

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/le-marais/claimsgen/internal/application"
	"github.com/le-marais/claimsgen/internal/domain/lob"
	"github.com/le-marais/claimsgen/internal/domain/reserving"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/transaction"
	"github.com/le-marais/claimsgen/internal/infrastructure/config"
	"github.com/le-marais/claimsgen/internal/infrastructure/random"
)

// projectionRun generates a seed 1 run.
func projectionRun(t *testing.T, req application.GenerateRequest) application.Dataset {
	t.Helper()
	ds, err := application.GenerateDataset(t.Context(), random.NewSource(1), req)
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func project(t *testing.T, ds application.Dataset, req application.GenerateRequest, valuation shared.Month) application.ReserveProjection {
	t.Helper()
	got, err := application.ProjectReserves(ds, req.LOB, req.Period, valuation)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// cover returns the projection's cover of a section, "" for the whole book.
func cover(t *testing.T, p application.ReserveProjection, section string) application.CoverProjection {
	t.Helper()
	i := slices.IndexFunc(p.Covers, func(c application.CoverProjection) bool { return c.Section == section })
	if i < 0 {
		t.Fatalf("no cover for section %q", section)
	}
	return p.Covers[i]
}

// The figures of a prototype built outside the repository, in millions.
func TestProjectReservesMatchesThePrototype(t *testing.T) {
	req := presetRequest(t, "motor-injury-surge", 20000)
	ds := projectionRun(t, req)
	for _, c := range []struct {
		name      string
		valuation shared.Month
		section   string
		actual    float64
		reserves  []float64 // paid CL, incurred CL, paid Cape Cod, incurred Cape Cod
	}{
		{"December, whole book", shared.NewMonth(2007, 12), "", 12.78, []float64{9.01, 11.87, 8.64, 11.65}},
		{"December, injury", shared.NewMonth(2007, 12), "third_party_injury", 8.08, []float64{7.26, 8.06, 4.97, 7.01}},
		{"September, whole book", shared.NewMonth(2007, 9), "", 12.55, []float64{8.84, 11.70, 8.67, 11.49}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := cover(t, project(t, ds, req, c.valuation), c.section)
			if got.Unavailable != "" {
				t.Fatal(got.Unavailable)
			}
			check := func(name string, value, want float64) {
				t.Helper()
				t.Logf("%s: %.4f, want %.2f", name, value/1e6, want)
				if math.Abs(value/1e6-want) > 0.005 {
					t.Errorf("%s = %.4f, want %.2f", name, value/1e6, want)
				}
			}
			check("actual", got.Projection.ActualReserve, c.actual)
			if len(got.Projection.Methods) != len(c.reserves) {
				t.Fatalf("%d methods, want %d", len(got.Projection.Methods), len(c.reserves))
			}
			for i, m := range got.Projection.Methods {
				check(m.ID, m.Reserve, c.reserves[i])
			}
		})
	}
}

// Every month of a run values to finite numbers, and the months of the first
// year say why they have none.
func TestProjectReservesAtEveryMonth(t *testing.T) {
	req := request(t)
	req.Period = shared.CalendarYears(1998, 2)
	req.InitialBookSize = 100
	ds := projectionRun(t, req)
	sections := []string{""}
	for _, s := range req.LOB.Claims.Sections {
		sections = append(sections, s.Name)
	}
	for i := range req.Period.Months() {
		valuation := req.Period.From.Add(i)
		got := project(t, ds, req, valuation)
		if _, err := json.Marshal(got); err != nil {
			t.Fatalf("%s: %v", valuation, err)
		}
		if len(got.Covers) != len(sections) {
			t.Fatalf("%s: %d covers, want %d", valuation, len(got.Covers), len(sections))
		}
		for j, c := range got.Covers {
			if c.Section != sections[j] {
				t.Errorf("%s: cover %d is %q, want %q", valuation, j, c.Section, sections[j])
			}
			want := ""
			if i < 12 {
				want = reserving.ErrNoFullYear.Error()
			}
			if c.Unavailable != want {
				t.Errorf("%s %q: unavailable = %q, want %q", valuation, c.Section, c.Unavailable, want)
			}
		}
	}
}

// Years are labelled and aged by what has been observed at the valuation.
func TestProjectReservesLabelsObservedYears(t *testing.T) {
	for _, c := range []struct {
		name      string
		period    shared.Period
		valuation shared.Month
		years     []string
		ages      []int
	}{
		{"year end", shared.CalendarYears(1998, 3), shared.NewMonth(1999, 12), []string{"1998", "1999"}, []int{12, 24}},
		{"part year", shared.CalendarYears(1998, 3), shared.NewMonth(2000, 9), []string{"1998", "1999", "2000 (Jan-Sep)"}, []int{9, 21, 33}},
		{"short first year", shared.Period{From: shared.NewMonth(1998, 7), To: shared.NewMonth(2000, 12)}, shared.NewMonth(2000, 3), []string{"1998 (Jul-Dec)", "1999", "2000 (Jan-Mar)"}, []int{3, 15, 27}},
	} {
		t.Run(c.name, func(t *testing.T) {
			req := request(t)
			req.Period, req.InitialBookSize = c.period, 50
			got := project(t, projectionRun(t, req), req, c.valuation)
			if got.Valuation != c.valuation || !reflect.DeepEqual(got.Years, c.years) || !reflect.DeepEqual(got.Ages, c.ages) {
				t.Errorf("valuation %s, years %v, ages %v; want %s, %v, %v", got.Valuation, got.Years, got.Ages, c.valuation, c.years, c.ages)
			}
		})
	}
}

// A first year starting after January is left out of the factors, so two
// years give nothing to take them from.
func TestProjectReservesWithAShortFirstYear(t *testing.T) {
	req := request(t)
	req.Period = shared.Period{From: shared.NewMonth(1998, 2), To: shared.NewMonth(2000, 12)}
	req.InitialBookSize = 50
	ds := projectionRun(t, req)
	for _, c := range []struct {
		valuation shared.Month
		want      string
	}{
		{shared.NewMonth(1999, 12), reserving.ErrNoFullYear.Error()},
		{shared.NewMonth(2000, 12), ""},
	} {
		if got := cover(t, project(t, ds, req, c.valuation), "").Unavailable; got != c.want {
			t.Errorf("%s: unavailable = %q, want %q", c.valuation, got, c.want)
		}
	}
}

// The amounts of a run starting mid-year agree with sums over its payments, and
// its short first year, with no older year to develop it from, stays at its
// latest amounts.
func TestProjectReservesAmountsWithAShortFirstYear(t *testing.T) {
	req := request(t)
	req.Period = shared.Period{From: shared.NewMonth(1998, 7), To: shared.NewMonth(2001, 12)}
	ds := projectionRun(t, req)
	injury := 2
	if name := req.LOB.Claims.Sections[injury].Name; name != "third_party_injury" {
		t.Fatalf("section %d is %q", injury, name)
	}
	for _, c := range []struct {
		name      string
		valuation shared.Month
		section   int // negative for the whole book
	}{
		{"December, whole book", shared.NewMonth(2001, 12), -1},
		{"September, whole book", shared.NewMonth(2001, 9), -1},
		{"September, injury", shared.NewMonth(2001, 9), injury},
	} {
		t.Run(c.name, func(t *testing.T) {
			section := ""
			if c.section >= 0 {
				section = req.LOB.Claims.Sections[c.section].Name
			}
			got := cover(t, project(t, ds, req, c.valuation), section)
			if got.Unavailable != "" {
				t.Fatal(got.Unavailable)
			}
			paid, actual := directPaid(ds, req.Period.StartYear(), c.valuation, c.section)
			p := got.Projection
			checkAmounts(t, "latest paid", p.LatestPaid, paid)
			checkAmounts(t, "actual", p.Actual, actual)
			if p.LatestPaid[0] == 0 || p.LatestIncurred[0] == 0 {
				t.Fatal("the short first year has no claims")
			}
			for _, m := range p.Methods {
				latest := p.LatestPaid
				if strings.HasPrefix(m.ID, "incurred") {
					latest = p.LatestIncurred
				}
				checkAmounts(t, m.ID+" first ultimate", m.Ultimates[:1], latest[:1])
			}
			for _, tri := range []struct {
				name   string
				cells  [][]float64
				latest []float64
			}{{"paid", got.Paid, p.LatestPaid}, {"incurred", got.Incurred, p.LatestIncurred}} {
				if len(tri.cells) != len(tri.latest) {
					t.Fatalf("%s triangle has %d rows, want %d", tri.name, len(tri.cells), len(tri.latest))
				}
				for i, row := range tri.cells {
					if len(row) != len(tri.cells)-i || row[len(row)-1] != tri.latest[i] {
						t.Errorf("%s row %d = %v, want %d cells ending at %v", tri.name, i, row, len(tri.cells)-i, tri.latest[i])
					}
				}
			}
		})
	}
}

// directPaid sums the payments on claims occurring by the valuation month, by
// calendar year of occurrence: those made by then, and all of them.
func directPaid(ds application.Dataset, startYear int, valuation shared.Month, section int) (paid, actual []float64) {
	years := valuation.Year() - startYear + 1
	paid, actual = make([]float64, years), make([]float64, years)
	year := map[int]int{}
	for _, c := range ds.Claims {
		if (section < 0 || c.Section == section) && !c.OccurrenceDate.After(valuation.End()) {
			year[c.ID] = c.OccurrenceDate.Year() - startYear
		}
	}
	for _, tx := range ds.Transactions {
		i, ok := year[tx.ClaimID]
		if !ok || tx.Type != transaction.Payment {
			continue
		}
		actual[i] += tx.Amount.Dollars()
		if !tx.Date.After(valuation.End()) {
			paid[i] += tx.Amount.Dollars()
		}
	}
	return paid, actual
}

func checkAmounts(t *testing.T, name string, got, want []float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d years, want %d", name, len(got), len(want))
	}
	for i := range want {
		if math.Abs(got[i]-want[i]) > 0.005 {
			t.Errorf("%s, year %d = %.2f, want %.2f", name, i, got[i], want[i])
		}
	}
}

func TestProjectReservesOfOneMonth(t *testing.T) {
	req := request(t)
	month := shared.NewMonth(1998, 6)
	req.Period, req.InitialBookSize = shared.Period{From: month, To: month}, 100
	got := cover(t, project(t, projectionRun(t, req), req, month), "")
	if got.Unavailable != reserving.ErrNoFullYear.Error() {
		t.Errorf("unavailable = %q, want %q", got.Unavailable, reserving.ErrNoFullYear)
	}
}

func TestProjectReservesOfASectionWithNoClaims(t *testing.T) {
	req := request(t)
	req.InitialBookSize = 100
	section := &req.LOB.Claims.Sections[0]
	section.BaseFrequency, section.Events = 0, lob.EventParams{}
	got := cover(t, project(t, projectionRun(t, req), req, req.Period.To), section.Name)
	if got.Unavailable != "" {
		t.Fatal(got.Unavailable)
	}
	p := got.Projection
	amounts := slices.Concat(p.LatestPaid, p.LatestIncurred, p.Actual, []float64{p.ActualReserve})
	for _, m := range p.Methods {
		amounts = append(append(amounts, m.Ultimates...), m.Reserve)
	}
	for i, v := range amounts {
		if v != 0 {
			t.Errorf("amount %d = %v, want 0", i, v)
		}
	}
}

func TestProjectReservesOfABinderBook(t *testing.T) {
	l, err := config.LoadFile("../../data/property.yaml")
	if err != nil {
		t.Fatal(err)
	}
	req := application.GenerateRequest{LOB: l, Period: shared.CalendarYears(2017, 2), InitialBookSize: 100}
	got := project(t, projectionRun(t, req), req, req.Period.To)
	if len(got.Covers) != 1+len(l.Claims.Sections) {
		t.Fatalf("%d covers, want %d", len(got.Covers), 1+len(l.Claims.Sections))
	}
	for _, c := range got.Covers {
		if want := "not available for a book with annual binders"; c.Unavailable != want {
			t.Errorf("%q: unavailable = %q, want %q", c.Section, c.Unavailable, want)
		}
		if c.Paid != nil || c.Incurred != nil {
			t.Errorf("%q: a cover with no projection has triangles", c.Section)
		}
	}
}

func TestProjectReservesRejectsAValuationOutsideThePeriod(t *testing.T) {
	req := request(t)
	for _, valuation := range []shared.Month{shared.NewMonth(1997, 12), shared.NewMonth(2001, 1)} {
		_, err := application.ProjectReserves(application.Dataset{}, req.LOB, req.Period, valuation)
		if err == nil || !strings.Contains(err.Error(), "outside the period") {
			t.Errorf("%s: err = %v, want it to say the month is outside the period", valuation, err)
		}
	}
}
