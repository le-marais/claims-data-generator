package claim_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/le-marais/claimsgen/internal/domain/claim"
	"github.com/le-marais/claimsgen/internal/domain/lob"
	"github.com/le-marais/claimsgen/internal/domain/policy"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/infrastructure/random"
)

func day(y int, m time.Month, d int) shared.Date { return shared.NewDate(y, m, d) }

func point(y int, m time.Month, d int, factor float64) shared.SchedulePoint {
	return shared.SchedulePoint{Date: day(y, m, d), Factor: factor}
}

// scheduled is a claim simulator whose one section carries the schedule.
func scheduled(t *testing.T, p lob.ClaimParams, section int, pts ...shared.SchedulePoint) *claim.ClaimSimulator {
	t.Helper()
	s, err := shared.NewSchedule(pts)
	if err != nil {
		t.Fatal(err)
	}
	schedules := make([]*shared.Schedule, len(p.Sections))
	schedules[section] = s
	return claim.NewClaimSimulator(p).WithSchedules(schedules)
}

// threeYearBook has policies starting through 1998 to 2000, so each calendar
// year of 1999 and 2000 is covered by about the same number of policies.
func threeYearBook(n int) []policy.Policy {
	book := fixedBook(n, 20000, 0, 1.0)
	for i := range book {
		book[i].CoverStart = day(1998, 1, 1).AddDays(i % 1095)
		book[i].CoverEnd = book[i].CoverStart.AddDays(364)
	}
	return book
}

func inYear(claims []claim.Claim, year int) int {
	n := 0
	for _, c := range claims {
		if c.OccurrenceDate.Year() == year {
			n++
		}
	}
	return n
}

func TestFrequencyIdentityScheduleMatchesNoSchedule(t *testing.T) {
	book := fixedBook(3000, 20000, 300, 1.0)
	plain := claim.NewClaimSimulator(params()).Simulate(random.NewSource(3), book)
	got := scheduled(t, params(), ownDamage, point(1998, 1, 1, 1), point(1999, 1, 1, 1)).Simulate(random.NewSource(3), book)
	if !reflect.DeepEqual(plain, got) {
		t.Fatal("an all-ones schedule changed the claims")
	}
}

func TestFrequencyJumpScalesOccurrences(t *testing.T) {
	p := only(params(), ownDamage, 0.3)
	book := threeYearBook(20000)
	base := claim.NewClaimSimulator(p).WithWindow(1998, 3).Simulate(random.NewSource(4), book)
	jumped := scheduled(t, p, ownDamage, point(2000, 1, 1, 2)).
		WithWindow(1998, 3).Simulate(random.NewSource(4), book)
	ratio := (float64(inYear(jumped, 2000)) / float64(inYear(jumped, 1999))) /
		(float64(inYear(base, 2000)) / float64(inYear(base, 1999)))
	if ratio < 1.9 || ratio > 2.1 {
		t.Errorf("2000 over 1999 ratio is %v times the unscheduled ratio, want 1.9-2.1", ratio)
	}
}

func TestFrequencyZeroFactorDaysHaveNoClaims(t *testing.T) {
	sim := scheduled(t, only(params(), ownDamage, 0.5), ownDamage, point(1999, 1, 1, 0), point(1999, 7, 1, 0))
	claims := sim.WithWindow(1998, 3).Simulate(random.NewSource(5), threeYearBook(6000))
	if len(claims) == 0 {
		t.Fatal("no claims")
	}
	for _, c := range claims {
		if !c.OccurrenceDate.Before(day(1999, 1, 1)) && c.OccurrenceDate.Before(day(1999, 7, 1)) {
			t.Fatalf("claim occurred %v inside the zero-factor window", c.OccurrenceDate)
		}
	}
}

func TestFrequencyScheduleIsolatedToItsSection(t *testing.T) {
	book := fixedBook(3000, 20000, 300, 1.0)
	plain := claim.NewClaimSimulator(params()).Simulate(random.NewSource(6), book)
	got := scheduled(t, params(), thirdParty, point(1998, 6, 1, 3)).Simulate(random.NewSource(6), book)
	pick := func(cs []claim.Claim) []claim.Claim {
		var out []claim.Claim
		for _, c := range cs {
			if c.Section == ownDamage {
				c.ID = 0 // IDs follow report order across sections
				out = append(out, c)
			}
		}
		return out
	}
	if a, b := pick(plain), pick(got); len(a) == 0 || !reflect.DeepEqual(a, b) {
		t.Fatalf("own damage moved: %d vs %d claims", len(a), len(b))
	}
}

func TestFrequencyOnEventsSectionSaturatesAtTheCap(t *testing.T) {
	book := fixedBook(2000, 20000, 0, 1.0)
	for i := range book {
		book[i].CoverStart = day(1998, 1, 1)
		book[i].CoverEnd = book[i].CoverStart.AddDays(364)
	}
	run := func(factor float64) (claims []claim.Claim, events int) {
		p := only(weather(params(), hail), 2, 0)
		src := random.NewSource(7)
		set := claim.DrawEvents(src, p.Sections, 1998, 1)
		return scheduled(t, p, 2, point(1990, 1, 1, factor)).WithEvents(set).WithWindow(1998, 1).Simulate(src.Split("claims"), book), len(set[2])
	}
	hit, events := run(1000)
	if events == 0 || len(hit) != events*len(book) {
		t.Errorf("factor 1000: %d claims, want every policy hit by each of %d events", len(hit), events)
	}
	if none, _ := run(0); len(none) != 0 {
		t.Errorf("factor 0: %d event claims, want none", len(none))
	}
}
