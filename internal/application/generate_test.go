package application_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/le-marais/claimsgen/internal/application"
	"github.com/le-marais/claimsgen/internal/domain/lob"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/infrastructure/config"
	"github.com/le-marais/claimsgen/internal/infrastructure/random"
)

// Section indices in the motor preset.
const (
	ownDamage          = 0
	thirdPartyProperty = 1
	thirdPartyInjury   = 2
	weather            = 3
)

func request(t *testing.T) application.GenerateRequest {
	t.Helper()
	l, err := config.MotorPersonal()
	if err != nil {
		t.Fatal(err)
	}
	return application.GenerateRequest{
		LOB:             l,
		Period:          shared.CalendarYears(1998, 3),
		InitialBookSize: 500,
	}
}

func TestGenerateDatasetLinksTheThreeDatasets(t *testing.T) {
	ds, err := application.GenerateDataset(t.Context(), random.NewSource(42), request(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(ds.Policies) == 0 || len(ds.Claims) == 0 || len(ds.Transactions) == 0 {
		t.Fatalf("empty dataset: %d policies, %d claims, %d transactions",
			len(ds.Policies), len(ds.Claims), len(ds.Transactions))
	}
	policyIDs := map[int]bool{}
	for _, p := range ds.Policies {
		policyIDs[p.ID] = true
	}
	claimIDs := map[int]bool{}
	for _, c := range ds.Claims {
		if !policyIDs[c.PolicyID] {
			t.Fatalf("claim %d references missing policy %d", c.ID, c.PolicyID)
		}
		claimIDs[c.ID] = true
	}
	for _, tx := range ds.Transactions {
		if !claimIDs[tx.ClaimID] {
			t.Fatalf("transaction %d references missing claim %d", tx.ID, tx.ClaimID)
		}
	}
}

func TestGenerateDatasetIsDeterministic(t *testing.T) {
	a, err := application.GenerateDataset(t.Context(), random.NewSource(7), request(t))
	if err != nil {
		t.Fatal(err)
	}
	b, err := application.GenerateDataset(t.Context(), random.NewSource(7), request(t))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("datasets differ between identical runs")
	}
}

func TestGenerateDatasetValidatesRequest(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*application.GenerateRequest)
		want   string
	}{
		{"period", func(r *application.GenerateRequest) { r.Period = shared.CalendarYears(1998, 0) }, "period"},
		{"book size", func(r *application.GenerateRequest) { r.InitialBookSize = 0 }, "initial book size"},
		{"lob", func(r *application.GenerateRequest) { r.LOB.Book.Spread = -1 }, "book.spread"},
		{"change outside the period", func(r *application.GenerateRequest) {
			r.LOB.ChangesOverTime = []lob.Change{{Target: "third_party_injury", Factor: 2, From: "1997-12"}}
		}, "change 1 (third_party_injury): starts 1997-12, outside the period 1998-01 to 2000-12"},
		{"policies change outside the period", func(r *application.GenerateRequest) {
			r.LOB.ChangesOverTime = []lob.Change{{Target: lob.PoliciesTarget, Factor: 2, From: "2001-01"}}
		}, "change 1 (policies): starts 2001-01, outside the period 1998-01 to 2000-12"},
	}
	for _, c := range cases {
		req := request(t)
		c.mutate(&req)
		_, err := application.GenerateDataset(t.Context(), random.NewSource(1), req)
		if err == nil {
			t.Errorf("%s: expected error, got nil", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q does not mention %q", c.name, err.Error(), c.want)
		}
	}
}

func TestGenerateDatasetStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := application.GenerateDataset(ctx, random.NewSource(42), request(t)); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestGenerateDatasetIgnoresContextOtherwise(t *testing.T) {
	// The context decides only when a run stops, never what it draws.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a, err := application.GenerateDataset(ctx, random.NewSource(7), request(t))
	if err != nil {
		t.Fatal(err)
	}
	b, err := application.GenerateDataset(t.Context(), random.NewSource(7), request(t))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("dataset depends on the context")
	}
}
