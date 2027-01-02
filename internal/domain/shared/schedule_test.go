package shared_test

import (
	"math"
	"testing"
	"time"

	"github.com/le-marais/claimsgen/internal/domain/shared"
)

func day(y int, m time.Month, d int) shared.Date { return shared.NewDate(y, m, d) }

func point(y int, m time.Month, d int, f float64) shared.SchedulePoint {
	return shared.SchedulePoint{Date: day(y, m, d), Factor: f}
}

func mustSchedule(t *testing.T, pts ...shared.SchedulePoint) *shared.Schedule {
	t.Helper()
	s, err := shared.NewSchedule(pts)
	if err != nil || s == nil {
		t.Fatalf("schedule = %v, %v", s, err)
	}
	return s
}

func TestScheduleFactor(t *testing.T) {
	ramp := mustSchedule(t, point(2006, 1, 1, 1), point(2006, 12, 31, 1.75))
	jump := mustSchedule(t, point(2006, 1, 1, 2))
	cases := []struct {
		name string
		s    *shared.Schedule
		d    shared.Date
		want float64
	}{
		{"ramp before first", ramp, day(2005, 12, 31), 1},
		{"ramp at first", ramp, day(2006, 1, 1), 1},
		{"ramp midway", ramp, day(2006, 7, 1), 1 + 0.75*181/364},
		{"ramp at last", ramp, day(2006, 12, 31), 1.75},
		{"ramp after last", ramp, day(2007, 6, 1), 1.75},
		{"jump before", jump, day(2005, 12, 31), 1},
		{"jump at", jump, day(2006, 1, 1), 2},
	}
	for _, c := range cases {
		if got := c.s.Factor(c.d); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("%s: Factor(%v) = %v, want %v", c.name, c.d, got, c.want)
		}
	}
}

func TestScheduleSum(t *testing.T) {
	jump := mustSchedule(t, point(2006, 1, 1, 2))
	if got := jump.Sum(day(2005, 12, 30), 4); got != 1+1+2+2 {
		t.Errorf("Sum = %v, want 6", got)
	}
	leap := mustSchedule(t, point(2004, 1, 1, 3))
	if got := leap.Sum(day(2004, 2, 28), 3); got != 9 { // 28, 29 Feb, 1 Mar
		t.Errorf("leap Sum = %v, want 9", got)
	}
}

func TestSchedulePick(t *testing.T) {
	// Factors 0, 0, 1, 3 over four days.
	s := mustSchedule(t, point(2006, 1, 1, 0), point(2006, 1, 2, 0), point(2006, 1, 3, 1), point(2006, 1, 4, 3))
	first := day(2006, 1, 1)
	for u, want := range map[float64]int{0: 2, 0.24: 2, 0.26: 3, 0.999: 3} {
		if got := s.Pick(first, 4, u); got != want {
			t.Errorf("Pick(u=%v) = %d, want %d", u, got, want)
		}
	}
}

func TestNewSchedule(t *testing.T) {
	jan := func(f float64) shared.SchedulePoint { return point(2006, 1, 1, f) }
	cases := []struct {
		name    string
		pts     []shared.SchedulePoint
		wantNil bool
		wantErr bool
	}{
		{"nil", nil, true, false},
		{"empty", []shared.SchedulePoint{}, true, false},
		{"all ones", []shared.SchedulePoint{jan(1), point(2006, 6, 1, 1)}, true, false},
		{"zero factor", []shared.SchedulePoint{jan(0)}, false, false},
		{"equal dates", []shared.SchedulePoint{jan(1), jan(2)}, false, true},
		{"decreasing dates", []shared.SchedulePoint{point(2006, 2, 1, 1), jan(2)}, false, true},
		{"NaN", []shared.SchedulePoint{jan(math.NaN())}, false, true},
		{"Inf", []shared.SchedulePoint{jan(math.Inf(1))}, false, true},
		{"negative", []shared.SchedulePoint{jan(-0.5)}, false, true},
	}
	for _, c := range cases {
		s, err := shared.NewSchedule(c.pts)
		if (err != nil) != c.wantErr || (s == nil) != (c.wantNil || c.wantErr) {
			t.Errorf("%s: got %v, %v", c.name, s, err)
		}
	}
}
