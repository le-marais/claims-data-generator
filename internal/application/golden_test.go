package application_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/le-marais/claimsgen/internal/application"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
	"github.com/le-marais/claimsgen/internal/infrastructure/config"
	csvout "github.com/le-marais/claimsgen/internal/infrastructure/csv"
	"github.com/le-marais/claimsgen/internal/infrastructure/random"
)

// wantHash pins the byte-stable CSV output for a small deterministic dataset.
// It guards against unintended changes to the generated data or its CSV
// encoding. If a change to the output is intentional, regenerate this digest
// by running the test once (it prints the actual value) and paste it back in.
const wantHash = "879e600cb1a508682b46a0fbccc9b14654348619513a6ef3439c90014adf0393"

func TestGoldenCSVBytes(t *testing.T) {
	ds, err := application.GenerateDataset(t.Context(), random.NewSource(1), request(t))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := csvout.WriteDataset(dir, ds); err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	for _, name := range []string{"policies.csv", "claims.csv", "transactions.csv"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		h.Write(b)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != wantHash {
		t.Fatalf("golden CSV hash mismatch:\n got: %s\nwant: %s", got, wantHash)
	}
}

// wantAggregateHash pins the byte-stable aggregate CSV output for the same
// small deterministic dataset. Regenerate it the same way as wantHash: run the
// test once, it prints the actual value, paste it back in. Do not update it to
// hide an unintended change.
const wantAggregateHash = "14912606a11547c58235d6152a1ef7565eb8738353f1e8de713c46c76ac843b9"

func TestGoldenAggregateCSVBytes(t *testing.T) {
	req := request(t)
	ds, err := application.GenerateDataset(t.Context(), random.NewSource(1), req)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := application.Aggregate(ds, req.Period, triangle.AccidentMonth)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := csvout.WriteAggregates(dir, ag); err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	for _, name := range []string{"triangles.csv", "exposure.csv"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		h.Write(b)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != wantAggregateHash {
		t.Fatalf("golden aggregate CSV hash mismatch:\n got: %s\nwant: %s", got, wantAggregateHash)
	}
}

// wantAnnualHash pins ag.Annual's three cumulative triangles - Paid, NetPaid
// and Incurred - plus the section comparison the realism gate scores (its
// net paid and incurred triangles and earned premium, from
// SectionComparison), for the same small deterministic dataset. It exists because
// the annual triangles are a coarsened view of the monthly grid, derived by
// Coarsen keying both axes on calendar period rather than computed directly,
// and the branch that introduced that derivation stated as an invariant that
// the annual triangles are unchanged, cell for cell, from what the prior
// direct computation produced. TestPresetsAreRealistic's P5-P95 bands
// are wide enough to absorb a real shift without failing, so this digest is
// the only thing that would catch one: the Schedule P realism bands and the
// shipped preset's calibration both depend on these cells not moving.
// Regenerate it the same way as wantHash: run the test once, it prints the
// actual value, paste it back in. Do not update it to hide an unintended
// change.
const wantAnnualHash = "444eac52403b3b4f5218528283bed361dac49cf2c3e91d80c518e03f1ec53cc5"

// wantCommercialAnnualHash pins the same cells for the commercial motor
// preset, whose calibration depends on them in the same way. Regenerate it
// the same way.
const wantCommercialAnnualHash = "f8558d5d2506744e9eaff73830dba22831d63d35bf9dda19aeaac3d80ec5246a"

func TestGoldenAnnualTriangles(t *testing.T) {
	commercial := request(t)
	l, err := config.Preset("motor-commercial")
	if err != nil {
		t.Fatal(err)
	}
	commercial.LOB, commercial.InitialBookSize = l, 150
	for _, c := range []struct {
		preset string
		req    application.GenerateRequest
		want   string
	}{
		{"motor-personal", request(t), wantAnnualHash},
		{"motor-commercial", commercial, wantCommercialAnnualHash},
	} {
		if got := annualHash(t, c.preset, c.req); got != c.want {
			t.Errorf("%s: golden annual triangle hash mismatch:\n got: %s\nwant: %s", c.preset, got, c.want)
		}
	}
}

// annualHash digests a run's annual triangles and its realism comparison.
func annualHash(t *testing.T, presetID string, req application.GenerateRequest) string {
	t.Helper()
	ds, err := application.GenerateDataset(t.Context(), random.NewSource(1), req)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := application.Aggregate(ds, req.Period, triangle.AccidentMonth)
	if err != nil {
		t.Fatal(err)
	}
	liability, err := application.SectionComparison(ds, req.Period, scoredSections(t, presetID, req.LOB))
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	for _, tri := range []triangle.Triangle{
		ag.Annual.Paid, ag.Annual.NetPaid, ag.Annual.Incurred,
		liability.Paid, liability.Incurred,
	} {
		for o, row := range tri.Cells {
			for d, v := range row {
				fmt.Fprintf(h, "%d,%d,%s\n", o, d, strconv.FormatFloat(v, 'f', 2, 64))
			}
		}
	}
	for y, ep := range liability.EarnedPremium {
		fmt.Fprintf(h, "ep,%d,%s\n", y, strconv.FormatFloat(ep, 'f', 2, 64))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// wantSurgeHash and wantBinderHash pin every CSV of the injury surge demo and
// of the property binder book, so a change to the engine cannot move either
// unnoticed. Regenerate them the same way as wantHash.
const (
	wantSurgeHash  = "755e2206a541676d4d9936af4143499655941dfc4cf3915523c3efb8a7a63846"
	wantBinderHash = "862f38569e8ce3f7c9b9f4f57256f0313fbf4a648466251722cf22bdaaa1be34"
)

func TestGoldenSurgeAndBinderBooks(t *testing.T) {
	surge, err := config.Preset("motor-injury-surge")
	if err != nil {
		t.Fatal(err)
	}
	property, err := config.LoadFile("../../data/property.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		req  application.GenerateRequest
		want string
	}{
		{"motor-injury-surge", application.GenerateRequest{LOB: surge, Period: shared.CalendarYears(1998, 10), InitialBookSize: 500}, wantSurgeHash},
		{"property binders", application.GenerateRequest{LOB: property, Period: shared.CalendarYears(1998, 3), InitialBookSize: 500}, wantBinderHash},
	} {
		if got := csvHash(t, c.req); got != c.want {
			t.Errorf("%s: golden CSV hash mismatch:\n got: %s\nwant: %s", c.name, got, c.want)
		}
	}
}

// csvHash digests a seed 1 run's CSVs with aggregates on the accident basis:
// policies, claims, transactions, triangles and exposure, in that order. A
// binder book writes further files, so every file it writes is digested in
// name order.
func csvHash(t *testing.T, req application.GenerateRequest) string {
	t.Helper()
	ds, err := application.GenerateDataset(t.Context(), random.NewSource(1), req)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := application.Aggregate(ds, req.Period, triangle.AccidentMonth)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := csvout.WriteDataset(dir, ds); err != nil {
		t.Fatal(err)
	}
	if err := csvout.WriteAggregates(dir, ag); err != nil {
		t.Fatal(err)
	}
	names := []string{"policies.csv", "claims.csv", "transactions.csv", "triangles.csv", "exposure.csv"}
	entries, err := os.ReadDir(dir) // sorted by name
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > len(names) {
		names = names[:0]
		for _, e := range entries {
			names = append(names, e.Name())
		}
	}
	h := sha256.New()
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))
}
