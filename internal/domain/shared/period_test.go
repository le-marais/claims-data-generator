package shared_test

import (
	"testing"
	"time"

	"github.com/le-marais/claimsgen/internal/domain/shared"
)

func period(fromYear int, from time.Month, toYear int, to time.Month) shared.Period {
	return shared.Period{From: shared.NewMonth(fromYear, from), To: shared.NewMonth(toYear, to)}
}

func TestParseMonth(t *testing.T) {
	for _, c := range []struct {
		in   string
		want shared.Month
		ok   bool
	}{
		{"2017-01", shared.NewMonth(2017, time.January), true},
		{"2026-12", shared.NewMonth(2026, time.December), true},
		{"2017-13", shared.Month{}, false},
		{"2017-1", shared.Month{}, false},
		{"2017", shared.Month{}, false},
		{"2017-01-01", shared.Month{}, false},
		{"", shared.Month{}, false},
	} {
		got, err := shared.ParseMonth(c.in)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("ParseMonth(%q) = %s, %v; want %s, ok %v", c.in, got, err, c.want, c.ok)
		}
	}
}

func TestPeriodSpan(t *testing.T) {
	for _, c := range []struct {
		p                        shared.Period
		months, startYear, years int
		text                     string
	}{
		{shared.CalendarYears(2017, 10), 120, 2017, 10, "2017-01 to 2026-12"},
		{period(2017, time.July, 2026, time.September), 111, 2017, 10, "2017-07 to 2026-09"},
		{period(2026, time.March, 2026, time.March), 1, 2026, 1, "2026-03 to 2026-03"},
		{period(2017, time.December, 2018, time.January), 2, 2017, 2, "2017-12 to 2018-01"},
	} {
		if got := c.p.Months(); got != c.months {
			t.Errorf("%s: Months = %d, want %d", c.p, got, c.months)
		}
		if got := c.p.StartYear(); got != c.startYear {
			t.Errorf("%s: StartYear = %d, want %d", c.p, got, c.startYear)
		}
		if got := c.p.Years(); got != c.years {
			t.Errorf("%s: Years = %d, want %d", c.p, got, c.years)
		}
		if got := c.p.String(); got != c.text {
			t.Errorf("String = %q, want %q", got, c.text)
		}
	}
}

func TestPeriodContains(t *testing.T) {
	p := period(2017, time.July, 2018, time.June)
	for _, c := range []struct {
		d    shared.Date
		want bool
	}{
		{shared.NewDate(2017, time.June, 30), false},
		{shared.NewDate(2017, time.July, 1), true},
		{shared.NewDate(2018, time.June, 30), true},
		{shared.NewDate(2018, time.July, 1), false},
	} {
		if got := p.Contains(c.d); got != c.want {
			t.Errorf("Contains(%s) = %v, want %v", c.d, got, c.want)
		}
	}
}

func TestPeriodYearLabel(t *testing.T) {
	for _, c := range []struct {
		p    shared.Period
		year int
		want string
	}{
		{shared.CalendarYears(2017, 10), 2026, "2026"},
		{period(2017, time.July, 2026, time.September), 2026, "2026 (Jan-Sep)"},
		{period(2017, time.July, 2026, time.September), 2017, "2017 (Jul-Dec)"},
		{period(2017, time.July, 2026, time.September), 2020, "2020"},
		{period(2026, time.March, 2026, time.March), 2026, "2026 (Mar)"},
		{period(2026, time.March, 2026, time.May), 2026, "2026 (Mar-May)"},
	} {
		if got := c.p.YearLabel(c.year); got != c.want {
			t.Errorf("%s: YearLabel(%d) = %q, want %q", c.p, c.year, got, c.want)
		}
	}
}

func TestPeriodWholeYears(t *testing.T) {
	for _, c := range []struct {
		p, want shared.Period
		ok      bool
	}{
		{shared.CalendarYears(2017, 10), shared.CalendarYears(2017, 10), true},
		{period(2017, time.July, 2026, time.September), shared.CalendarYears(2018, 8), true},
		{period(2017, time.January, 2018, time.November), shared.CalendarYears(2017, 1), true},
		{period(2017, time.July, 2018, time.June), shared.Period{}, false},
		{period(2017, time.February, 2017, time.November), shared.Period{}, false},
	} {
		got, ok := c.p.WholeYears()
		if got != c.want || ok != c.ok {
			t.Errorf("%s: WholeYears = %s, %v; want %s, %v", c.p, got, ok, c.want, c.ok)
		}
	}
}

func TestPeriodValidate(t *testing.T) {
	for _, c := range []struct {
		p    shared.Period
		want string
	}{
		{shared.Period{}, "period: needs a first and a last month"},
		{shared.Period{From: shared.NewMonth(2017, time.January)}, "period: needs a first and a last month"},
		{shared.Period{To: shared.NewMonth(2017, time.January)}, "period: needs a first and a last month"},
		{shared.CalendarYears(2017, 1), ""},
		{period(2017, time.January, 2017, time.January), ""},
		{period(2017, time.January, 2016, time.December), "period: ends 2016-12, before it starts 2017-01"},
	} {
		got := ""
		if err := c.p.Validate(); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: Validate = %q, want %q", c.p, got, c.want)
		}
	}
}
