package claim

import "github.com/le-marais/claimsgen/internal/domain/shared"

// AsAt is the claim as it was known at the end of a day, and whether it had
// been reported by then. It keeps the episodes opened by the day. An episode
// still open has a zero Close, and no Ultimate or Nil, which only its close
// reveals. A claim closed by the day that reopens later shows its first close,
// with nothing to say it will reopen. A claim reported on a day the office is
// shut, and not yet opened, has no episodes.
func (c Claim) AsAt(day shared.Date) (Claim, bool) {
	reported := c.ReportDate()
	if reported.After(day) {
		return Claim{}, false
	}
	known := c
	known.Reported = reported
	known.Episodes = nil
	for _, e := range c.Episodes {
		if e.Open.After(day) {
			break
		}
		if e.Close.After(day) {
			e.Close, e.Ultimate, e.Nil = shared.Date{}, 0, false
		}
		known.Episodes = append(known.Episodes, e)
	}
	return known, true
}

// Opened reports whether the claim has been opened, with a case estimate.
// Every generated claim has; one cut at a valuation date may not (see AsAt).
func (c Claim) Opened() bool { return len(c.Episodes) > 0 }

// Closed reports whether the claim's latest episode has closed.
func (c Claim) Closed() bool { return c.Opened() && !c.CloseDate().IsZero() }
