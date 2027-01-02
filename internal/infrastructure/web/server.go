// Package web serves the claimsgen browser UI: an embedded static page plus
// a small JSON API over the existing use cases.
package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/le-marais/claimsgen/internal/application"
	"github.com/le-marais/claimsgen/internal/domain/lob"
	"github.com/le-marais/claimsgen/internal/domain/policy"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
	"github.com/le-marais/claimsgen/internal/infrastructure/config"
	csvout "github.com/le-marais/claimsgen/internal/infrastructure/csv"
	"github.com/le-marais/claimsgen/internal/infrastructure/random"
)

//go:embed static
var staticFS embed.FS

// Run limits for the browser UI. They are a guard against a mistyped form -
// book size compounds by the growth factor every year, so a slip in either
// field can ask for billions of policies - not a security boundary; the CLI
// stays unlimited. maxProjectedPolicies is the one that bites, since neither
// scalar bound alone catches compounding, and on a fleet book it counts the
// vehicles, the policies that cost run time. About 240k policies take a second
// on a laptop, so the cap is roughly half a minute of work.
const (
	maxYears             = 100
	maxInitialBookSize   = 1_000_000
	maxProjectedPolicies = 2_000_000
	// maxChangeFactor is the highest level a change over time may arrive at.
	maxChangeFactor = 100
)

// statusClientClosedRequest is nginx's 499: the client went away before the
// response was ready. Go has no constant for it, and no 4xx in the standard
// set says "you cancelled this yourself".
const statusClientClosedRequest = 499

// Server handles the UI's HTTP API. It is stateless:
// the latest run lives in the browser, and a download
// regenerates the run from its seed and parameters, which reproduce it byte
// for byte. The server writes no files.
type Server struct {
	mux *http.ServeMux
}

// NewServer serves the UI.
func NewServer() *Server {
	s := &Server{mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /api/lobs", s.handleLOBs)
	s.mux.HandleFunc("GET /api/lobs/{id}/preset", s.handlePreset)
	s.mux.HandleFunc("GET /api/limits", s.handleLimits)
	s.mux.HandleFunc("GET /api/fields", s.handleFields)
	s.mux.HandleFunc("GET /api/references", s.handleReferences)
	s.mux.HandleFunc("POST /api/generate", s.handleGenerate)
	s.mux.HandleFunc("POST /api/check", s.handleCheck)
	s.mux.HandleFunc("POST /api/projection", s.handleProjection)
	s.mux.HandleFunc("POST /api/download", s.handleDownload)

	staticRoot, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err) // the embedded tree is fixed at compile time
	}
	s.mux.Handle("GET /", http.FileServerFS(staticRoot))

	return s
}

// ServeHTTP guards against DNS rebinding (foreign Host) and cross-site
// requests (foreign Origin) before dispatching: the server is loopback-only
// and the browser must not be usable as a bridge to it.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !localHost(r.Host) {
		writeError(w, http.StatusForbidden, "forbidden host")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && !localOrigin(origin) {
		writeError(w, http.StatusForbidden, "forbidden origin")
		return
	}
	s.mux.ServeHTTP(w, r)
}

// localHost reports whether a request Host (with optional port) is loopback.
func localHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

// localOrigin reports whether an Origin header points at a loopback origin.
func localOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return localHost(u.Host)
}

func (s *Server) handleLOBs(w http.ResponseWriter, r *http.Request) {
	infos := config.Presets()
	out := make([]lobInfoJSON, len(infos))
	for i, p := range infos {
		out[i] = lobInfoJSON{ID: p.ID, Name: p.Name, Summary: p.Summary, Market: p.Market, Basis: p.Basis}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePreset(w http.ResponseWriter, r *http.Request) {
	params, err := config.PresetParams(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, params)
}

// handleLimits serves the run caps and the default period, so the form can
// show them instead of restating them in JavaScript.
func (s *Server) handleLimits(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, limitsJSON{
		MaxYears:             maxYears,
		MaxInitialBookSize:   maxInitialBookSize,
		MaxProjectedPolicies: maxProjectedPolicies,
		MaxChangeFactor:      maxChangeFactor,
		DefaultFrom:          application.DefaultPeriod.From.String(),
		DefaultTo:            application.DefaultPeriod.To.String(),
	})
}

// handleFields serves the parameter form's field metadata (see formFields).
func (s *Server) handleFields(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, formFields)
}

// handleReferences serves the reference lines a run can be checked against.
func (s *Server) handleReferences(w http.ResponseWriter, r *http.Request) {
	lines := application.ReferenceLines()
	out := make([]referenceJSON, len(lines))
	for i, line := range lines {
		out[i] = referenceView(line)
	}
	writeJSON(w, http.StatusOK, out)
}

// generateRequest is one run.
type generateRequest struct {
	Seed            string           `json:"seed"`
	From            string           `json:"from"`
	To              string           `json:"to"`
	InitialBookSize int              `json:"initial_book_size"`
	OriginBasis     string           `json:"origin_basis"`
	Params          config.LOBParams `json:"params"`
}

// period is the months the request names.
func (r generateRequest) period() (shared.Period, error) {
	from, err := shared.ParseMonth(r.From)
	if err != nil {
		return shared.Period{}, fmt.Errorf("from: %w", err)
	}
	to, err := shared.ParseMonth(r.To)
	if err != nil {
		return shared.Period{}, fmt.Errorf("to: %w", err)
	}
	p := shared.Period{From: from, To: to}
	return p, p.Validate()
}

// checkRequest is a run and the optional realism check to make of it: the
// reference line and the sections of cover to compare with it.
type checkRequest struct {
	generateRequest
	Reference string   `json:"reference"`
	Sections  []string `json:"sections"`
}

// run is one generated run: the request it answers, its period, the line of
// business it was generated for, the dataset and its aggregates.
type run struct {
	req    generateRequest
	period shared.Period
	line   lob.LineOfBusiness
	ds     application.Dataset
	ag     application.Aggregates
}

// runError is a failed run with the HTTP status that reports it.
type runError struct {
	status int
	msg    string
}

// decodeRequest reads a request body into req. A malformed body or an unknown
// field is a 400.
func decodeRequest(w http.ResponseWriter, r *http.Request, req any) *runError {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(req); err != nil {
		return &runError{http.StatusBadRequest, fmt.Sprintf("parsing request: %v", err)}
	}
	return nil
}

// generate checks a run request, and generates and aggregates the run.
// Validation and domain errors and an oversized run are a 400, a run
// cancelled by the client a 499, and an aggregation failure a 500.
func generate(ctx context.Context, req generateRequest) (run, *runError) {
	seed, err := strconv.ParseUint(req.Seed, 10, 64)
	if err != nil {
		return run{}, &runError{http.StatusBadRequest, "seed: must be a base-10 unsigned integer"}
	}
	if req.OriginBasis == "" {
		req.OriginBasis = string(triangle.AccidentMonth)
	}
	basis := triangle.OriginBasis(req.OriginBasis)
	if err := basis.Validate(); err != nil {
		return run{}, &runError{http.StatusBadRequest, err.Error()}
	}
	period, err := req.period()
	if err != nil {
		return run{}, &runError{http.StatusBadRequest, err.Error()}
	}
	line := req.Params.ToDomain()
	if err := checkRunSize(line, period, req.InitialBookSize); err != nil {
		return run{}, &runError{http.StatusBadRequest, err.Error()}
	}
	ds, err := application.GenerateDataset(ctx, random.NewSource(seed), application.GenerateRequest{
		LOB:             line,
		Period:          period,
		InitialBookSize: req.InitialBookSize,
	})
	if errors.Is(err, context.Canceled) {
		return run{}, &runError{statusClientClosedRequest, "run cancelled"}
	}
	if err != nil {
		return run{}, &runError{http.StatusBadRequest, err.Error()}
	}
	ag, err := application.Aggregate(ds, period, basis)
	if err != nil {
		return run{}, &runError{http.StatusInternalServerError, err.Error()}
	}
	return run{req: req, period: period, line: line, ds: ds, ag: ag}, nil
}

// handleGenerate runs a request and returns its analytics for the browser.
func (s *Server) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var req generateRequest
	if rerr := decodeRequest(w, r, &req); rerr != nil {
		writeError(w, rerr.status, rerr.msg)
		return
	}
	res, rerr := generate(r.Context(), req)
	if rerr != nil {
		writeError(w, rerr.status, rerr.msg)
		return
	}
	projection, err := application.ProjectReserves(res.ds, res.line, res.period, res.period.To)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, buildResponse(res.req, res.ds, res.ag, projection))
}

// projectionRequest is a run and the month end to value it at.
type projectionRequest struct {
	generateRequest
	ValuationDate string `json:"valuation_date"`
}

// handleProjection regenerates a run and applies the reserving methods to it
// as at the valuation date, which is checked before the run is generated.
func (s *Server) handleProjection(w http.ResponseWriter, r *http.Request) {
	var req projectionRequest
	if rerr := decodeRequest(w, r, &req); rerr != nil {
		writeError(w, rerr.status, rerr.msg)
		return
	}
	date, err := shared.ParseDate(req.ValuationDate)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("valuation date: %v", err))
		return
	}
	period, err := req.period()
	if err == nil {
		err = application.CheckProjectionDate(date, period)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, rerr := generate(r.Context(), req.generateRequest)
	if rerr != nil {
		writeError(w, rerr.status, rerr.msg)
		return
	}
	projection, err := application.ProjectReserves(res.ds, res.line, res.period, date.Month())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, projectionView(projection))
}

// handleCheck regenerates a run and compares it with the reference the
// request names, on the sections it names. Like a download, it relies on the
// seed and parameters reproducing the run. The choices are checked first, so
// a bad one fails before the run is generated.
func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	var req checkRequest
	if rerr := decodeRequest(w, r, &req); rerr != nil {
		writeError(w, rerr.status, rerr.msg)
		return
	}
	check := application.RealismCheck{Line: req.Reference, Sections: req.Sections}
	if _, err := check.Reference(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := check.SectionIndices(req.Params.ToDomain()); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	period, err := req.period()
	if err == nil {
		err = application.CheckRealismPeriod(period)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, rerr := generate(r.Context(), req.generateRequest)
	if rerr != nil {
		writeError(w, rerr.status, rerr.msg)
		return
	}
	result, err := application.RunRealismCheck(res.ds, res.line, res.period, check)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, checkView(result))
}

// downloadRequest is a run to download, and optionally the valuation date to
// cut it at. An empty date downloads the fully developed run.
type downloadRequest struct {
	generateRequest
	ValuationDate string `json:"valuation_date"`
}

// handleDownload runs a request and returns its five CSVs as one zip archive,
// fully developed or cut at a valuation date. The browser sends the request of
// the run it shows, and the same seed and parameters reproduce that run byte
// for byte.
func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	var req downloadRequest
	if rerr := decodeRequest(w, r, &req); rerr != nil {
		writeError(w, rerr.status, rerr.msg)
		return
	}
	var date shared.Date
	if req.ValuationDate != "" {
		var err error
		if date, err = shared.ParseDate(req.ValuationDate); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("valuation date: %v", err))
			return
		}
		period, err := req.period()
		if err == nil {
			err = application.CheckValuationDate(date, period)
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	res, rerr := generate(r.Context(), req.generateRequest)
	if rerr != nil {
		writeError(w, rerr.status, rerr.msg)
		return
	}
	// The archive is built in memory first, so a failure is still a clean error
	// rather than a truncated download.
	var buf bytes.Buffer
	if date.IsZero() {
		if err := csvout.WriteZip(&buf, res.ds, res.ag); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		ex, err := application.CutAt(res.ds, res.ag, date)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := csvout.WriteExtractZip(&buf, ex); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, downloadName(res.req, date)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes()) // a failed write means the client has gone; there is no one left to tell
}

// downloadName names a run's archive after its line of business, seed
// and any valuation date,
// keeping only characters that are safe in a file name and a header.
func downloadName(req generateRequest, date shared.Date) string {
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return -1
	}, req.Params.Name)
	if name == "" {
		name = "claimsgen"
	}
	if !date.IsZero() {
		return fmt.Sprintf("%s-seed-%s-as-at-%s.zip", name, req.Seed, date)
	}
	return fmt.Sprintf("%s-seed-%s.zip", name, req.Seed)
}

// checkRunSize rejects a run too large to be a deliberate ask, and a change
// over time that does not fit the period, which it needs to size the run. The
// years it counts are the calendar years the period touches; the lower bounds
// stay with the period and the use case. The upper bounds are a property of
// this interface, which is why the CLI does not share them.
//
// A run simulates its usual book in full before it drops any policy, so that
// has to fit whatever the changes, as well as the book with them.
func checkRunSize(l lob.LineOfBusiness, period shared.Period, initialBookSize int) error {
	years := period.Years()
	if years > maxYears {
		return fmt.Errorf("period: covers %d calendar years, more than the limit of %d", years, maxYears)
	}
	if initialBookSize > maxInitialBookSize {
		return fmt.Errorf("initial book size: must be at most %d, got %d", maxInitialBookSize, initialBookSize)
	}
	for i, c := range l.ChangesOverTime {
		if c.Factor > maxChangeFactor {
			return fmt.Errorf("change %d (%s): factor: must be at most %d, got %g", i+1, c.Target, maxChangeFactor, c.Factor)
		}
	}
	schedules, err := l.Schedules(period)
	if err != nil {
		return err
	}
	for _, c := range []struct {
		written *shared.Schedule
		note    string
	}{{nil, ""}, {schedules.Policies, " with its changes to policies written"}} {
		if projected := policy.ProjectedSize(l.Book, period.StartYear(), years, initialBookSize, c.written); projected > maxProjectedPolicies {
			return fmt.Errorf("run too large: an initial book of %d over %d years at growth %g%s projects to about %.0f policies, more than the %d limit",
				initialBookSize, years, l.Book.GrowthFactor, c.note, projected, maxProjectedPolicies)
		}
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	buf, err := json.Marshal(v)
	if err != nil {
		http.Error(w, `{"error":"encoding response"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf) // a failed write means the client has gone; there is no one left to tell
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
