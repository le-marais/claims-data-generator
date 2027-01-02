package application_test

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/le-marais/claimsgen/internal/application"
	"github.com/le-marais/claimsgen/internal/domain/claim"
	"github.com/le-marais/claimsgen/internal/domain/lob"
	"github.com/le-marais/claimsgen/internal/domain/policy"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/transaction"
	"github.com/le-marais/claimsgen/internal/infrastructure/config"
	"github.com/le-marais/claimsgen/internal/infrastructure/random"
)

// policiesRun generates a seed 1 run of 1998-2000 with the given changes to
// the policies written.
func policiesRun(t *testing.T, preset string, size int, changes ...lob.Change) application.Dataset {
	t.Helper()
	req := presetRequest(t, preset, size)
	req.Period = shared.CalendarYears(1998, 3)
	for _, c := range changes {
		c.Target = lob.PoliciesTarget
		req.LOB.ChangesOverTime = append(req.LOB.ChangesOverTime, c)
	}
	ds, err := application.GenerateDataset(t.Context(), random.NewSource(1), req)
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func ramp(factor float64) lob.Change {
	return lob.Change{Factor: factor, From: "1999-07", OverMonths: 6}
}

// claimLife is a claim and its ledger without the IDs that follow from the
// order claims are registered in.
type claimLife struct {
	claim  claim.Claim
	ledger []transaction.Transaction
}

// livesByPolicy groups a run's claims by policy ID, each policy's in order of
// registration. Policy IDs are cleared from the claims.
func livesByPolicy(ds application.Dataset) map[int][]claimLife {
	ledger := map[int][]transaction.Transaction{}
	for _, tx := range ds.Transactions {
		id := tx.ClaimID
		tx.ID, tx.ClaimID = 0, 0
		ledger[id] = append(ledger[id], tx)
	}
	lives := map[int][]claimLife{}
	for _, c := range ds.Claims {
		id, rows := c.PolicyID, ledger[c.ID]
		c.ID, c.PolicyID = 0, 0
		lives[id] = append(lives[id], claimLife{c, rows})
	}
	return lives
}

// addedByKey returns a run's added policies by key, and fails on two of one
// key.
func addedByKey(t *testing.T, ds application.Dataset) map[string]policy.Policy {
	t.Helper()
	added := map[string]policy.Policy{}
	for _, p := range ds.Policies {
		if p.Key == "" {
			continue
		}
		if _, dup := added[p.Key]; dup {
			t.Fatalf("two added policies have the key %s", p.Key)
		}
		added[p.Key] = p
	}
	return added
}

// fleetsStarting counts the fleets whose cover starts in the year; without a
// fleet book they are the policies.
func fleetsStarting(ds application.Dataset, year int) int {
	fleets := map[int]bool{}
	for _, p := range ds.Policies {
		if p.CoverStart.Year() == year {
			fleets[p.FleetID] = true
		}
	}
	return len(fleets)
}

var policiesBooks = []struct {
	name, preset string
	size         int
}{
	{"personal", "motor-personal", 600},
	{"fleets", "motor-commercial", 300},
}

func TestRaisingPoliciesLeavesTheUsualBookAlone(t *testing.T) {
	for _, b := range policiesBooks {
		t.Run(b.name, func(t *testing.T) {
			usual := policiesRun(t, b.preset, b.size)
			usualLives := livesByPolicy(usual)
			lower, higher := policiesRun(t, b.preset, b.size, ramp(1.5)), policiesRun(t, b.preset, b.size, ramp(2))

			for name, ds := range map[string]application.Dataset{"x 1.5": lower, "x 2.0": higher} {
				n := len(usual.Policies)
				if len(ds.Policies) <= n || !reflect.DeepEqual(ds.Policies[:n], usual.Policies) {
					t.Fatalf("%s: the first %d of %d policies are not the usual ones", name, n, len(ds.Policies))
				}
				lives := livesByPolicy(ds)
				withClaims := 0
				for i, p := range ds.Policies {
					if p.ID != i+1 {
						t.Fatalf("%s: policy %d has ID %d", name, i+1, p.ID)
					}
					if added := i >= n; added != (p.Key != "") {
						t.Fatalf("%s: policy %d of %d usual ones has key %q", name, p.ID, n, p.Key)
					} else if added {
						if p.FleetID <= usual.Policies[n-1].FleetID {
							t.Fatalf("%s: added policy %d is on the usual fleet %d", name, p.ID, p.FleetID)
						}
						if len(lives[p.ID]) > 0 {
							withClaims++
						}
					} else if !reflect.DeepEqual(lives[p.ID], usualLives[p.ID]) {
						t.Fatalf("%s: the claims of usual policy %d moved:\n got %+v\nwant %+v", name, p.ID, lives[p.ID], usualLives[p.ID])
					}
				}
				if withClaims == 0 {
					t.Errorf("%s: no added policy has a claim", name)
				}
			}

			lowerAdded, higherAdded := addedByKey(t, lower), addedByKey(t, higher)
			lowerLives, higherLives := livesByPolicy(lower), livesByPolicy(higher)
			if len(lowerAdded) >= len(higherAdded) {
				t.Errorf("x 1.5 adds %d policies, x 2.0 adds %d", len(lowerAdded), len(higherAdded))
			}
			for key, p := range lowerAdded {
				q, ok := higherAdded[key]
				if !ok {
					t.Fatalf("x 2.0 has no added policy %s", key)
				}
				if a, b := lowerLives[p.ID], higherLives[q.ID]; !reflect.DeepEqual(a, b) {
					t.Fatalf("the claims of %s moved:\n got %+v\nwant %+v", key, b, a)
				}
				p.ID, p.FleetID, q.ID, q.FleetID = 0, 0, 0, 0
				if !reflect.DeepEqual(p, q) {
					t.Fatalf("added policy %s moved:\n got %+v\nwant %+v", key, q, p)
				}
			}
		})
	}
}

func TestLoweringPoliciesKeepsTheRestAsTheyWere(t *testing.T) {
	for _, b := range policiesBooks {
		t.Run(b.name, func(t *testing.T) {
			usual := policiesRun(t, b.preset, b.size)
			thinned := policiesRun(t, b.preset, b.size, ramp(0.5))
			vehicles := map[int]int{}
			byID := map[int]policy.Policy{}
			for _, p := range usual.Policies {
				vehicles[p.FleetID]++
				byID[p.ID] = p
			}
			usualLives, lives := livesByPolicy(usual), livesByPolicy(thinned)
			kept := map[int]int{}
			for _, p := range thinned.Policies {
				kept[p.FleetID]++
				if !reflect.DeepEqual(p, byID[p.ID]) {
					t.Fatalf("policy %d = %+v, want %+v", p.ID, p, byID[p.ID])
				}
				if !reflect.DeepEqual(lives[p.ID], usualLives[p.ID]) {
					t.Fatalf("the claims of policy %d moved", p.ID)
				}
			}
			for fleet, n := range kept {
				if n != vehicles[fleet] {
					t.Errorf("fleet %d keeps %d of its %d vehicles", fleet, n, vehicles[fleet])
				}
			}
			for _, p := range usual.Policies {
				if p.CoverStart.Before(shared.NewDate(1999, 7, 1)) && kept[p.FleetID] == 0 {
					t.Errorf("policy %d, starting %s, was dropped before the change", p.ID, p.CoverStart)
				}
			}
			if len(kept) == len(vehicles) {
				t.Error("no fleet was dropped")
			}
		})
	}
}

// A ramp from below 1.0 to above it drops usual policies and adds new ones in
// one year, and the usual policies kept are as they were.
func TestPoliciesRampAcrossOneDropsAndAdds(t *testing.T) {
	half := lob.Change{Factor: 0.5, From: "1999-01"}
	// From 0.5 on 30 June to 1.5 on 31 December, passing 1.0 about 1 October.
	across := lob.Change{Factor: 1.5, From: "1999-07", OverMonths: 6}
	crossing := shared.NewDate(1999, 10, 1)
	for _, b := range policiesBooks {
		t.Run(b.name, func(t *testing.T) {
			usual := policiesRun(t, b.preset, b.size)
			changed := policiesRun(t, b.preset, b.size, half, across)
			byID := map[int]policy.Policy{}
			for _, p := range usual.Policies {
				byID[p.ID] = p
			}
			usualLives, lives := livesByPolicy(usual), livesByPolicy(changed)
			kept := map[int]bool{}
			added := 0
			for _, p := range changed.Policies {
				if p.Key != "" {
					if p.CoverStart.Year() == 1999 {
						added++
						if p.CoverStart.Before(crossing.AddDays(-1)) {
							t.Fatalf("added policy %s starts %s, when the level is below 1.0", p.Key, p.CoverStart)
						}
					}
					continue
				}
				kept[p.ID] = true
				if !reflect.DeepEqual(p, byID[p.ID]) {
					t.Fatalf("policy %d = %+v, want %+v", p.ID, p, byID[p.ID])
				}
				if !reflect.DeepEqual(lives[p.ID], usualLives[p.ID]) {
					t.Fatalf("the claims of policy %d moved", p.ID)
				}
			}
			dropped := 0
			for _, p := range usual.Policies {
				if kept[p.ID] || p.CoverStart.Year() != 1999 {
					continue
				}
				dropped++
				if p.CoverStart.After(crossing.AddDays(1)) {
					t.Fatalf("policy %d, starting %s, was dropped when the level is above 1.0", p.ID, p.CoverStart)
				}
			}
			if dropped == 0 || added == 0 {
				t.Errorf("1999 drops %d usual policies and adds %d, want both", dropped, added)
			}
		})
	}
}

func TestPoliciesStepSetsTheYearsCount(t *testing.T) {
	step := func(factor float64) lob.Change { return lob.Change{Factor: factor, From: "2000-01"} }
	for _, b := range []struct {
		name, preset string
		size         int
	}{
		{"personal", "motor-personal", 2200},
		{"fleets", "motor-commercial", 2200},
	} {
		t.Run(b.name, func(t *testing.T) {
			usual := fleetsStarting(policiesRun(t, b.preset, b.size), 2000)
			if usual < 2000 {
				t.Fatalf("the usual run writes %d in 2000, want at least 2000", usual)
			}
			for _, c := range []struct{ factor, low, high float64 }{
				{1.5, 1.5*float64(usual) - 1, 1.5*float64(usual) + 1},
				{0.5, 0.45 * float64(usual), 0.55 * float64(usual)},
				{0, 0, 0},
			} {
				got := float64(fleetsStarting(policiesRun(t, b.preset, b.size, step(c.factor)), 2000))
				if got < c.low || got > c.high {
					t.Errorf("x %v writes %v in 2000, want %v to %v; the usual run writes %d", c.factor, got, c.low, c.high, usual)
				}
			}
		})
	}
}

func TestProjectedSizeCountsTheChange(t *testing.T) {
	for _, b := range []struct {
		name, preset string
		size         int
		noNoise      bool
	}{
		{"personal", "motor-personal", 600, false},
		// The projection leaves the noise on each year's size at its mean,
		// and seed 1 draws the commercial book 7% above it.
		{"fleets", "motor-commercial", 2200, true},
	} {
		t.Run(b.name, func(t *testing.T) {
			req := presetRequest(t, b.preset, b.size)
			req.Period = shared.CalendarYears(1998, 3)
			if b.noNoise {
				req.LOB.Book.SizeVolatility = 0
			}
			change := ramp(2)
			change.Target = lob.PoliciesTarget
			req.LOB.ChangesOverTime = []lob.Change{change}
			schedules, err := req.LOB.Schedules(req.Period)
			if err != nil {
				t.Fatal(err)
			}
			ds, err := application.GenerateDataset(t.Context(), random.NewSource(1), req)
			if err != nil {
				t.Fatal(err)
			}
			got := policy.ProjectedSize(req.LOB.Book, 1998, 3, b.size, schedules.Policies)
			if written := len(ds.Policies); math.Abs(got/float64(written)-1) > 0.05 {
				t.Errorf("ProjectedSize = %v, want within 5%% of the %d written", got, written)
			}
		})
	}
}

// A level back at 1 writes the usual policies and no others, and IDs of added
// policies follow the last usual one even when that one is dropped.
func TestPoliciesChangesInARow(t *testing.T) {
	usual := policiesRun(t, "motor-personal", 600)
	startingIn := func(ds application.Dataset, year int) []policy.Policy {
		var out []policy.Policy
		for _, p := range ds.Policies {
			if p.CoverStart.Year() == year {
				out = append(out, p)
			}
		}
		return out
	}
	back := policiesRun(t, "motor-personal", 600,
		lob.Change{Factor: 2, From: "1999-01"}, lob.Change{Factor: 1, From: "2000-01"})
	if !reflect.DeepEqual(startingIn(back, 2000), startingIn(usual, 2000)) {
		t.Error("2000 differs from the usual run after a change back to 1.0")
	}
	stopped := policiesRun(t, "motor-personal", 600,
		lob.Change{Factor: 2, From: "1999-01"}, lob.Change{Factor: 0, From: "2000-01"})
	if n := len(startingIn(stopped, 2000)); n != 0 {
		t.Errorf("x 0 writes %d policies in 2000", n)
	}
	next := len(usual.Policies)
	for _, p := range stopped.Policies {
		if p.Key == "" {
			continue
		}
		if next++; p.ID != next || p.FleetID != next {
			t.Fatalf("added policy %s has ID %d and fleet %d, want %d", p.Key, p.ID, p.FleetID, next)
		}
	}
	if next == len(usual.Policies) {
		t.Error("x 2 added no policy")
	}
}

func TestPoliciesChangeOfOneIsNoChange(t *testing.T) {
	if !reflect.DeepEqual(policiesRun(t, "motor-personal", 300, ramp(1)), policiesRun(t, "motor-personal", 300)) {
		t.Error("x 1.0 differs from no change")
	}
	if !reflect.DeepEqual(policiesRun(t, "motor-commercial", 300, ramp(1.5)), policiesRun(t, "motor-commercial", 300, ramp(1.5))) {
		t.Error("two runs of one change differ")
	}
}

func TestBinderBookRejectsAPoliciesChange(t *testing.T) {
	l, err := config.LoadFile("../../data/property.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l.ChangesOverTime = []lob.Change{{Target: lob.PoliciesTarget, Factor: 1.5, From: "1999-07"}}
	_, err = application.GenerateDataset(t.Context(), random.NewSource(1), application.GenerateRequest{
		LOB: l, Period: shared.CalendarYears(1998, 3), InitialBookSize: 100,
	})
	want := "change 1 (policies): not supported for a book with annual binders"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q", err, want)
	}
}
