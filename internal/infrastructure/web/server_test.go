package web_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/le-marais/claimsgen/internal/application"
	"github.com/le-marais/claimsgen/internal/domain/reserving"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
	"github.com/le-marais/claimsgen/internal/infrastructure/config"
	csvout "github.com/le-marais/claimsgen/internal/infrastructure/csv"
	"github.com/le-marais/claimsgen/internal/infrastructure/random"
	"github.com/le-marais/claimsgen/internal/infrastructure/web"
)

func newTestServer(t *testing.T) *web.Server {
	t.Helper()
	return web.NewServer()
}

func do(t *testing.T, srv http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, reader)
	req.Host = "127.0.0.1" // httptest.NewRequest defaults to "example.com"; tests exercise a local client
	srv.ServeHTTP(rec, req)
	return rec
}

func TestLOBList(t *testing.T) {
	rec := do(t, newTestServer(t), "GET", "/api/lobs", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var lobs []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &lobs); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}{{"motor-personal", "Personal motor (illustrative, US)"}, {"motor-commercial", "Commercial motor fleet (illustrative, US)"}, {"motor-injury-surge", "Injury surge demo"}}
	if !reflect.DeepEqual(lobs, want) {
		t.Fatalf("lobs = %+v, want %+v", lobs, want)
	}
}

func TestPresetEndpoint(t *testing.T) {
	rec := do(t, newTestServer(t), "GET", "/api/lobs/motor-personal/preset", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var params config.LOBParams
	if err := json.Unmarshal(rec.Body.Bytes(), &params); err != nil {
		t.Fatal(err)
	}
	want, err := config.MotorPersonal()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(params.ToDomain(), want) {
		t.Fatal("preset JSON does not round-trip to the embedded preset")
	}
}

func TestPresetUnknown(t *testing.T) {
	rec := do(t, newTestServer(t), "GET", "/api/lobs/marine-cargo/preset", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "error") {
		t.Fatalf("body = %s, want JSON error", rec.Body.String())
	}
}

func generateBody(t *testing.T) map[string]any {
	t.Helper()
	params, err := config.PresetParams("motor-personal")
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{
		"seed":              "7",
		"from":              "1998-01",
		"to":                "1999-12",
		"initial_book_size": 300,
		"params":            params,
	}
}

type checkResponse struct {
	Sections  []string `json:"sections"`
	PaidShare float64  `json:"paid_share"`
	Reference struct {
		ID         string  `json:"id"`
		Label      string  `json:"label"`
		Companies  int     `json:"companies"`
		MinPremium float64 `json:"min_premium"`
	} `json:"reference"`
	PaidATA []struct {
		Age int `json:"age"`
	} `json:"paid_ata"`
	PaidShares []struct {
		Age int `json:"age"`
	} `json:"paid_shares"`
	LossRatio struct {
		Value float64 `json:"value"`
	} `json:"loss_ratio"`
	LossRatioDrift struct {
		Value float64 `json:"value"`
	} `json:"loss_ratio_drift"`
}

// checkBody is generateBody's run with a check of its liability sections.
func checkBody(t *testing.T) map[string]any {
	t.Helper()
	body := generateBody(t)
	body["reference"] = "private_passenger_auto"
	body["sections"] = []string{"third_party_property", "third_party_injury"}
	return body
}

// A check compares the run with the reference and sections the user chose,
// whatever preset the parameters came from.
func TestCheckUsesTheChosenReferenceAndSections(t *testing.T) {
	commercial := checkBody(t)
	commercial["reference"] = "commercial_auto"
	commercial["sections"] = []string{"third_party_injury"}
	for name, c := range map[string]struct {
		body      map[string]any
		label     string
		companies int
		minimum   float64
		sections  []string
	}{
		"personal reference":   {checkBody(t), "private passenger auto liability", 45, 5e6, []string{"third_party_property", "third_party_injury"}},
		"commercial reference": {commercial, "commercial auto liability", 41, 1e6, []string{"third_party_injury"}},
	} {
		t.Run(name, func(t *testing.T) {
			rec := do(t, newTestServer(t), "POST", "/api/check", c.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			var r checkResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
				t.Fatal(err)
			}
			if r.Reference.Label != c.label || r.Reference.Companies != c.companies || r.Reference.MinPremium != c.minimum {
				t.Errorf("reference = %+v, want %s, %d companies of $%.0f a year and up", r.Reference, c.label, c.companies, c.minimum)
			}
			if !reflect.DeepEqual(r.Sections, c.sections) {
				t.Errorf("sections = %v, want %v", r.Sections, c.sections)
			}
			if r.PaidShare <= 0 || r.PaidShare >= 1 {
				t.Errorf("paid_share = %v, want a proper share", r.PaidShare)
			}
			if len(r.PaidATA) == 0 || r.LossRatio.Value <= 0 || r.LossRatioDrift.Value <= 0 {
				t.Errorf("check = %+v, want paid factors, a loss ratio and a drift", r)
			}
			if len(r.PaidShares) != 9 || r.PaidShares[0].Age != 1 {
				t.Errorf("paid_shares = %+v, want ages 1-9", r.PaidShares)
			}
		})
	}
}

func TestCheckRejectsABadChoice(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(map[string]any)
		want string
	}{
		"no reference":      {func(b map[string]any) { delete(b, "reference") }, "private_passenger_auto"},
		"unknown reference": {func(b map[string]any) { b["reference"] = "hull" }, "hull"},
		"no sections":       {func(b map[string]any) { b["sections"] = []string{} }, "at least one"},
		"unknown section":   {func(b map[string]any) { b["sections"] = []string{"hull"} }, "hull"},
		"invalid run":       {func(b map[string]any) { b["to"] = "1997-12" }, "period"},
	} {
		body := checkBody(t)
		c.edit(body)
		rec := do(t, newTestServer(t), "POST", "/api/check", body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: status = %d, body = %s; want a 400 mentioning %q", name, rec.Code, rec.Body.String(), c.want)
		}
	}
}

// The check is optional: generating a run does not make one.
func TestGenerateDoesNotCheckTheRun(t *testing.T) {
	rec := do(t, newTestServer(t), "POST", "/api/generate", generateBody(t))
	var resp map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if _, ok := resp["realism"]; ok || rec.Code != http.StatusOK {
		t.Fatalf("status = %d, realism present = %v; want a run with no check", rec.Code, ok)
	}
}

func TestReferencesEndpoint(t *testing.T) {
	rec := do(t, newTestServer(t), "GET", "/api/references", nil)
	var refs []struct {
		ID        string `json:"id"`
		Companies int    `json:"companies"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &refs); err != nil {
		t.Fatal(err)
	}
	if len(refs) != 2 || refs[0].ID != "private_passenger_auto" || refs[0].Companies != 45 || refs[1].ID != "commercial_auto" || refs[1].Companies != 41 {
		t.Fatalf("references = %+v, want the two auto lines with their pools", refs)
	}
}

func TestGenerateRoundTrip(t *testing.T) {
	rec := do(t, newTestServer(t), "POST", "/api/generate", generateBody(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Run struct {
			LOB          string `json:"lob"`
			Policies     int    `json:"policies"`
			Claims       int    `json:"claims"`
			Transactions int    `json:"transactions"`
		} `json:"run"`
		Summary struct {
			Years []struct {
				Year     int `json:"year"`
				Policies int `json:"policies"`
			} `json:"years"`
		} `json:"summary"`
		Triangles struct {
			Paid struct {
				StartYear int         `json:"start_year"`
				Cells     [][]float64 `json:"cells"`
				ATA       []*float64  `json:"ata"`
			} `json:"paid"`
		} `json:"triangles"`
		Distributions struct {
			Severity struct {
				Bins []struct {
					Count int `json:"count"`
				} `json:"bins"`
			} `json:"severity"`
		} `json:"distributions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Run.LOB != "motor-personal" || resp.Run.Policies == 0 || resp.Run.Claims == 0 || resp.Run.Transactions == 0 {
		t.Fatalf("run = %+v", resp.Run)
	}
	if len(resp.Summary.Years) != 2 || resp.Summary.Years[0].Year != 1998 {
		t.Fatalf("summary years = %+v", resp.Summary.Years)
	}
	if len(resp.Triangles.Paid.Cells) != 2 || len(resp.Triangles.Paid.Cells[0]) != 10 {
		t.Fatalf("paid triangle shape = %d x %d, want 2 x 10", len(resp.Triangles.Paid.Cells), len(resp.Triangles.Paid.Cells[0]))
	}
	if len(resp.Distributions.Severity.Bins) != 20 {
		t.Fatalf("severity bins = %d, want 20", len(resp.Distributions.Severity.Bins))
	}
}

// The download is the CLI's five CSVs, byte for byte, as one zip named after
// the line of business and seed.
func TestDownloadMatchesTheCLI(t *testing.T) {
	rec := do(t, newTestServer(t), "POST", "/api/download", generateBody(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/zip" {
		t.Errorf("Content-Type = %q, want application/zip", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="motor-personal-seed-7.zip"` {
		t.Errorf("Content-Disposition = %q", got)
	}

	params, err := config.PresetParams("motor-personal")
	if err != nil {
		t.Fatal(err)
	}
	ds, err := application.GenerateDataset(t.Context(), random.NewSource(7), application.GenerateRequest{
		LOB: params.ToDomain(), Period: shared.CalendarYears(1998, 2), InitialBookSize: 300,
	})
	if err != nil {
		t.Fatal(err)
	}
	ag, err := application.Aggregate(ds, shared.CalendarYears(1998, 2), triangle.AccidentMonth)
	if err != nil {
		t.Fatal(err)
	}
	wantDir := t.TempDir()
	if err := csvout.WriteDataset(wantDir, ds); err != nil {
		t.Fatal(err)
	}
	if err := csvout.WriteAggregates(wantDir, ag); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != 5 {
		t.Fatalf("zip holds %d files, want 5", len(z.File))
	}
	for _, f := range z.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(rc)
		if cerr := rc.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join(wantDir, f.Name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs between the download and the CLI path", f.Name)
		}
	}
}

// A download can be cut at a valuation date, and says so in its name.
func TestDownloadAtAValuationDate(t *testing.T) {
	body := generateBody(t)
	body["valuation_date"] = "1998-12-31"
	rec := do(t, newTestServer(t), "POST", "/api/download", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="motor-personal-seed-7-as-at-1998-12-31.zip"` {
		t.Errorf("Content-Disposition = %q", got)
	}
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
		if f.Name != "claims.csv" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), ",OPEN,") || !strings.Contains(string(b), ",CLOSED,") {
			t.Error("claims.csv should hold open and closed claims")
		}
	}
	if want := []string{"policies.csv", "claims.csv", "transactions.csv", "triangles.csv", "exposure.csv"}; !reflect.DeepEqual(names, want) {
		t.Errorf("files = %v, want %v", names, want)
	}
	body["valuation_date"] = "1998-12-30"
	if rec := do(t, newTestServer(t), "POST", "/api/download", body); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "month end") {
		t.Errorf("mid-month: status = %d, body = %s; want a 400 about the month end", rec.Code, rec.Body.String())
	}
}

func TestDownloadRejectsAnInvalidRun(t *testing.T) {
	body := generateBody(t)
	body["to"] = "1997-12"
	rec := do(t, newTestServer(t), "POST", "/api/download", body)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "period") {
		t.Fatalf("status = %d, body = %s; want a 400 naming period", rec.Code, rec.Body.String())
	}
}

// The browser no longer sends an output directory, and an old client that
// still does is told so rather than silently ignored.
func TestGenerateRejectsAnOutputDirectory(t *testing.T) {
	body := generateBody(t)
	body["out_dir"] = t.TempDir()
	rec := do(t, newTestServer(t), "POST", "/api/generate", body)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "out_dir") {
		t.Fatalf("status = %d, body = %s; want a 400 naming out_dir", rec.Code, rec.Body.String())
	}
}

func TestGenerateDefaultsToTheAccidentBasis(t *testing.T) {
	// generateBody carries no origin_basis, so the response must report the
	// accident default rather than an empty string.
	rec := do(t, newTestServer(t), "POST", "/api/generate", generateBody(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Run struct {
			OriginBasis string `json:"origin_basis"`
		} `json:"run"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Run.OriginBasis != "accident" {
		t.Errorf("origin_basis = %q, want \"accident\"", resp.Run.OriginBasis)
	}
}

func TestGenerateAcceptsTheUnderwritingBasis(t *testing.T) {
	body := generateBody(t)
	body["origin_basis"] = "underwriting"
	rec := do(t, newTestServer(t), "POST", "/api/generate", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Run struct {
			OriginBasis string `json:"origin_basis"`
		} `json:"run"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Run.OriginBasis != "underwriting" {
		t.Errorf("origin_basis = %q, want \"underwriting\"", resp.Run.OriginBasis)
	}
}

func TestGenerateRejectsAnUnknownOriginBasis(t *testing.T) {
	body := generateBody(t)
	body["origin_basis"] = "policy"
	rec := do(t, newTestServer(t), "POST", "/api/generate", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "origin basis") {
		t.Errorf("body %q should name the origin basis problem", rec.Body.String())
	}
}

func TestGenerateResponseIncludesNilCount(t *testing.T) {
	rec := do(t, newTestServer(t), "POST", "/api/generate", generateBody(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Summary struct {
			Years []struct {
				Claims    int `json:"claims"`
				NilClaims int `json:"nil_claims"`
			} `json:"years"`
			Total struct {
				NilClaims int     `json:"nil_claims"`
				Recovered float64 `json:"recovered"`
				Reopened  int     `json:"reopened"`
			} `json:"total"`
		} `json:"summary"`
		Triangles struct {
			NetPaid struct {
				Cells [][]float64 `json:"cells"`
			} `json:"net_paid"`
		} `json:"triangles"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Summary.Years) == 0 {
		t.Fatal("no summary years")
	}
	// The default preset generates nils at ~8%, so the total should be positive
	// and never exceed total claims.
	if resp.Summary.Total.NilClaims <= 0 {
		t.Fatalf("total nil claims = %d, want positive with the default preset", resp.Summary.Total.NilClaims)
	}
	if resp.Summary.Total.Recovered <= 0 {
		t.Fatalf("total recovered = %v, want positive with the default preset", resp.Summary.Total.Recovered)
	}
	if resp.Summary.Total.Reopened <= 0 {
		t.Fatalf("total reopened = %d, want positive with the default preset", resp.Summary.Total.Reopened)
	}
	if len(resp.Triangles.NetPaid.Cells) == 0 {
		t.Fatal("net paid triangle missing from the generate response")
	}
}

func TestGenerateValidationError(t *testing.T) {
	body := generateBody(t)
	body["to"] = "1997-12"
	rec := do(t, newTestServer(t), "POST", "/api/generate", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "period") {
		t.Fatalf("body = %s, want mention of period", rec.Body.String())
	}
}

func TestGenerateBadParam(t *testing.T) {
	body := generateBody(t)
	params := body["params"].(config.LOBParams)
	params.Book.GrowthFactor = 0
	body["params"] = params
	rec := do(t, newTestServer(t), "POST", "/api/generate", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "growth_factor") {
		t.Fatalf("body = %s, want mention of growth_factor", rec.Body.String())
	}
}

func TestServesUI(t *testing.T) {
	rec := do(t, newTestServer(t), "GET", "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content type = %q, want text/html", ct)
	}
	if !strings.Contains(rec.Body.String(), "claimsgen") {
		t.Fatal("page body does not mention claimsgen")
	}
}

func TestRejectsForeignHost(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest("GET", "/api/lobs", nil)
	req.Host = "evil.example.com"
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestRejectsForeignOrigin(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest("POST", "/api/generate", strings.NewReader("{}"))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "https://evil.example.com")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestAllowsLocalOrigin(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest("GET", "/api/lobs", nil)
	req.Host = "localhost:8080"
	req.Header.Set("Origin", "http://localhost:8080")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestServesStaticAssets(t *testing.T) {
	srv := newTestServer(t)
	for _, target := range []string{"/app.js", "/changes.js", "/months.js", "/projection.js", "/style.css"} {
		rec := do(t, srv, "GET", target, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want 200", target, rec.Code)
		}
	}
}

func TestLimitsEndpoint(t *testing.T) {
	rec := do(t, newTestServer(t), "GET", "/api/limits", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var limits struct {
		MaxYears           int    `json:"max_years"`
		MaxInitialBookSize int    `json:"max_initial_book_size"`
		DefaultFrom        string `json:"default_from"`
		DefaultTo          string `json:"default_to"`
		MaxChangeFactor    int    `json:"max_change_factor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &limits); err != nil {
		t.Fatal(err)
	}
	if limits.MaxYears <= 0 || limits.MaxInitialBookSize <= 0 {
		t.Fatalf("limits = %+v, want positive caps for the form to mirror", limits)
	}
	if limits.MaxChangeFactor != 100 {
		t.Errorf("max_change_factor = %d, want 100", limits.MaxChangeFactor)
	}
	if limits.DefaultFrom != "2017-01" || limits.DefaultTo != "2026-12" {
		t.Errorf("default period = %s to %s, want 2017-01 to 2026-12", limits.DefaultFrom, limits.DefaultTo)
	}
}

func TestFieldsEndpoint(t *testing.T) {
	rec := do(t, newTestServer(t), "GET", "/api/fields", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var groups []struct {
		Label  string `json:"label"`
		Fields []struct {
			Path  []string `json:"path"`
			Label string   `json:"label"`
			Tip   string   `json:"tip"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &groups); err != nil {
		t.Fatal(err)
	}
	if len(groups) == 0 || len(groups[0].Fields) == 0 || len(groups[0].Fields[0].Path) == 0 {
		t.Fatalf("fields = %+v, want groups of fields with paths", groups)
	}
}

// withChange adds a change over time to a request body.
func withChange(b map[string]any, c config.Change) {
	params := b["params"].(config.LOBParams)
	params.ChangesOverTime = append(params.ChangesOverTime, c)
	b["params"] = params
}

// A book that stops writing leaves years with no premium and no claims.
func TestGenerateWithNoPoliciesWritten(t *testing.T) {
	body := generateBody(t)
	body["to"] = "2000-12"
	withChange(body, config.Change{Target: "policies", Factor: 0, From: "1998-01"})
	if rec := do(t, newTestServer(t), "POST", "/api/generate", body); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
}

// A policies change reaches the run, and a factor at the cap is accepted.
func TestGenerateAppliesAPoliciesChange(t *testing.T) {
	policies := func(t *testing.T, factor float64) int {
		t.Helper()
		body := generateBody(t)
		if factor != 1 {
			withChange(body, config.Change{Target: "policies", Factor: factor, From: "1999-01"})
		}
		rec := do(t, newTestServer(t), "POST", "/api/generate", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var resp struct {
			Run struct {
				Policies int `json:"policies"`
			} `json:"run"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp.Run.Policies
	}
	unchanged := policies(t, 1)
	for name, factor := range map[string]float64{"doubled": 2, "at the cap": 100} {
		t.Run(name, func(t *testing.T) {
			if got := policies(t, factor); got <= unchanged {
				t.Errorf("policies = %d, want more than %d", got, unchanged)
			}
		})
	}
}

func TestGenerateRejectsOversizedRuns(t *testing.T) {
	cases := []struct {
		name string
		edit func(map[string]any)
		want string
	}{
		{"years above the cap", func(b map[string]any) { b["to"] = "2998-12" }, "period: covers 1001 calendar years, more than the limit of 100"},
		{"a part year counts as a year", func(b map[string]any) { b["to"] = "2098-01" }, "period: covers 101 calendar years, more than the limit of 100"},
		{"book above the cap", func(b map[string]any) { b["initial_book_size"] = 50_000_000 }, "initial book size"},
		{
			// Neither scalar is over its own cap; the compounding is.
			"compounding growth", func(b map[string]any) {
				b["to"] = "2097-12"
				params := b["params"].(config.LOBParams)
				params.Book.GrowthFactor = 1.5
				b["params"] = params
			},
			"run too large",
		},
		{
			// The usual book is under the cap; the change takes it over.
			"policies change above the cap", func(b map[string]any) {
				b["initial_book_size"] = 400_000
				withChange(b, config.Change{Target: "policies", Factor: 4, From: "1999-01"})
			},
			"with its changes to policies written",
		},
		{
			// A run simulates the usual book in full before it drops any.
			"policies change below the cap of a book above it", func(b map[string]any) {
				b["initial_book_size"] = 1_000_000
				withChange(b, config.Change{Target: "policies", Factor: 0, From: "1998-01"})
			},
			"run too large",
		},
		{
			"policies change outside the period", func(b map[string]any) {
				withChange(b, config.Change{Target: "policies", Factor: 2, From: "2000-01"})
			},
			"change 1 (policies): starts 2000-01, outside the period 1998-01 to 1999-12",
		},
		{
			"factor above the cap", func(b map[string]any) {
				withChange(b, config.Change{Target: "third_party_injury", Factor: 250, From: "1999-01"})
			},
			"change 1 (third_party_injury): factor: must be at most 100, got 250",
		},
		{
			"change with no start", func(b map[string]any) {
				withChange(b, config.Change{Target: "policies", Factor: 2})
			},
			"change 1 (policies): needs exactly one of from and months_before_end",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := generateBody(t)
			tc.edit(body)
			rec := do(t, newTestServer(t), "POST", "/api/generate", body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("body = %s, want mention of %q", rec.Body.String(), tc.want)
			}
		})
	}
}

func TestGenerateReportsACancelledRun(t *testing.T) {
	b, err := json.Marshal(generateBody(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req := httptest.NewRequest("POST", "/api/generate", bytes.NewReader(b)).WithContext(ctx)
	req.Host = "127.0.0.1"
	rec := httptest.NewRecorder()
	newTestServer(t).ServeHTTP(rec, req)

	if rec.Code != 499 {
		t.Fatalf("status = %d, want 499 (client closed request); body = %s", rec.Code, rec.Body.String())
	}
}

// Every endpoint that runs a request refuses a bad period, and the fields the
// period replaced.
func TestRejectsABadPeriod(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(map[string]any)
		want string
	}{
		"ends before it starts": {func(b map[string]any) { b["from"], b["to"] = "2017-02", "2017-01" }, "period: ends 2017-01"},
		"year alone":            {func(b map[string]any) { b["from"] = "2017" }, "from: "},
		"month thirteen":        {func(b map[string]any) { b["to"] = "2017-13" }, "to: "},
		"empty from":            {func(b map[string]any) { b["from"] = "" }, "from: "},
		"empty to":              {func(b map[string]any) { b["to"] = "" }, "to: "},
		"no from":               {func(b map[string]any) { delete(b, "from") }, "from: "},
		"no to":                 {func(b map[string]any) { delete(b, "to") }, "to: "},
		"start year":            {func(b map[string]any) { b["start_year"] = 1998 }, "start_year"},
		"years":                 {func(b map[string]any) { b["years"] = 2 }, "years"},
	} {
		for _, target := range []string{"/api/generate", "/api/check", "/api/download"} {
			t.Run(target+" "+name, func(t *testing.T) {
				body := generateBody(t)
				if target == "/api/check" {
					body = checkBody(t)
				}
				c.edit(body)
				rec := do(t, newTestServer(t), "POST", target, body)
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
					t.Errorf("status = %d, body = %s; want a 400 mentioning %q", rec.Code, rec.Body.String(), c.want)
				}
			})
		}
	}
}

// A run of part years names them in the summary and the triangles.
func TestGenerateLabelsPartYears(t *testing.T) {
	body := generateBody(t)
	body["from"], body["to"] = "1998-07", "2000-09"
	rec := do(t, newTestServer(t), "POST", "/api/generate", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Run     map[string]any `json:"run"`
		Summary struct {
			Years []struct {
				Label string `json:"label"`
			} `json:"years"`
		} `json:"summary"`
		Triangles map[string]map[string]json.RawMessage `json:"triangles"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Run["from"] != "1998-07" || resp.Run["to"] != "2000-09" {
		t.Errorf("run = %v, want the period echoed", resp.Run)
	}
	for _, gone := range []string{"start_year", "years"} {
		if _, ok := resp.Run[gone]; ok {
			t.Errorf("run still carries %s", gone)
		}
	}
	want := []string{"1998 (Jul-Dec)", "1999", "2000 (Jan-Sep)"}
	var got []string
	for _, y := range resp.Summary.Years {
		got = append(got, y.Label)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("summary labels = %v, want %v", got, want)
	}
	if len(resp.Triangles) != 3 {
		t.Fatalf("%d triangles, want 3", len(resp.Triangles))
	}
	for kind, tri := range resp.Triangles {
		var labels []string
		var cells [][]float64
		if err := json.Unmarshal(tri["labels"], &labels); err != nil {
			t.Fatalf("%s: labels: %v", kind, err)
		}
		if err := json.Unmarshal(tri["cells"], &cells); err != nil {
			t.Fatalf("%s: cells: %v", kind, err)
		}
		if !reflect.DeepEqual(labels, want) || len(cells) != len(want) {
			t.Errorf("%s: labels = %v over %d rows, want %v", kind, labels, len(cells), want)
		}
		if _, ok := tri["start_year"]; ok {
			t.Errorf("%s still carries start_year", kind)
		}
	}
}

// A check says which part years it left out, as an empty list when none, and
// a period with no whole year is the request's fault.
func TestCheckOnAPeriodWithPartYears(t *testing.T) {
	for name, c := range map[string]struct {
		from, to string
		leftOut  []string
	}{
		"whole years": {"1998-01", "1999-12", []string{}},
		"part years":  {"1998-07", "2000-09", []string{"1998 (Jul-Dec)", "2000 (Jan-Sep)"}},
	} {
		t.Run(name, func(t *testing.T) {
			body := checkBody(t)
			body["from"], body["to"] = c.from, c.to
			rec := do(t, newTestServer(t), "POST", "/api/check", body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			var resp struct {
				LeftOut []string `json:"left_out"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(resp.LeftOut, c.leftOut) {
				t.Errorf("left_out = %#v, want %#v", resp.LeftOut, c.leftOut)
			}
		})
	}
	body := checkBody(t)
	body["from"], body["to"] = "1998-07", "1999-06"
	rec := do(t, newTestServer(t), "POST", "/api/check", body)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "whole calendar year") {
		t.Errorf("no whole year: status = %d, body = %s; want a 400", rec.Code, rec.Body.String())
	}
}

type projectionResponse struct {
	Valuation string   `json:"valuation"`
	Years     []string `json:"years"`
	Ages      []int    `json:"ages"`
	Covers    []struct {
		Section        string      `json:"section"`
		Unavailable    string      `json:"unavailable"`
		LatestPaid     []float64   `json:"latest_paid"`
		LatestIncurred []float64   `json:"latest_incurred"`
		Actual         []float64   `json:"actual"`
		ActualReserve  float64     `json:"actual_reserve"`
		Paid           [][]float64 `json:"paid"`
		Incurred       [][]float64 `json:"incurred"`
		Methods        []struct {
			ID          string    `json:"id"`
			Unavailable string    `json:"unavailable"`
			Ultimates   []float64 `json:"ultimates"`
			Reserve     float64   `json:"reserve"`
			Factors     []float64 `json:"factors"`
			PartFactors []float64 `json:"part_factors"`
			LossRatio   *float64  `json:"loss_ratio"`
		} `json:"methods"`
	} `json:"covers"`
}

// generatedProjection is the projection of a /api/generate response.
func generatedProjection(t *testing.T, body map[string]any) json.RawMessage {
	t.Helper()
	rec := do(t, newTestServer(t), "POST", "/api/generate", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Projection json.RawMessage `json:"projection"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp.Projection
}

// The projection endpoint at the period's last month is what a generate
// response carries, and the origin basis makes no difference to it.
func TestProjectionMatchesTheGenerateResponse(t *testing.T) {
	want := generatedProjection(t, generateBody(t))

	var got projectionResponse
	if err := json.Unmarshal(want, &got); err != nil {
		t.Fatal(err)
	}
	if got.Valuation != "1999-12" || !reflect.DeepEqual(got.Years, []string{"1998", "1999"}) || !reflect.DeepEqual(got.Ages, []int{12, 24}) {
		t.Errorf("valuation %q, years %v, ages %v", got.Valuation, got.Years, got.Ages)
	}
	if len(got.Covers) < 2 || got.Covers[0].Section != "" {
		t.Fatalf("covers = %+v, want the whole book then the sections", got.Covers)
	}
	for _, c := range got.Covers {
		for name, tri := range map[string][][]float64{"paid": c.Paid, "incurred": c.Incurred} {
			if len(tri) != 2 || len(tri[0]) != 2 || len(tri[1]) != 1 {
				t.Errorf("%q: %s = %v, want rows of two cells and one", c.Section, name, tri)
			}
		}
	}
	methods := got.Covers[0].Methods
	var ids []string
	for _, m := range methods {
		ids = append(ids, m.ID)
		if capeCod := strings.HasSuffix(m.ID, "cape_cod"); capeCod != (m.LossRatio != nil) {
			t.Errorf("%s: loss_ratio = %v", m.ID, m.LossRatio)
		}
		if len(m.Ultimates) != 2 || len(m.Factors) != 1 || len(m.PartFactors) != 1 {
			t.Errorf("%s: %d ultimates, %d factors, %d part factors", m.ID, len(m.Ultimates), len(m.Factors), len(m.PartFactors))
		}
	}
	if want := []string{"paid_chain_ladder", "incurred_chain_ladder", "paid_cape_cod", "incurred_cape_cod"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("methods = %v, want %v", ids, want)
	}

	body := generateBody(t)
	body["valuation_date"] = "1999-12-31"
	rec := do(t, newTestServer(t), "POST", "/api/projection", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !bytes.Equal(rec.Body.Bytes(), want) {
		t.Errorf("/api/projection = %s, want the generate response's %s", rec.Body.String(), want)
	}

	underwriting := generateBody(t)
	underwriting["origin_basis"] = "underwriting"
	if got := generatedProjection(t, underwriting); !bytes.Equal(got, want) {
		t.Errorf("underwriting basis = %s, want %s", got, want)
	}
}

// A cover with no result says why, with empty lists rather than null.
func TestProjectionWithNoResult(t *testing.T) {
	body := generateBody(t)
	body["valuation_date"] = "1998-06-30"
	rec := do(t, newTestServer(t), "POST", "/api/projection", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "null") {
		t.Errorf("body = %s, want no null", rec.Body.String())
	}
	var got projectionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, c := range got.Covers {
		if c.Unavailable != reserving.ErrNoFullYear.Error() || c.LatestPaid == nil || c.Methods == nil ||
			c.Paid == nil || len(c.Paid) != 0 || c.Incurred == nil || len(c.Incurred) != 0 {
			t.Errorf("cover %+v, want the reason and empty lists", c)
		}
	}
}

func TestProjectionRejectsABadRequest(t *testing.T) {
	for name, c := range map[string]struct {
		date, want string
	}{
		"no date":    {"", "valuation date"},
		"not a date": {"1999-12", "valuation date"},
		"mid-month":  {"1999-06-15", "month end"},
		"before":     {"1997-12-31", "before the first month"},
		"after":      {"2000-01-31", "after the last month"},
	} {
		t.Run(name, func(t *testing.T) {
			body := generateBody(t)
			// A run this large would fail on its size, so the date's
			// message shows it was checked first.
			body["initial_book_size"] = 50_000_000
			body["valuation_date"] = c.date
			rec := do(t, newTestServer(t), "POST", "/api/projection", body)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
				t.Errorf("status = %d, body = %s; want a 400 mentioning %q", rec.Code, rec.Body.String(), c.want)
			}
		})
	}
}
