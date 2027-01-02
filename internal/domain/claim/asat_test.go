package claim_test

import (
	"testing"
	"time"

	"github.com/le-marais/claimsgen/internal/domain/claim"
	"github.com/le-marais/claimsgen/internal/domain/shared"
)

func TestAsAt(t *testing.T) {
	day := func(m time.Month, d int) shared.Date { return shared.NewDate(2000, m, d) }
	// Reported on a Saturday, opened on the Monday, closed, then reopened.
	c := claim.Claim{
		ID: 7, OccurrenceDate: day(time.March, 1), Reported: day(time.March, 4),
		Episodes: []claim.Episode{
			{Open: day(time.March, 6), Close: day(time.May, 10), Ultimate: shared.FromDollars(500), OpeningCase: shared.FromDollars(400)},
			{Open: day(time.July, 3), Close: day(time.September, 8), Ultimate: shared.FromDollars(200), OpeningCase: shared.FromDollars(150)},
		},
	}
	for _, tc := range []struct {
		name     string
		at       shared.Date
		reported bool
		episodes int
		closed   bool
		close    shared.Date
	}{
		{"before report", day(time.March, 3), false, 0, false, shared.Date{}},
		{"reported, not opened", day(time.March, 5), true, 0, false, shared.Date{}},
		{"opening day", day(time.March, 6), true, 1, false, shared.Date{}},
		{"the day before close", day(time.May, 9), true, 1, false, shared.Date{}},
		{"closing day", day(time.May, 10), true, 1, true, day(time.May, 10)},
		{"closed, before the reopen", day(time.July, 2), true, 1, true, day(time.May, 10)},
		{"reopened", day(time.July, 31), true, 2, false, shared.Date{}},
		{"closed again", day(time.December, 31), true, 2, true, day(time.September, 8)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := c.AsAt(tc.at)
			if ok != tc.reported {
				t.Fatalf("reported = %v, want %v", ok, tc.reported)
			}
			if !ok {
				return
			}
			if got.ID != 7 || !got.ReportDate().Equal(day(time.March, 4)) {
				t.Errorf("claim %d reported %s, want 7 on 2000-03-04", got.ID, got.ReportDate())
			}
			if len(got.Episodes) != tc.episodes || got.Opened() != (tc.episodes > 0) || got.Closed() != tc.closed {
				t.Fatalf("%d episodes, opened %v, closed %v; want %d, closed %v", len(got.Episodes), got.Opened(), got.Closed(), tc.episodes, tc.closed)
			}
			if tc.episodes > 0 && !got.CloseDate().Equal(tc.close) {
				t.Errorf("close = %s, want %s", got.CloseDate(), tc.close)
			}
			if got.Opened() && !got.Closed() && got.Episodes[tc.episodes-1].Ultimate != 0 {
				t.Error("an open episode carries its true cost")
			}
		})
	}
	if c.Episodes[1].Close.IsZero() || c.Episodes[1].Ultimate == 0 {
		t.Error("AsAt changed the original claim")
	}
}
