package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/le-marais/claimsgen/internal/infrastructure/config"
	"github.com/le-marais/claimsgen/internal/infrastructure/web"
)

func TestGenerateWritesDataset(t *testing.T) {
	out := filepath.Join(t.TempDir(), "output")
	var stdout, stderr bytes.Buffer
	code := run([]string{"generate", "--out", out, "--from", "1998-01", "--to", "1999-12", "--initial-book-size", "100", "--seed", "7"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr: %s", code, stderr.String())
	}
	for _, name := range []string{"policies.csv", "claims.csv", "transactions.csv"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	if !strings.Contains(stdout.String(), "policies") {
		t.Errorf("stdout %q should summarize the run", stdout.String())
	}
}

func TestGenerateSameSeedSameBytes(t *testing.T) {
	outA := filepath.Join(t.TempDir(), "a")
	outB := filepath.Join(t.TempDir(), "b")
	var buf bytes.Buffer
	if code := run([]string{"generate", "--out", outA, "--from", "1998-01", "--to", "1999-12", "--initial-book-size", "100", "--seed", "9"}, &buf, &buf); code != 0 {
		t.Fatalf("first run failed: %s", buf.String())
	}
	if code := run([]string{"generate", "--out", outB, "--from", "1998-01", "--to", "1999-12", "--initial-book-size", "100", "--seed", "9"}, &buf, &buf); code != 0 {
		t.Fatalf("second run failed: %s", buf.String())
	}
	for _, name := range []string{"policies.csv", "claims.csv", "transactions.csv", "triangles.csv", "exposure.csv"} {
		a, _ := os.ReadFile(filepath.Join(outA, name))
		b, _ := os.ReadFile(filepath.Join(outB, name))
		if !bytes.Equal(a, b) {
			t.Errorf("%s differs across identical seeds", name)
		}
	}
}

func TestGenerateWritesTrianglesAndExposure(t *testing.T) {
	out := filepath.Join(t.TempDir(), "output")
	var stdout, stderr bytes.Buffer
	code := run([]string{"generate", "--out", out, "--from", "1998-01", "--to", "1999-12", "--initial-book-size", "100", "--seed", "7"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr: %s", code, stderr.String())
	}
	for _, name := range []string{"policies.csv", "claims.csv", "transactions.csv", "triangles.csv", "exposure.csv"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	if !strings.Contains(stdout.String(), "triangle rows") {
		t.Errorf("stdout %q should report the triangle row count", stdout.String())
	}
	if !strings.Contains(stdout.String(), "exposure rows") {
		t.Errorf("stdout %q should report the exposure row count", stdout.String())
	}
}

func TestGenerateAcceptsBothOriginBases(t *testing.T) {
	for _, basis := range []string{"accident", "underwriting"} {
		out := filepath.Join(t.TempDir(), "output")
		var stdout, stderr bytes.Buffer
		code := run([]string{"generate", "--out", out, "--from", "1998-01", "--to", "1999-12", "--initial-book-size", "100",
			"--seed", "7", "--origin-basis", basis}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("basis %q: exit code = %d, stderr: %s", basis, code, stderr.String())
		}
		if _, err := os.Stat(filepath.Join(out, "triangles.csv")); err != nil {
			t.Errorf("basis %q: missing triangles.csv: %v", basis, err)
		}
	}
}

func TestGenerateOriginBasesDifferInTheOutput(t *testing.T) {
	read := func(t *testing.T, basis string) []byte {
		t.Helper()
		out := filepath.Join(t.TempDir(), "output")
		var buf bytes.Buffer
		if code := run([]string{"generate", "--out", out, "--from", "1998-01", "--to", "1999-12", "--initial-book-size", "100",
			"--seed", "7", "--origin-basis", basis}, &buf, &buf); code != 0 {
			t.Fatalf("basis %q failed: %s", basis, buf.String())
		}
		b, err := os.ReadFile(filepath.Join(out, "triangles.csv"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if bytes.Equal(read(t, "accident"), read(t, "underwriting")) {
		t.Error("the two origin bases produced identical triangles.csv; the flag is not wired through")
	}
}

func TestGenerateRejectsAnUnknownOriginBasis(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"generate", "--out", filepath.Join(t.TempDir(), "o"), "--origin-basis", "policy"}, &stdout, &stderr)
	if code == 0 {
		t.Fatal("expected nonzero exit for an unknown origin basis")
	}
	if !strings.Contains(stderr.String(), "origin basis") {
		t.Errorf("stderr %q should name the origin basis problem", stderr.String())
	}
}

func TestGenerateBadConfigFails(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"generate", "--config", "/does/not/exist.yaml"}, &stdout, &stderr)
	if code == 0 {
		t.Fatal("expected nonzero exit for missing config")
	}
	if !strings.Contains(stderr.String(), "config") {
		t.Errorf("stderr %q should mention the config problem", stderr.String())
	}
}

func TestGenerateInvalidConfigNamesField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yaml")
	content, err := os.ReadFile(filepath.Join("..", "..", "internal", "infrastructure", "config", "motor-personal.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(string(content), "spread: 0.4", "spread: -1", 1)
	if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"generate", "--config", path}, &stdout, &stderr); code == 0 {
		t.Fatal("expected nonzero exit for invalid config")
	}
	if !strings.Contains(stderr.String(), "book.spread") {
		t.Errorf("stderr %q should name book.spread", stderr.String())
	}
}

// --preset motor-personal is the default, byte for byte.
func TestGeneratePresetMatchesTheDefault(t *testing.T) {
	outA := filepath.Join(t.TempDir(), "a")
	outB := filepath.Join(t.TempDir(), "b")
	var buf bytes.Buffer
	if code := run([]string{"generate", "--out", outA, "--from", "1998-01", "--to", "1999-12", "--initial-book-size", "100"}, &buf, &buf); code != 0 {
		t.Fatalf("default run failed: %s", buf.String())
	}
	if code := run([]string{"generate", "--out", outB, "--from", "1998-01", "--to", "1999-12", "--initial-book-size", "100", "--preset", "motor-personal"}, &buf, &buf); code != 0 {
		t.Fatalf("preset run failed: %s", buf.String())
	}
	for _, name := range []string{"policies.csv", "claims.csv", "transactions.csv", "triangles.csv", "exposure.csv"} {
		a, _ := os.ReadFile(filepath.Join(outA, name))
		b, _ := os.ReadFile(filepath.Join(outB, name))
		if !bytes.Equal(a, b) {
			t.Errorf("%s differs between the default and --preset motor-personal", name)
		}
	}
}

// The commercial preset writes a fleet book: some vehicles share a fleet.
func TestGenerateCommercialPresetWritesFleets(t *testing.T) {
	out := filepath.Join(t.TempDir(), "output")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"generate", "--out", out, "--from", "1998-01", "--to", "1999-12", "--initial-book-size", "50", "--preset", "motor-commercial"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, stderr: %s", code, stderr.String())
	}
	if !strings.HasPrefix(stdout.String(), "motor-commercial:") {
		t.Errorf("stdout %q should name the preset", stdout.String())
	}
	policies, err := os.ReadFile(filepath.Join(out, "policies.csv"))
	if err != nil {
		t.Fatal(err)
	}
	fleets := map[string]int{}
	for _, row := range strings.Split(strings.TrimSpace(string(policies)), "\n")[1:] {
		fleets[strings.Split(row, ",")[1]]++
	}
	shared := 0
	for _, n := range fleets {
		if n > 1 {
			shared++
		}
	}
	if shared == 0 {
		t.Fatalf("no fleet_id is shared by two policies among %d fleets", len(fleets))
	}
}

func TestGenerateRejectsPresetWithConfig(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("..", "..", "internal", "infrastructure", "config", "motor-personal.yaml")
	if code := run([]string{"generate", "--preset", "motor-personal", "--config", path}, &stdout, &stderr); code == 0 {
		t.Fatal("expected nonzero exit for --preset with --config")
	}
	if !strings.Contains(stderr.String(), "--preset") || !strings.Contains(stderr.String(), "--config") {
		t.Errorf("stderr %q should name both flags", stderr.String())
	}
}

func TestGenerateRejectsAnUnknownPreset(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"generate", "--preset", "marine-cargo"}, &stdout, &stderr); code == 0 {
		t.Fatal("expected nonzero exit for an unknown preset")
	}
	if !strings.Contains(stderr.String(), "marine-cargo") {
		t.Errorf("stderr %q should name the preset", stderr.String())
	}
}

func TestCheckComparesAConfigWithAReference(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := []string{"check", "--config", filepath.Join("..", "..", "internal", "infrastructure", "config", "motor-personal.yaml"),
		"--reference", "private_passenger_auto", "--sections", "third_party_property, third_party_injury",
		"--from", "1998-01", "--to", "1999-12", "--initial-book-size", "300"}
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, stderr: %s", code, stderr.String())
	}
	for _, want := range []string{"45 companies", "sections compared: third_party_property, third_party_injury", "of the run's gross paid", "metrics inside", "ultimate loss ratio"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout should mention %q:\n%s", want, stdout.String())
		}
	}
}

func TestCheckRejectsABadChoice(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"no reference":    {[]string{"--sections", "third_party_injury"}, "private_passenger_auto"},
		"no sections":     {[]string{"--reference", "commercial_auto"}, "at least one"},
		"unknown section": {[]string{"--reference", "commercial_auto", "--sections", "hull"}, "hull"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"check"}, c.args...), &stdout, &stderr); code != 2 {
			t.Errorf("%s: exit code = %d, want 2", name, code)
		}
		if !strings.Contains(stderr.String(), c.want) {
			t.Errorf("%s: stderr %q should mention %q", name, stderr.String(), c.want)
		}
	}
}

// A valuation date writes the same five files, with only what was known then.
func TestGenerateAtAValuationDate(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr bytes.Buffer
	args := []string{"generate", "--out", dir, "--from", "1998-01", "--to", "2000-12", "--initial-book-size", "500", "--seed", "7",
		"--valuation-date", "1999-12-31", "--section-detail", "--episodes"}
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "as at 1999-12-31") {
		t.Errorf("stdout %q should give the valuation date", stdout.String())
	}
	claims := readCSV(t, filepath.Join(dir, "claims.csv"))
	if got := strings.Join(claims[0], ","); got != "claim_id,policy_id,occurrence_date,report_date,close_date,initial_estimate,status,paid,recovered,outstanding" {
		t.Fatalf("claims.csv header = %s", got)
	}
	statuses := map[string]int{}
	for _, row := range claims[1:] {
		statuses[row[6]]++
		if (row[4] == "") != (row[6] == "OPEN") || row[3] > "1999-12-31" || row[4] > "1999-12-31" {
			t.Fatalf("claim %v: want a blank close date exactly when open, and no later dates", row)
		}
	}
	if statuses["OPEN"] == 0 || statuses["CLOSED"] == 0 || len(statuses) != 2 {
		t.Errorf("statuses = %v, want OPEN and CLOSED", statuses)
	}
	if got := len(readCSV(t, filepath.Join(dir, "claim_sections.csv"))); got != len(claims) {
		t.Errorf("claim_sections.csv has %d rows, want %d", got, len(claims))
	}
	openEpisodes := 0
	for _, row := range readCSV(t, filepath.Join(dir, "claim_episodes.csv"))[1:] {
		if row[3] == "" {
			openEpisodes++
		}
	}
	if openEpisodes == 0 || openEpisodes > statuses["OPEN"] {
		t.Errorf("%d open episodes for %d open claims", openEpisodes, statuses["OPEN"])
	}
	// 24 observed months: 24 + 23 + ... + 1 cells.
	if got := len(readCSV(t, filepath.Join(dir, "triangles.csv"))) - 1; got != 300 {
		t.Errorf("triangles.csv has %d cells, want 300", got)
	}
	if got := len(readCSV(t, filepath.Join(dir, "exposure.csv"))) - 1; got != 24 {
		t.Errorf("exposure.csv has %d months, want 24", got)
	}
}

func TestGenerateRejectsABadValuationDate(t *testing.T) {
	for date, want := range map[string]string{
		"2017":       "YYYY-MM-DD",
		"2017-12-30": "2017-12-31",
		"2016-12-31": "first month",
	} {
		out := filepath.Join(t.TempDir(), "output")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"generate", "--out", out, "--valuation-date", date}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), want) {
			t.Errorf("%s: exit code = %d, stderr %q; want 2 mentioning %q", date, code, stderr.String(), want)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: a rejected run wrote files", date)
		}
	}
}

var allFiles = []string{"policies.csv", "claims.csv", "transactions.csv", "triangles.csv", "exposure.csv"}

// The default period is January 2017 to December 2026, byte for byte.
func TestGenerateDefaultPeriod(t *testing.T) {
	plain := filepath.Join(t.TempDir(), "plain")
	named := filepath.Join(t.TempDir(), "named")
	var buf bytes.Buffer
	if code := run([]string{"generate", "--out", plain, "--initial-book-size", "100"}, &buf, &buf); code != 0 {
		t.Fatalf("default run failed: %s", buf.String())
	}
	if code := run([]string{"generate", "--out", named, "--initial-book-size", "100", "--from", "2017-01", "--to", "2026-12"}, &buf, &buf); code != 0 {
		t.Fatalf("named run failed: %s", buf.String())
	}
	for _, name := range allFiles {
		a, _ := os.ReadFile(filepath.Join(plain, name))
		b, _ := os.ReadFile(filepath.Join(named, name))
		if len(a) == 0 || !bytes.Equal(a, b) {
			t.Errorf("%s is empty or differs between the default and --from 2017-01 --to 2026-12", name)
		}
	}
}

func TestRejectsABadPeriod(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"ends before it starts": {[]string{"--from", "2017-02", "--to", "2017-01"}, "period: ends 2017-01"},
		"year alone":            {[]string{"--from", "2017"}, "flag -from"},
		"month thirteen":        {[]string{"--to", "2017-13"}, "flag -to"},
		"empty from":            {[]string{"--from", ""}, "flag -from"},
		"empty to":              {[]string{"--to="}, "flag -to"},
		"month zero of year":    {[]string{"--from", "0000-01"}, "period: needs"},
		"old start year flag":   {[]string{"--start-year", "2017"}, "start-year"},
		"old years flag":        {[]string{"--years", "2"}, "years"},
	} {
		for _, command := range [][]string{
			{"generate", "--out", filepath.Join(t.TempDir(), "output")},
			{"check", "--reference", "commercial_auto", "--sections", "third_party_injury"},
		} {
			t.Run(command[0]+" "+name, func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				code := run(append(slices.Clone(command), c.args...), &stdout, &stderr)
				if code != 2 || !strings.Contains(stderr.String(), c.want) {
					t.Errorf("exit code = %d, stderr %q; want 2 mentioning %q", code, stderr.String(), c.want)
				}
				if command[0] == "generate" {
					if _, err := os.Stat(command[2]); err == nil {
						t.Error("a rejected run wrote files")
					}
				}
			})
		}
	}
}

// The check compares whole calendar years, says which part years it left out,
// and is refused before the run when the period has no whole year.
func TestCheckOnAPeriodWithPartYears(t *testing.T) {
	args := []string{"check", "--reference", "private_passenger_auto", "--sections", "third_party_injury",
		"--initial-book-size", "300"}
	var stdout, stderr bytes.Buffer
	if code := run(append(slices.Clone(args), "--from", "1998-07", "--to", "2000-09"), &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, stderr: %s", code, stderr.String())
	}
	if want := "part years left out: 1998 (Jul-Dec), 2000 (Jan-Sep)"; !strings.Contains(stdout.String(), want) {
		t.Errorf("stdout should say %q:\n%s", want, stdout.String())
	}
	stdout.Reset()
	if code := run(append(slices.Clone(args), "--from", "1998-07", "--to", "1999-06"), &stdout, &stderr); code != 2 {
		t.Errorf("no whole year: exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "whole calendar year") {
		t.Errorf("stderr %q should ask for a whole calendar year", stderr.String())
	}
}

// The browser's download at a month end is the CLI's --valuation-date, byte for
// byte.
func TestDownloadAtAMonthEndMatchesTheCLI(t *testing.T) {
	out := filepath.Join(t.TempDir(), "output")
	var buf bytes.Buffer
	if code := run([]string{"generate", "--out", out, "--initial-book-size", "100", "--seed", "7",
		"--valuation-date", "2026-09-30"}, &buf, &buf); code != 0 {
		t.Fatalf("CLI run failed: %s", buf.String())
	}
	params, err := config.PresetParams("motor-personal")
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"seed": "7", "from": "2017-01", "to": "2026-12", "initial_book_size": 100,
		"params": params, "valuation_date": "2026-09-30",
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/download", bytes.NewReader(body))
	req.Host = "127.0.0.1"
	rec := httptest.NewRecorder()
	web.NewServer().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join(out, f.Name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs between the download and the CLI", f.Name)
		}
	}
	if !slices.Equal(names, allFiles) {
		t.Errorf("files = %v, want %v", names, allFiles)
	}
}

func TestUnknownCommandFails(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"frobnicate"}, &stdout, &stderr); code == 0 {
		t.Fatal("expected nonzero exit for unknown command")
	}
	if !strings.Contains(stderr.String(), "usage") {
		t.Errorf("stderr %q should include usage", stderr.String())
	}
}

func TestNoCommandFails(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code == 0 {
		t.Fatal("expected nonzero exit when no command given")
	}
}

func TestUIRejectsBadFlags(t *testing.T) {
	var stdout, stderr strings.Builder
	if code := run([]string{"ui", "--bogus"}, &stdout, &stderr); code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
}

func TestUnknownSubcommandPrintsUsage(t *testing.T) {
	var stdout, stderr strings.Builder
	if code := run([]string{"frobnicate"}, &stdout, &stderr); code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "usage") {
		t.Fatalf("stderr = %q, want usage text", stderr.String())
	}
}

// sectionDetailArgs is a small, fast run; extra flags are appended.
func sectionDetailArgs(out string, extra ...string) []string {
	args := []string{"generate", "--out", out, "--from", "1998-01", "--to", "1999-12", "--initial-book-size", "100", "--seed", "7"}
	return append(args, extra...)
}

func readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		rows = append(rows, strings.Split(line, ","))
	}
	return rows
}

func TestGenerateWithoutSectionDetailWritesExactlyFiveFiles(t *testing.T) {
	out := filepath.Join(t.TempDir(), "output")
	var buf bytes.Buffer
	if code := run(sectionDetailArgs(out), &buf, &buf); code != 0 {
		t.Fatalf("exit code = %d: %s", code, buf.String())
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	want := []string{"claims.csv", "exposure.csv", "policies.csv", "transactions.csv", "triangles.csv"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("files = %v, want %v", got, want)
	}
}

func TestGenerateSectionDetailLeavesTheFiveFilesUnchanged(t *testing.T) {
	plain := filepath.Join(t.TempDir(), "plain")
	detail := filepath.Join(t.TempDir(), "detail")
	var buf bytes.Buffer
	if code := run(sectionDetailArgs(plain), &buf, &buf); code != 0 {
		t.Fatalf("plain run failed: %s", buf.String())
	}
	if code := run(sectionDetailArgs(detail, "--section-detail"), &buf, &buf); code != 0 {
		t.Fatalf("detail run failed: %s", buf.String())
	}
	for _, name := range []string{"policies.csv", "claims.csv", "transactions.csv", "triangles.csv", "exposure.csv"} {
		a, _ := os.ReadFile(filepath.Join(plain, name))
		b, _ := os.ReadFile(filepath.Join(detail, name))
		if !bytes.Equal(a, b) {
			t.Errorf("%s changed when --section-detail was set", name)
		}
	}
}

func TestGenerateSectionDetailClaimSectionsMatchClaims(t *testing.T) {
	known := map[string]bool{"own_damage": true, "third_party_property": true, "third_party_injury": true, "weather": true}
	out := filepath.Join(t.TempDir(), "output")
	var buf bytes.Buffer
	if code := run(sectionDetailArgs(out, "--section-detail"), &buf, &buf); code != 0 {
		t.Fatalf("exit code = %d: %s", code, buf.String())
	}
	claims := readCSV(t, filepath.Join(out, "claims.csv"))
	sections := readCSV(t, filepath.Join(out, "claim_sections.csv"))
	if strings.Join(sections[0], ",") != "claim_id,section" {
		t.Errorf("header = %v", sections[0])
	}
	if len(sections) != len(claims) {
		t.Fatalf("claim_sections.csv has %d rows, claims.csv has %d", len(sections), len(claims))
	}
	for i := 1; i < len(claims); i++ {
		if sections[i][0] != claims[i][0] {
			t.Fatalf("row %d: claim id %s, want %s", i, sections[i][0], claims[i][0])
		}
		if !known[sections[i][1]] {
			t.Fatalf("row %d: unknown section %q", i, sections[i][1])
		}
	}
}

func TestGenerateSectionDetailExposureSectionsSumToExposure(t *testing.T) {
	for _, basis := range []string{"accident", "underwriting"} {
		t.Run(basis, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "output")
			var buf bytes.Buffer
			if code := run(sectionDetailArgs(out, "--section-detail", "--origin-basis", basis), &buf, &buf); code != 0 {
				t.Fatalf("exit code = %d: %s", code, buf.String())
			}
			exposure := readCSV(t, filepath.Join(out, "exposure.csv"))
			detail := readCSV(t, filepath.Join(out, "exposure_sections.csv"))
			if strings.Join(detail[0], ",") != "origin_month,section,premium" {
				t.Errorf("header = %v", detail[0])
			}
			const sections = 4
			if got, want := len(detail)-1, (len(exposure)-1)*sections; got != want {
				t.Fatalf("exposure_sections.csv has %d rows, want %d", got, want)
			}
			wantOrder := []string{"own_damage", "third_party_property", "third_party_injury", "weather"}
			for m := 1; m < len(exposure); m++ {
				total := 0.0
				for s := 0; s < sections; s++ {
					row := detail[(m-1)*sections+s+1]
					if row[0] != exposure[m][0] {
						t.Fatalf("row for month %s section %d has origin_month %s", exposure[m][0], s, row[0])
					}
					if row[1] != wantOrder[s] {
						t.Fatalf("month %s: section %d is %q, want %q", row[0], s, row[1], wantOrder[s])
					}
					p, err := strconv.ParseFloat(row[2], 64)
					if err != nil {
						t.Fatal(err)
					}
					total += p
				}
				premium, _ := strconv.ParseFloat(exposure[m][1], 64)
				policies, _ := strconv.Atoi(exposure[m][3])
				// A policy's sections are rounded to the cent separately from its
				// premium (up to a cent apart, pro-rated by the days earned in the
				// month), then each printed figure is rounded again.
				tol := 0.01*float64(policies) + 0.01*sections
				if math.Abs(total-premium) > tol {
					t.Errorf("month %s: section premiums sum to %.2f, exposure premium %.2f (tolerance %.2f)", exposure[m][0], total, premium, tol)
				}
			}
		})
	}
}

func TestGenerateSectionDetailSameSeedSameBytes(t *testing.T) {
	outA := filepath.Join(t.TempDir(), "a")
	outB := filepath.Join(t.TempDir(), "b")
	var buf bytes.Buffer
	for _, out := range []string{outA, outB} {
		if code := run(sectionDetailArgs(out, "--section-detail"), &buf, &buf); code != 0 {
			t.Fatalf("run failed: %s", buf.String())
		}
	}
	for _, name := range []string{"claim_sections.csv", "exposure_sections.csv"} {
		a, _ := os.ReadFile(filepath.Join(outA, name))
		b, _ := os.ReadFile(filepath.Join(outB, name))
		if len(a) == 0 || !bytes.Equal(a, b) {
			t.Errorf("%s is empty or differs across identical seeds", name)
		}
	}
}
