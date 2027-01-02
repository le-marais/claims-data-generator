package shared

import (
	"errors"
	"fmt"
	"time"
)

// Period is a span of whole calendar months, From and To both included. It is
// what a run covers.
type Period struct {
	From, To Month
}

// CalendarYears is the period of years whole calendar years, January to
// December, from startYear.
func CalendarYears(startYear, years int) Period {
	from := NewMonth(startYear, time.January)
	return Period{From: from, To: from.Add(years*12 - 1)}
}

// ParseMonth reads a month such as "2017-01".
func ParseMonth(s string) (Month, error) {
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return Month{}, fmt.Errorf("%q is not a month in the form YYYY-MM", s)
	}
	return NewMonth(t.Year(), t.Month()), nil
}

// Validate rejects a period with no first or last month, and one that ends
// before it starts.
func (p Period) Validate() error {
	if p.From == (Month{}) || p.To == (Month{}) {
		return errors.New("period: needs a first and a last month")
	}
	if p.Months() < 1 {
		return fmt.Errorf("period: ends %s, before it starts %s", p.To, p.From)
	}
	return nil
}

// Months is the number of months in the period.
func (p Period) Months() int { return MonthsBetween(p.From, p.To) + 1 }

// Contains reports whether the date falls in one of the period's months.
func (p Period) Contains(d Date) bool {
	m := d.Month()
	return MonthsBetween(p.From, m) >= 0 && MonthsBetween(m, p.To) >= 0
}

// StartYear is the calendar year the period starts in.
func (p Period) StartYear() int { return p.From.Year() }

// Years is the number of calendar years the period touches, whole or in part.
func (p Period) Years() int { return p.To.Year() - p.From.Year() + 1 }

// WholeYears is the period's January to December years; ok is false when it
// holds none.
func (p Period) WholeYears() (whole Period, ok bool) {
	first, last := p.From.Year(), p.To.Year()
	if p.From.Month() != time.January {
		first++
	}
	if p.To.Month() != time.December {
		last--
	}
	if last < first {
		return Period{}, false
	}
	return CalendarYears(first, last-first+1), true
}

// YearLabel names a calendar year the period touches: "2026", or for a part
// year with its months in the period, "2026 (Jan-Sep)" or "2026 (Sep)".
func (p Period) YearLabel(year int) string {
	from, to := time.January, time.December
	if year == p.From.Year() {
		from = p.From.Month()
	}
	if year == p.To.Year() {
		to = p.To.Month()
	}
	short := func(m time.Month) string { return m.String()[:3] }
	switch {
	case from == time.January && to == time.December:
		return fmt.Sprint(year)
	case from == to:
		return fmt.Sprintf("%d (%s)", year, short(from))
	}
	return fmt.Sprintf("%d (%s-%s)", year, short(from), short(to))
}

// String formats the period as "2017-01 to 2026-12".
func (p Period) String() string { return p.From.String() + " to " + p.To.String() }
