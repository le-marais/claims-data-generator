package application_test

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/le-marais/claimsgen/internal/application"
	"github.com/le-marais/claimsgen/internal/domain/policy"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/transaction"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
	"github.com/le-marais/claimsgen/internal/infrastructure/random"
)

func monthEnd(year int, m time.Month) shared.Date { return shared.NewMonth(year, m).End() }

// Cutting the ledger and aggregating it must give the triangle and exposure
// the extract carries, which are cut from the full run's. So nothing after
// the date is in either, and nothing before it is missing.
func TestCutAtAgreesWithAggregatingTheCutLedger(t *testing.T) {
	for _, preset := range []string{"motor-personal", "motor-commercial"} {
		req := presetRequest(t, preset, 500)
		req.Period = shared.CalendarYears(1998, 4)
		ds, err := application.GenerateDataset(t.Context(), random.NewSource(11), req)
		if err != nil {
			t.Fatal(err)
		}
		for _, basis := range []triangle.OriginBasis{triangle.AccidentMonth, triangle.UnderwritingMonth} {
			ag, err := application.Aggregate(ds, req.Period, basis)
			if err != nil {
				t.Fatal(err)
			}
			for _, date := range []shared.Date{
				monthEnd(1998, time.January), monthEnd(2000, time.June), monthEnd(2001, time.December),
				monthEnd(2004, time.March), monthEnd(2060, time.December),
			} {
				t.Run(preset+" "+string(basis)+" "+date.String(), func(t *testing.T) {
					ex, err := application.CutAt(ds, ag, date)
					if err != nil {
						t.Fatal(err)
					}
					months := shared.MonthsBetween(ag.Grid.StartMonth, date.Month()) + 1
					origins := min(months, req.Period.Months())
					want, err := triangle.BuildMonthlyGrid(ex.Dataset.Policies, ex.Dataset.Claims, ex.Dataset.Transactions, ag.Grid.StartMonth, origins, basis)
					if err != nil {
						t.Fatal(err)
					}
					got := ex.Aggregates.Grid
					if got.Origins() != origins || got.DevPeriods != months || want.DevPeriods > months {
						t.Fatalf("grid is %d x %d, the cut ledger's %d x %d; want %d x %d", got.Origins(), got.DevPeriods, want.Origins(), want.DevPeriods, origins, months)
					}
					for o := range origins {
						if n := got.RowPeriods(o); n != months-o {
							t.Fatalf("row %d holds %d cells, want %d", o, n, months-o)
						}
						for d := 1; d <= months; d++ {
							for _, m := range []triangle.Measure{triangle.MeasurePaid, triangle.MeasurePaidNet, triangle.MeasureIncurred, triangle.MeasureReported} {
								if g, w := got.Cell(m, o, d), want.Cell(m, o, d); math.Abs(g-w) > 1e-6 {
									t.Fatalf("measure %d at (%d, %d) = %v, want %v", m, o, d, g, w)
								}
							}
						}
					}
					exposure := triangle.ExposureByMonth(ex.Dataset.Policies, ag.Grid.StartMonth, origins, basis)
					if !reflect.DeepEqual(ex.Aggregates.Exposure, exposure) {
						t.Error("exposure differs from the cut policies' exposure")
					}
				})
			}
		}
	}
}

// Every claim in an extract reconciles on its own, and no field shows what
// happens after the date.
func TestCutAtHoldsOnlyWhatWasKnown(t *testing.T) {
	req := presetRequest(t, "motor-personal", 4000)
	req.Period = shared.CalendarYears(1998, 4)
	ds, err := application.GenerateDataset(t.Context(), random.NewSource(11), req)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := application.Aggregate(ds, req.Period, triangle.AccidentMonth)
	if err != nil {
		t.Fatal(err)
	}
	before := ds.Transactions[len(ds.Transactions)-1]
	// 31 March 2001 is a Saturday, so some claims are reported but not opened.
	date := monthEnd(2001, time.March)
	ex, err := application.CutAt(ds, ag, date)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ex.Dataset.Policies {
		if p.CoverStart.After(date) {
			t.Fatalf("policy %d incepts on %s", p.ID, p.CoverStart)
		}
	}
	// IDs run from 1 without gaps, which would show claims or movements to come.
	known := map[int]bool{}
	for i, c := range ex.Dataset.Claims {
		if c.ID != i+1 {
			t.Fatalf("claim %d has ID %d", i+1, c.ID)
		}
		known[c.ID] = true
	}
	for i, tx := range ex.Dataset.Transactions {
		if tx.ID != i+1 || tx.Date.After(date) || !known[tx.ClaimID] {
			t.Fatalf("transaction %d = %+v", i+1, tx)
		}
	}
	var open, closed, unopened, reopenLater int
	for i, c := range ex.Dataset.Claims {
		pos, full := ex.Positions[c.ID], ds.Claims[i]
		switch {
		case !c.Opened():
			unopened++
			if pos != (transaction.Position{}) {
				t.Errorf("claim %d is not opened but holds %+v", c.ID, pos)
			}
		case c.Closed():
			closed++
			if pos.Outstanding != 0 {
				t.Errorf("closed claim %d has %s outstanding", c.ID, pos.Outstanding)
			}
			if len(full.Episodes) > len(c.Episodes) {
				reopenLater++
			}
		default:
			open++
			if pos.Outstanding < 0 || !c.CloseDate().IsZero() {
				t.Errorf("open claim %d has %s outstanding and close %s", c.ID, pos.Outstanding, c.CloseDate())
			}
		}
		if pos.Paid > full.Cost() {
			t.Errorf("claim %d paid %s, more than it ever costs, %s", c.ID, pos.Paid, full.Cost())
		}
	}
	if open == 0 || closed == 0 || unopened == 0 || reopenLater == 0 {
		t.Errorf("open %d, closed %d, unopened %d, to reopen %d; want the run to cover each", open, closed, unopened, reopenLater)
	}
	if ex.Open() != open+unopened {
		t.Errorf("Open() = %d, want %d", ex.Open(), open+unopened)
	}
	if got := ds.Transactions[len(ds.Transactions)-1]; got != before {
		t.Error("CutAt changed the full run")
	}
	if ex.Aggregates.EarnedPremium != nil || len(ex.Aggregates.Annual.Paid.Cells) != 0 {
		t.Error("the extract carries the full run's annual triangles")
	}
}

func TestCutAtRejects(t *testing.T) {
	full := application.Aggregates{Period: shared.CalendarYears(1998, 1)}
	for name, c := range map[string]struct {
		ds   application.Dataset
		date shared.Date
		want string
	}{
		"mid-month":        {application.Dataset{}, shared.NewDate(2000, time.February, 28), "use 2000-01-31 or 2000-02-29"},
		"before the run":   {application.Dataset{}, monthEnd(1997, time.December), "first month"},
		"a book of binder": {application.Dataset{Binders: []policy.Binder{{ID: 1}}}, monthEnd(2000, time.June), "binders"},
	} {
		if _, err := application.CutAt(c.ds, full, c.date); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to mention %q", name, err, c.want)
		}
	}
}
