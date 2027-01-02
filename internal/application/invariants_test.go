package application_test

import (
	"testing"

	"github.com/le-marais/claimsgen/internal/application"
	"github.com/le-marais/claimsgen/internal/domain/lob"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/transaction"
	"github.com/le-marais/claimsgen/internal/infrastructure/random"
)

// TestDatasetInvariants sweeps every consistency rule from the spec over a
// full dataset generated with the shipped preset.
func TestDatasetInvariants(t *testing.T) {
	req := request(t)
	req.Period = shared.CalendarYears(1998, 5)
	req.InitialBookSize = 2000
	ds, err := application.GenerateDataset(t.Context(), random.NewSource(99), req)
	if err != nil {
		t.Fatal(err)
	}

	policies := map[int]struct {
		start, end shared.Date
		excess     shared.Money
		sumInsured shared.Money
	}{}
	for _, p := range ds.Policies {
		policies[p.ID] = struct {
			start, end shared.Date
			excess     shared.Money
			sumInsured shared.Money
		}{p.CoverStart, p.CoverEnd, p.Excess, p.SumInsured}
	}

	type claimInfo struct {
		report, close      shared.Date
		firstClose         shared.Date
		reopen             shared.Date
		reopened           bool
		isNil, recoverable bool
	}
	claims := map[int]claimInfo{}
	for _, c := range ds.Claims {
		pol, ok := policies[c.PolicyID]
		if !ok {
			t.Fatalf("claim %d references missing policy %d", c.ID, c.PolicyID)
		}
		if c.OccurrenceDate.Before(pol.start) || c.OccurrenceDate.After(pol.end) {
			t.Fatalf("claim %d occurrence %s outside cover %s..%s", c.ID, c.OccurrenceDate, pol.start, pol.end)
		}
		if c.ReportDate().Before(c.OccurrenceDate) {
			t.Fatalf("claim %d reported %s before occurrence %s", c.ID, c.ReportDate(), c.OccurrenceDate)
		}
		if c.CloseDate().Before(c.ReportDate()) {
			t.Fatalf("claim %d closed %s before report %s", c.ID, c.CloseDate(), c.ReportDate())
		}
		if c.InitialEstimate() <= 0 {
			t.Fatalf("claim %d initial estimate %v not positive", c.ID, c.InitialEstimate())
		}
		if len(c.Episodes) > 2 {
			t.Fatalf("claim %d has %d episodes, want at most 2", c.ID, len(c.Episodes))
		}
		for j, e := range c.Episodes {
			if e.OpeningCase <= 0 {
				t.Fatalf("claim %d episode %d opening case %v not positive", c.ID, j+1, e.OpeningCase)
			}
			if j > 0 && !e.Open.After(c.Episodes[j-1].Close) {
				t.Fatalf("claim %d episode %d opens %s, not strictly after the previous close %s", c.ID, j+1, e.Open, c.Episodes[j-1].Close)
			}
			if e.Close.Before(e.Open) || (j > 0 && !e.Close.After(e.Open)) {
				t.Fatalf("claim %d episode %d closes %s before it opens %s", c.ID, j+1, e.Close, e.Open)
			}
		}
		firstClose, reopen := c.Episodes[0].Close, shared.Date{}
		if c.Reopened() {
			reopen = c.Episodes[1].Open
		}
		claims[c.ID] = claimInfo{c.ReportDate(), c.CloseDate(), firstClose, reopen, c.Reopened(), c.Nil(), req.LOB.Claims.Sections[c.Section].Recoveries}
	}

	type state struct {
		outstanding shared.Money
		paid        shared.Money
		recovered   shared.Money
		rows        int
		first       transaction.Transaction
		last        transaction.Transaction
		lastCase    transaction.Transaction // last non-recovery row
		afterReopen bool
	}
	perClaim := map[int]*state{}
	for _, tx := range ds.Transactions {
		c, ok := claims[tx.ClaimID]
		if !ok {
			t.Fatalf("transaction %d references missing claim %d", tx.ID, tx.ClaimID)
		}
		if tx.Type.IsRecovery() {
			// Recoveries are the only post-close activity, strictly after close.
			if !c.close.Before(tx.Date) {
				t.Fatalf("recovery %d on %s not strictly after close %s", tx.ID, tx.Date, c.close)
			}
		} else if tx.Date.Before(c.report) || tx.Date.After(c.close) {
			t.Fatalf("transaction %d on %s outside claim window %s..%s", tx.ID, tx.Date, c.report, c.close)
		}
		s := perClaim[tx.ClaimID]
		if s == nil {
			s = &state{first: tx}
			perClaim[tx.ClaimID] = s
		}
		if !tx.Type.IsRecovery() && c.reopened && !s.afterReopen && tx.Date.After(c.firstClose) {
			if s.outstanding != 0 {
				t.Fatalf("claim %d outstanding at first close = %v, want 0", tx.ClaimID, s.outstanding)
			}
			if tx.Type != transaction.Estimate || tx.Amount <= 0 || tx.Date != c.reopen {
				t.Fatalf("claim %d first row after first close %+v is not a positive re-raise on the reopen date %s", tx.ClaimID, tx, c.reopen)
			}
			s.afterReopen = true
		}
		if c.isNil && tx.Type == transaction.Payment && !tx.Date.After(c.firstClose) {
			t.Fatalf("nil claim %d paid %v on %s, before its first close %s", tx.ClaimID, tx.Amount, tx.Date, c.firstClose)
		}
		if s.rows > 0 && tx.Date.Before(s.last.Date) {
			t.Fatalf("claim %d transactions out of order at transaction %d", tx.ClaimID, tx.ID)
		}
		switch tx.Type {
		case transaction.Estimate:
			s.outstanding += tx.Amount
		case transaction.Payment:
			if tx.Amount <= 0 {
				t.Fatalf("transaction %d payment amount %v not positive", tx.ID, tx.Amount)
			}
			s.paid += tx.Amount
		case transaction.Salvage, transaction.Subrogation:
			if tx.Amount <= 0 {
				t.Fatalf("transaction %d recovery amount %v not positive", tx.ID, tx.Amount)
			}
			if !c.recoverable {
				t.Fatalf("recovery %d on claim %d, whose section has no recoveries", tx.ID, tx.ClaimID)
			}
			s.recovered += tx.Amount
		default:
			t.Fatalf("transaction %d has unknown type %q", tx.ID, tx.Type)
		}
		if s.outstanding < 0 {
			t.Fatalf("claim %d outstanding case went negative at transaction %d", tx.ClaimID, tx.ID)
		}
		s.rows++
		s.last = tx
		if !tx.Type.IsRecovery() {
			s.lastCase = tx
		}
	}

	for _, c := range ds.Claims {
		s := perClaim[c.ID]
		if s == nil {
			t.Fatalf("claim %d has no transactions", c.ID)
		}
		// The claim opens on its report date, or with a business-day
		// calendar the next business day.
		if s.first.Type != transaction.Estimate || s.first.Amount != c.InitialEstimate() || s.first.Date != c.Episodes[0].Open || s.first.Date.Before(c.ReportDate()) {
			t.Fatalf("claim %d first transaction %+v is not the initial estimate on the day it opens, %v, on or after its report %v", c.ID, s.first, c.Episodes[0].Open, c.ReportDate())
		}
		if s.outstanding != 0 {
			t.Fatalf("claim %d outstanding at close = %v, want 0", c.ID, s.outstanding)
		}
		if c.Nil() && !c.Reopened() {
			if s.paid != 0 {
				t.Fatalf("nil claim %d total paid %v, want 0", c.ID, s.paid)
			}
		} else if s.paid <= 0 {
			t.Fatalf("claim %d total paid %v not positive", c.ID, s.paid)
		}
		// Every payment adds up to exactly the true cost, and no claim pays
		// beyond its cover limit, reopen included: sum insured minus excess on
		// a sum-insured section, the section's limit on a limited one.
		want := shared.Money(0)
		for _, e := range c.Episodes {
			if !e.Nil {
				want += e.Ultimate
			}
		}
		if s.paid != want {
			t.Fatalf("claim %d total paid %v, want its true cost %v", c.ID, s.paid, want)
		}
		sec := req.LOB.Claims.Sections[c.Section]
		limit := shared.Money(0) // unlimited
		switch {
		case sec.Severity.Kind == lob.SumInsuredLognormal:
			pol := policies[c.PolicyID]
			limit = pol.sumInsured - pol.excess
		case sec.Limit > 0:
			limit = shared.FromDollars(sec.Limit)
		}
		if c.CoverLimit != limit {
			t.Fatalf("claim %d in section %s has cover limit %v, want %v", c.ID, sec.Name, c.CoverLimit, limit)
		}
		if limit > 0 && s.paid > limit {
			t.Fatalf("claim %d paid %v, above its cover limit %v", c.ID, s.paid, limit)
		}
		if c.Reopened() && !s.afterReopen {
			t.Fatalf("reopened claim %d has no transactions after its first close", c.ID)
		}
		if s.recovered > 0 && s.recovered >= s.paid {
			t.Fatalf("claim %d recovered %v >= gross paid %v", c.ID, s.recovered, s.paid)
		}
		if s.lastCase.Date != c.CloseDate() {
			t.Fatalf("claim %d last case activity on %s, want close date %s", c.ID, s.lastCase.Date, c.CloseDate())
		}
	}
}
