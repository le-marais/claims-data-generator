package lob

import (
	"fmt"
	"math"
	"slices"

	"github.com/le-marais/claimsgen/internal/domain/shared"
)

// PoliciesTarget is the target of a change to the number of policies written.
const PoliciesTarget = "policies"

// maxChangeMonths bounds a change's month counts, so that no count overflows
// the calendar arithmetic. A hundred years is past any run.
const maxChangeMonths = 1200

// Change moves the level of one claims section's frequency, or of the policies
// written, to Factor over calendar time. It never changes pricing. A change to a
// claims section changes the true experience only, so premium does not follow
// it; a change to the policies written adds or drops whole policies with their
// premium, each priced as usual. On an events section a change scales each
// policy's hit share and saturates at the probability cap of 1.
type Change struct {
	// Target is a claims section's name, or PoliciesTarget.
	Target string
	// Factor is the level the change arrives at, relative to no change: 1 is
	// no change and 0 none at all. It holds until the target's next change.
	Factor float64
	// From is the month the change starts, as "2025-01". Exactly one of From
	// and MonthsBeforeEnd is set.
	From string
	// MonthsBeforeEnd starts the change this many whole months before the
	// run's period ends, counting the start month: 1 is the last month.
	MonthsBeforeEnd float64
	// OverMonths is how many whole months the level takes to move, linearly
	// in days, from the previous one to Factor; 0 is a step.
	OverMonths float64
}

// Schedules are the changes over time of one run as daily multipliers. A nil
// schedule is no change.
type Schedules struct {
	Policies *shared.Schedule
	// Sections has one entry per claims section, in their order.
	Sections []*shared.Schedule
}

// datedChange is a change placed in a run's period.
type datedChange struct {
	row    int // 1-based position in ChangesOverTime
	start  shared.Month
	months int
	factor float64
}

// occupied is the number of months, from its start, that no other change of
// the same target may start in.
func (d datedChange) occupied() int { return max(d.months, 1) }

// changeError names a change by its row, from 1, and its target.
func changeError(row int, c Change, format string, args ...any) error {
	return fmt.Errorf("change %d (%s): "+format, append([]any{row, c.Target}, args...)...)
}

// validateChanges checks what needs no period: Schedules checks the rest.
func (l LineOfBusiness) validateChanges() error {
	if len(l.ChangesOverTime) == 0 {
		return nil
	}
	active := map[string]bool{PoliciesTarget: true} // by target: whether a change has anything to scale
	for i, sec := range l.Claims.Sections {
		if sec.Name == PoliciesTarget {
			return fmt.Errorf("claims.sections[%d].name: a section may not be named %q when there are changes over time", i, PoliciesTarget)
		}
		active[sec.Name] = sec.Active()
	}
	whole := func(m float64) bool { return m == math.Trunc(m) && m >= 0 && m <= maxChangeMonths }
	for i, c := range l.ChangesOverTime {
		row := i + 1
		draws, known := active[c.Target]
		if !known {
			return changeError(row, c, "unknown target: must be a claims section's name or %q", PoliciesTarget)
		}
		if c.Target == PoliciesTarget && l.Book.AnnualBinders {
			return changeError(row, c, "not supported for a book with annual binders")
		}
		if !draws {
			return changeError(row, c, "the section draws no claims, so the change would have no effect")
		}
		if math.IsNaN(c.Factor) || math.IsInf(c.Factor, 0) || c.Factor < 0 {
			return changeError(row, c, "factor: must be finite and not negative, got %v", c.Factor)
		}
		if !whole(c.MonthsBeforeEnd) {
			return changeError(row, c, "months_before_end: must be a whole number of months from 0 to %d, got %v", maxChangeMonths, c.MonthsBeforeEnd)
		}
		if !whole(c.OverMonths) {
			return changeError(row, c, "over_months: must be a whole number of months from 0 to %d, got %v", maxChangeMonths, c.OverMonths)
		}
		if (c.From == "") == (c.MonthsBeforeEnd == 0) {
			return changeError(row, c, "needs exactly one of from and months_before_end")
		}
		if c.From != "" {
			if _, err := shared.ParseMonth(c.From); err != nil {
				return changeError(row, c, "from: %w", err)
			}
		}
	}
	return nil
}

// Schedules places the changes over time in a run's period and returns the
// daily multipliers of their targets. A change must start in the period, and
// two changes of one target may not share a month; its level may go on moving
// past the period's end.
func (l LineOfBusiness) Schedules(p shared.Period) (Schedules, error) {
	if err := l.validateChanges(); err != nil {
		return Schedules{}, err
	}
	byTarget := map[string][]datedChange{}
	for i, c := range l.ChangesOverTime {
		d := datedChange{row: i + 1, months: int(c.OverMonths), factor: c.Factor}
		if c.From != "" {
			d.start, _ = shared.ParseMonth(c.From) // checked by validateChanges
		} else {
			d.start = p.To.Add(1 - int(c.MonthsBeforeEnd))
		}
		if !p.Contains(d.start.Start()) {
			return Schedules{}, changeError(d.row, c, "starts %s, outside the period %s", d.start, p)
		}
		byTarget[c.Target] = append(byTarget[c.Target], d)
	}
	out := Schedules{Sections: make([]*shared.Schedule, len(l.Claims.Sections))}
	var err error
	if out.Policies, err = l.schedule(byTarget[PoliciesTarget]); err != nil {
		return Schedules{}, err
	}
	for i, sec := range l.Claims.Sections {
		if out.Sections[i], err = l.schedule(byTarget[sec.Name]); err != nil {
			return Schedules{}, err
		}
	}
	return out, nil
}

// schedule joins one target's changes into its daily multiplier.
func (l LineOfBusiness) schedule(changes []datedChange) (*shared.Schedule, error) {
	slices.SortStableFunc(changes, func(a, b datedChange) int {
		return shared.MonthsBetween(b.start, a.start)
	})
	var points []shared.SchedulePoint
	add := func(d shared.Date, factor float64) {
		// A change starting straight after the previous one begins on the
		// point that one ended on, at the same level.
		if n := len(points); n == 0 || !points[n-1].Date.Equal(d) {
			points = append(points, shared.SchedulePoint{Date: d, Factor: factor})
		}
	}
	level := 1.0
	for i, c := range changes {
		if i > 0 {
			prev := changes[i-1]
			if shared.MonthsBetween(prev.start, c.start) < prev.occupied() {
				return nil, changeError(c.row, l.ChangesOverTime[c.row-1], "overlaps change %d", prev.row)
			}
		}
		first := c.start.Start()
		if c.months == 0 {
			add(first.AddDays(-1), level)
			add(first, c.factor)
		} else {
			add(first, level)
			add(c.start.Add(c.months-1).End(), c.factor)
		}
		level = c.factor
	}
	return shared.NewSchedule(points)
}
