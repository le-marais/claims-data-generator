package application_test

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/le-marais/claimsgen/internal/application"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/transaction"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
	"github.com/le-marais/claimsgen/internal/infrastructure/config"
	"github.com/le-marais/claimsgen/internal/infrastructure/random"
)

func months(fromYear int, from time.Month, toYear int, to time.Month) shared.Period {
	return shared.Period{From: shared.NewMonth(fromYear, from), To: shared.NewMonth(toYear, to)}
}

// periodRun generates a personal motor run of the period with seed 1.
func periodRun(t *testing.T, p shared.Period) application.Dataset {
	t.Helper()
	req := presetRequest(t, "motor-personal", 2000)
	req.Period = p
	ds, err := application.GenerateDataset(t.Context(), random.NewSource(1), req)
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

// A run of part years is the run of the whole years they touch, cut to the
// period's months.
func TestPartYearRunKeepsTheWholeYearRunsMonths(t *testing.T) {
	short := months(1999, time.July, 2000, time.September)
	full := shared.CalendarYears(1999, 2)
	fullDS, shortDS := periodRun(t, full), periodRun(t, short)
	fullAg, err := application.Aggregate(fullDS, full, triangle.AccidentMonth)
	if err != nil {
		t.Fatal(err)
	}
	shortAg, err := application.Aggregate(shortDS, short, triangle.AccidentMonth)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("claims and transactions", func(t *testing.T) {
		shortID := map[int]int{} // by the full run's claim ID
		for _, c := range fullDS.Claims {
			if !short.Contains(c.OccurrenceDate) {
				continue
			}
			i := len(shortID)
			if i >= len(shortDS.Claims) {
				t.Fatalf("the short run has %d claims, too few", len(shortDS.Claims))
			}
			shortID[c.ID] = i + 1
			c.ID = i + 1
			if !reflect.DeepEqual(shortDS.Claims[i], c) {
				t.Fatalf("claim %d = %+v, want %+v", i+1, shortDS.Claims[i], c)
			}
		}
		if len(shortID) == 0 || len(shortID) != len(shortDS.Claims) || len(shortID) == len(fullDS.Claims) {
			t.Fatalf("%d of the full run's %d claims are in the period, the short run has %d", len(shortID), len(fullDS.Claims), len(shortDS.Claims))
		}
		var want []transaction.Transaction
		for _, tx := range fullDS.Transactions {
			if id, ok := shortID[tx.ClaimID]; ok {
				tx.ID, tx.ClaimID = len(want)+1, id
				want = append(want, tx)
			}
		}
		if !reflect.DeepEqual(shortDS.Transactions, want) {
			t.Errorf("the short run's %d transactions differ from the full run's %d for the same claims", len(shortDS.Transactions), len(want))
		}
	})

	t.Run("policies", func(t *testing.T) {
		first, last := shared.NewDate(1998, time.July, 1), shared.NewDate(2000, time.September, 30)
		want := fullDS.Policies[:0:0]
		for _, p := range fullDS.Policies {
			if !p.CoverStart.Before(first) && !p.CoverStart.After(last) {
				want = append(want, p)
			}
		}
		if len(want) == len(fullDS.Policies) {
			t.Fatal("the full run writes no policy outside the short run's")
		}
		if !reflect.DeepEqual(shortDS.Policies, want) {
			t.Errorf("the short run has %d policies, want the full run's %d from %s to %s", len(shortDS.Policies), len(want), first, last)
		}
	})

	t.Run("grid and exposure", func(t *testing.T) {
		if shortAg.Period != short || shortAg.Grid.StartMonth != short.From || shortAg.Grid.Origins() != 15 {
			t.Errorf("period %s, grid of %d months from %s", shortAg.Period, shortAg.Grid.Origins(), shortAg.Grid.StartMonth)
		}
		if !reflect.DeepEqual(shortAg.Exposure, fullAg.Exposure[6:21]) {
			t.Error("exposure differs from the full run's rows for the period's months")
		}
		if len(shortAg.EarnedPremium) != 2 || len(shortAg.Annual.Paid.Cells) != 2 {
			t.Errorf("%d years of earned premium and %d accident years, want 2", len(shortAg.EarnedPremium), len(shortAg.Annual.Paid.Cells))
		}
	})

	t.Run("summary", func(t *testing.T) {
		got := application.Summarize(shortDS, short)
		var labels []string
		for _, y := range got.Years {
			labels = append(labels, y.Label)
		}
		if want := []string{"1999 (Jul-Dec)", "2000 (Jan-Sep)"}; !slices.Equal(labels, want) {
			t.Fatalf("labels = %v, want %v", labels, want)
		}
		starting := 0
		for _, p := range shortDS.Policies {
			if short.Contains(p.CoverStart) {
				starting++
			}
		}
		if got.Total.Policies != starting || starting == len(shortDS.Policies) {
			t.Errorf("policies = %d, want the %d starting in the period, of %d", got.Total.Policies, starting, len(shortDS.Policies))
		}
		if got.Total.Claims != len(shortDS.Claims) {
			t.Errorf("claims = %d, want %d", got.Total.Claims, len(shortDS.Claims))
		}
		premium := 0.0
		for _, m := range shortAg.Exposure {
			premium += m.Premium
		}
		if math.Abs(got.Total.EarnedPremium-premium) > 1e-6 {
			t.Errorf("earned premium = %v, exposure rows sum to %v", got.Total.EarnedPremium, premium)
		}
	})

	t.Run("valuation date", func(t *testing.T) {
		if err := application.CheckValuationDate(monthEnd(1999, time.July), short); err != nil {
			t.Errorf("the period's first month end: %v", err)
		}
		if err := application.CheckValuationDate(monthEnd(1999, time.June), short); err == nil {
			t.Error("a month end before the period: no error")
		}
	})
}

func TestRealismCheckUsesWholeYearsOnly(t *testing.T) {
	req := presetRequest(t, "motor-personal", 2000)
	check := application.RealismCheck{Line: application.PrivatePassengerAuto, Sections: []string{"third_party_property", "third_party_injury"}}
	sections := []int{thirdPartyProperty, thirdPartyInjury}
	for _, c := range []struct {
		name    string
		p       shared.Period
		leftOut []string
		wantErr string
	}{
		{"whole years", shared.CalendarYears(1999, 2), nil, ""},
		{"a part year at each end", months(1999, time.July, 2001, time.June), []string{"1999 (Jul-Dec)", "2001 (Jan-Jun)"}, ""},
		{"no whole year", months(1999, time.July, 2000, time.June), nil,
			"realism check: needs at least one whole calendar year, got 1999-07 to 2000-06"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ds := periodRun(t, c.p)
			res, err := application.RunRealismCheck(ds, req.LOB, c.p, check)
			if c.wantErr != "" {
				if err == nil || err.Error() != c.wantErr {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(res.LeftOut, c.leftOut) {
				t.Errorf("left out %v, want %v", res.LeftOut, c.leftOut)
			}
			whole, _ := c.p.WholeYears()
			report, err := application.EvaluateRealism(ds, whole, sections, res.Reference.Ranges)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := fmt.Sprint(res.Report), fmt.Sprint(report); got != want {
				t.Errorf("report differs from the whole years' report:\n%s\nwant:\n%s", got, want)
			}
			counted := map[int]bool{}
			for _, cl := range ds.Claims {
				counted[cl.ID] = whole.Contains(cl.OccurrenceDate) && slices.Contains(sections, cl.Section)
			}
			var checked, total float64
			for _, tx := range ds.Transactions {
				if tx.Type != transaction.Payment {
					continue
				}
				total += tx.Amount.Dollars()
				if counted[tx.ClaimID] {
					checked += tx.Amount.Dollars()
				}
			}
			if math.Abs(res.PaidShare-checked/total) > 1e-12 {
				t.Errorf("paid share = %v, want %v", res.PaidShare, checked/total)
			}
		})
	}
}

func TestBinderBookNeedsWholeYears(t *testing.T) {
	l, err := config.LoadFile("../../data/property.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = application.GenerateDataset(t.Context(), random.NewSource(1), application.GenerateRequest{
		LOB: l, Period: months(1999, time.July, 2000, time.December), InitialBookSize: 100,
	})
	want := "period: a book with annual binders needs whole calendar years, January to December, got 1999-07 to 2000-12"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}
