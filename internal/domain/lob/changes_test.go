package lob_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/le-marais/claimsgen/internal/domain/lob"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/infrastructure/config"
)

const injury = "third_party_injury"

var surge = lob.Change{Target: injury, Factor: 2.5, MonthsBeforeEnd: 24, OverMonths: 12}

func withChanges(t *testing.T, changes ...lob.Change) lob.LineOfBusiness {
	t.Helper()
	l, err := config.Preset("motor-personal")
	if err != nil {
		t.Fatal(err)
	}
	l.ChangesOverTime = changes
	return l
}

func day(y int, m time.Month, d int) shared.Date { return shared.NewDate(y, m, d) }

// schedule returns the named target's schedule, nil for no change.
func schedule(t *testing.T, l lob.LineOfBusiness, p shared.Period, target string) *shared.Schedule {
	t.Helper()
	s, err := l.Schedules(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Sections) != len(l.Claims.Sections) {
		t.Fatalf("%d section schedules for %d sections", len(s.Sections), len(l.Claims.Sections))
	}
	if target == lob.PoliciesTarget {
		return s.Policies
	}
	var found *shared.Schedule
	for i, sec := range l.Claims.Sections {
		if sec.Name == target {
			found = s.Sections[i]
		} else if s.Sections[i] != nil {
			t.Errorf("section %s has a schedule", sec.Name)
		}
	}
	return found
}

func TestSchedulesFactors(t *testing.T) {
	old := shared.CalendarYears(1998, 10) // 1998-01 to 2007-12
	type at struct {
		day  shared.Date
		want float64
	}
	cases := []struct {
		name    string
		changes []lob.Change
		period  shared.Period
		target  string
		at      []at
	}{
		{"surge", []lob.Change{surge}, old, injury, []at{
			{day(1998, 1, 1), 1}, {day(2006, 1, 1), 1}, {day(2006, 12, 31), 2.5}, {day(2007, 12, 31), 2.5},
		}},
		{"surge follows the period", []lob.Change{surge}, shared.CalendarYears(2017, 10), injury, []at{
			{day(2025, 1, 1), 1}, {day(2025, 1, 2), 1 + 1.5/364}, {day(2025, 12, 31), 2.5},
		}},
		{"step", []lob.Change{{Target: injury, Factor: 2, From: "2006-03"}}, old, injury, []at{
			{day(2006, 2, 28), 1}, {day(2006, 3, 1), 2}, {day(2007, 12, 31), 2},
		}},
		{"surge ended by a 1.0 row", []lob.Change{{Target: injury, Factor: 1, From: "2007-07"}, surge}, old, injury, []at{
			{day(2006, 12, 31), 2.5}, {day(2007, 6, 30), 2.5}, {day(2007, 7, 1), 1},
		}},
		{"back-to-back ramps", []lob.Change{
			{Target: injury, Factor: 2, From: "2000-01", OverMonths: 1},
			{Target: injury, Factor: 3, From: "2000-02", OverMonths: 1},
		}, old, injury, []at{
			{day(2000, 1, 1), 1}, {day(2000, 1, 31), 2}, {day(2000, 2, 1), 2}, {day(2000, 2, 29), 3},
		}},
		{"step straight after a ramp", []lob.Change{
			{Target: injury, Factor: 2, From: "2000-01", OverMonths: 2},
			{Target: injury, Factor: 3, From: "2000-03"},
		}, old, injury, []at{{day(2000, 2, 29), 2}, {day(2000, 3, 1), 3}}},
		{"ramp straight after a step", []lob.Change{
			{Target: injury, Factor: 2, From: "2000-01"},
			{Target: injury, Factor: 4, From: "2000-02", OverMonths: 1},
		}, old, injury, []at{{day(2000, 1, 31), 2}, {day(2000, 2, 1), 2}, {day(2000, 2, 29), 4}}},
		{"ramp past the period's end", []lob.Change{{Target: injury, Factor: 3, From: "2007-12", OverMonths: 2}},
			old, injury, []at{{day(2007, 12, 1), 1}, {day(2008, 1, 31), 3}}},
		{"policies", []lob.Change{{Target: lob.PoliciesTarget, Factor: 0.5, From: "1998-01"}}, old, lob.PoliciesTarget, []at{
			{day(1997, 12, 31), 1}, {day(1998, 1, 1), 0.5},
		}},
	}
	for _, c := range cases {
		s := schedule(t, withChanges(t, c.changes...), c.period, c.target)
		if s == nil {
			t.Errorf("%s: no schedule", c.name)
			continue
		}
		for _, a := range c.at {
			if got := s.Factor(a.day); math.Abs(got-a.want) > 1e-12 {
				t.Errorf("%s: Factor(%v) = %v, want %v", c.name, a.day, got, a.want)
			}
		}
	}
}

// The surge on 1998-2007 is the dated schedule the surge preset used to carry.
func TestSurgeMatchesItsDatedPoints(t *testing.T) {
	got := schedule(t, withChanges(t, surge), shared.CalendarYears(1998, 10), injury)
	want, err := shared.NewSchedule([]shared.SchedulePoint{
		{Date: day(2006, 1, 1), Factor: 1}, {Date: day(2006, 12, 31), Factor: 2.5},
	})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := got.Sum(day(2006, 1, 1), 365), want.Sum(day(2006, 1, 1), 365); a != b {
		t.Errorf("2006 Sum = %v, want %v", a, b)
	}
}

func TestNoChangeIsNoSchedule(t *testing.T) {
	for name, changes := range map[string][]lob.Change{
		"no rows":    nil,
		"factor one": {{Target: injury, Factor: 1, From: "2006-01"}},
	} {
		s := schedule(t, withChanges(t, changes...), shared.CalendarYears(1998, 10), injury)
		if s != nil {
			t.Errorf("%s: schedule %v, want none", name, s)
		}
	}
}

func TestChangeErrors(t *testing.T) {
	years := shared.CalendarYears(2006, 2) // 2006-01 to 2007-12
	step := lob.Change{Target: injury, Factor: 2, From: "2006-01"}
	with := func(edit func(c *lob.Change)) []lob.Change {
		c := step
		edit(&c)
		return []lob.Change{c}
	}
	const p = "change 1 (third_party_injury): "
	cases := []struct {
		name    string
		changes []lob.Change
		period  shared.Period
		// atPeriod marks an error that needs the period, which Validate passes.
		atPeriod bool
		want     string
	}{
		{"unknown target", with(func(c *lob.Change) { c.Target = "hail" }), years, false, "change 1 (hail): unknown target"},
		{"no target", with(func(c *lob.Change) { c.Target = "" }), years, false, "change 1 (): unknown target"},
		{"NaN factor", with(func(c *lob.Change) { c.Factor = math.NaN() }), years, false, p + "factor"},
		{"infinite factor", with(func(c *lob.Change) { c.Factor = math.Inf(1) }), years, false, p + "factor"},
		{"negative factor", with(func(c *lob.Change) { c.Factor = -1 }), years, false, p + "factor"},
		{"part months before end", with(func(c *lob.Change) { c.From, c.MonthsBeforeEnd = "", 1.5 }), years, false, p + "months_before_end"},
		{"negative months before end", with(func(c *lob.Change) { c.From, c.MonthsBeforeEnd = "", -1 }), years, false, p + "months_before_end"},
		{"part over months", with(func(c *lob.Change) { c.OverMonths = 0.5 }), years, false, p + "over_months"},
		{"negative over months", with(func(c *lob.Change) { c.OverMonths = -2 }), years, false, p + "over_months"},
		{"NaN over months", with(func(c *lob.Change) { c.OverMonths = math.NaN() }), years, false, p + "over_months"},
		{"huge over months", with(func(c *lob.Change) { c.OverMonths = 1e18 }), years, false, p + "over_months"},
		{"no start", with(func(c *lob.Change) { c.From = "" }), years, false, p + "needs exactly one of from and months_before_end"},
		{"two starts", with(func(c *lob.Change) { c.MonthsBeforeEnd = 12 }), years, false, p + "needs exactly one of from and months_before_end"},
		{"bad month", with(func(c *lob.Change) { c.From = "2006-13" }), years, false, p + `from: "2006-13" is not a month`},
		{"starts before the period", with(func(c *lob.Change) { c.From = "2005-12" }), years, true,
			p + "starts 2005-12, outside the period 2006-01 to 2007-12"},
		{"starts after the period", with(func(c *lob.Change) { c.From = "2008-01" }), years, true,
			p + "starts 2008-01, outside the period 2006-01 to 2007-12"},
		{"surge on a 12-month period", []lob.Change{surge}, shared.CalendarYears(2006, 1), true,
			p + "starts 2005-01, outside the period 2006-01 to 2006-12"},
		{"same start", []lob.Change{step, step}, years, true, "change 2 (third_party_injury): overlaps change 1"},
		{"inside a ramp", []lob.Change{
			{Target: injury, Factor: 2, From: "2006-01", OverMonths: 12},
			{Target: injury, Factor: 1, From: "2006-12"},
		}, years, true, "change 2 (third_party_injury): overlaps change 1"},
		{"earlier row listed second", []lob.Change{
			{Target: injury, Factor: 1, From: "2006-06"},
			{Target: injury, Factor: 2, From: "2006-01", OverMonths: 12},
		}, years, true, "change 1 (third_party_injury): overlaps change 2"},
		{"second row", []lob.Change{step, {Target: "hail", Factor: 2, From: "2006-01"}}, years, false, "change 2 (hail): unknown target"},
	}
	for _, c := range cases {
		l := withChanges(t, c.changes...)
		_, err := l.Schedules(c.period)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Schedules error = %v, want %q", c.name, err, c.want)
		}
		err = l.Validate()
		if c.atPeriod && err != nil {
			t.Errorf("%s: Validate error = %v, want none", c.name, err)
		}
		if !c.atPeriod && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: Validate error = %v, want %q", c.name, err, c.want)
		}
	}
}

// A section that draws no claims has nothing for a change to scale.
func TestChangeOfAnInactiveSection(t *testing.T) {
	for _, c := range []struct {
		name string
		off  bool
		want string
	}{
		{"draws claims", false, ""},
		{"draws none", true, "change 1 (weather): the section draws no claims, so the change would have no effect"},
	} {
		l := withChanges(t, lob.Change{Target: "weather", Factor: 2, From: "2006-01"})
		for i := range l.Claims.Sections {
			if l.Claims.Sections[i].Name == "weather" && c.off {
				l.Claims.Sections[i].Events = lob.EventParams{}
			}
		}
		got := ""
		if err := l.Validate(); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: Validate error = %q, want %q", c.name, got, c.want)
		}
	}
}

// A section named policies would make the target ambiguous, but only a run
// with changes needs the name.
func TestPoliciesSectionName(t *testing.T) {
	l := withChanges(t)
	l.Claims.Sections[0].Name, l.Pricing.Sections[0].Name = lob.PoliciesTarget, lob.PoliciesTarget
	if err := l.Validate(); err != nil {
		t.Fatalf("without changes: %v", err)
	}
	l.ChangesOverTime = []lob.Change{{Target: injury, Factor: 2, From: "2006-01"}}
	if err := l.Validate(); err == nil || !strings.Contains(err.Error(), `a section may not be named "policies"`) {
		t.Errorf("with changes: %v", err)
	}
}
