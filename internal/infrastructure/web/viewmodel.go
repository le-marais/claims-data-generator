package web

import (
	"math"

	"github.com/le-marais/claimsgen/internal/application"
	"github.com/le-marais/claimsgen/internal/domain/reserving"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
)

type lobInfoJSON struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Market  string `json:"market"`
	Basis   string `json:"basis"`
}

type limitsJSON struct {
	MaxYears             int    `json:"max_years"`
	MaxInitialBookSize   int    `json:"max_initial_book_size"`
	MaxProjectedPolicies int    `json:"max_projected_policies"`
	MaxChangeFactor      int    `json:"max_change_factor"`
	DefaultFrom          string `json:"default_from"`
	DefaultTo            string `json:"default_to"`
}

type generateResponseJSON struct {
	Run           runInfoJSON       `json:"run"`
	Summary       summaryJSON       `json:"summary"`
	Triangles     trianglesJSON     `json:"triangles"`
	Distributions distributionsJSON `json:"distributions"`
	Projection    projectionJSON    `json:"projection"`
}

type runInfoJSON struct {
	LOB             string `json:"lob"`
	Seed            string `json:"seed"`
	From            string `json:"from"`
	To              string `json:"to"`
	InitialBookSize int    `json:"initial_book_size"`
	OriginBasis     string `json:"origin_basis"`
	Policies        int    `json:"policies"`
	Claims          int    `json:"claims"`
	Transactions    int    `json:"transactions"`
}

type summaryJSON struct {
	Years []summaryRowJSON `json:"years"`
	Total summaryRowJSON   `json:"total"`
}

type summaryRowJSON struct {
	Year          int      `json:"year"`
	Label         string   `json:"label"`
	Policies      int      `json:"policies"`
	Claims        int      `json:"claims"`
	NilClaims     int      `json:"nil_claims"`
	Reopened      int      `json:"reopened"`
	EarnedPremium float64  `json:"earned_premium"`
	Paid          float64  `json:"paid"`
	Recovered     float64  `json:"recovered"`
	LossRatio     *float64 `json:"loss_ratio"`
}

type trianglesJSON struct {
	Paid     triangleJSON `json:"paid"`
	NetPaid  triangleJSON `json:"net_paid"`
	Incurred triangleJSON `json:"incurred"`
}

type triangleJSON struct {
	// Labels names each row's accident year.
	Labels []string    `json:"labels"`
	Cells  [][]float64 `json:"cells"`
	ATA    []*float64  `json:"ata"`
}

type distributionsJSON struct {
	Severity      histogramJSON `json:"severity"`
	ReportLagDays histogramJSON `json:"report_lag_days"`
	CloseLagDays  histogramJSON `json:"close_lag_days"`
}

type histogramJSON struct {
	Bins []binJSON `json:"bins"`
}

type binJSON struct {
	Lo    float64 `json:"lo"`
	Hi    float64 `json:"hi"`
	Count int     `json:"count"`
}

// projectionJSON is what the reserving methods would have set at a valuation
// month beside what the claims went on to cost. Amounts are in dollars.
type projectionJSON struct {
	Valuation string   `json:"valuation"`
	Years     []string `json:"years"`
	// Ages are months from 1 January, one per development column.
	Ages []int `json:"ages"`
	// Covers holds the whole book, with an empty section, then each section.
	Covers []coverJSON `json:"covers"`
}

// coverJSON is one cover's projection. When Unavailable says why there is
// none, its lists are empty.
type coverJSON struct {
	Section        string    `json:"section"`
	Unavailable    string    `json:"unavailable"`
	LatestPaid     []float64 `json:"latest_paid"`
	LatestIncurred []float64 `json:"latest_incurred"`
	Actual         []float64 `json:"actual"`
	ActualReserve  float64   `json:"actual_reserve"`
	// Paid and Incurred are cumulative: a row per accident year, a cell per
	// age it has reached.
	Paid     [][]float64  `json:"paid"`
	Incurred [][]float64  `json:"incurred"`
	Methods  []methodJSON `json:"methods"`
}

type methodJSON struct {
	ID          string    `json:"id"`
	Unavailable string    `json:"unavailable"`
	Ultimates   []float64 `json:"ultimates"`
	Reserve     float64   `json:"reserve"`
	Factors     []float64 `json:"factors"`
	PartFactors []float64 `json:"part_factors"`
	// LossRatio is Cape Cod's, and null for chain ladder or with no result.
	LossRatio *float64 `json:"loss_ratio"`
}

// realismJSON is the outcome of an optional realism check.
type realismJSON struct {
	// Reference describes what the run was compared with.
	Reference referenceJSON `json:"reference"`
	// Sections names the sections compared, together.
	Sections []string `json:"sections"`
	// LeftOut labels the part years the check did not compare.
	LeftOut []string `json:"left_out"`
	// PaidShare is those sections' share of the run's gross paid.
	PaidShare      float64        `json:"paid_share"`
	PaidATA        []ageCheckJSON `json:"paid_ata"`
	IncurredATA    []ageCheckJSON `json:"incurred_ata"`
	PaidShares     []ageCheckJSON `json:"paid_shares"`
	LossRatio      checkJSON      `json:"loss_ratio"`
	LossRatioDrift checkJSON      `json:"loss_ratio_drift"`
}

// referenceJSON describes a reference: its Schedule P line, how many
// companies it holds, and the least a company writes a year to be in it, in
// dollars.
type referenceJSON struct {
	ID         string  `json:"id"`
	Label      string  `json:"label"`
	Companies  int     `json:"companies"`
	MinPremium float64 `json:"min_premium"`
}

type ageCheckJSON struct {
	Age    int     `json:"age"`
	Value  float64 `json:"value"`
	Lo     float64 `json:"lo"`
	Hi     float64 `json:"hi"`
	Within bool    `json:"within"`
}

type checkJSON struct {
	Value  float64 `json:"value"`
	Lo     float64 `json:"lo"`
	Hi     float64 `json:"hi"`
	Within bool    `json:"within"`
}

func buildResponse(req generateRequest, ds application.Dataset, ag application.Aggregates, projection application.ReserveProjection) generateResponseJSON {
	return generateResponseJSON{
		Run: runInfoJSON{
			LOB:             req.Params.Name,
			Seed:            req.Seed,
			From:            ag.Period.From.String(),
			To:              ag.Period.To.String(),
			InitialBookSize: req.InitialBookSize,
			OriginBasis:     string(ag.Basis),
			Policies:        len(ds.Policies),
			Claims:          len(ds.Claims),
			Transactions:    len(ds.Transactions),
		},
		Summary: summaryView(application.Summarize(ds, ag.Period)),
		Triangles: trianglesJSON{
			Paid:     triangleView(ag.Annual.Paid, ag.Period),
			NetPaid:  triangleView(ag.Annual.NetPaid, ag.Period),
			Incurred: triangleView(ag.Annual.Incurred, ag.Period),
		},
		Distributions: distributionsView(application.ComputeDistributions(ds)),
		Projection:    projectionView(projection),
	}
}

func summaryView(r application.SummaryReport) summaryJSON {
	rows := make([]summaryRowJSON, len(r.Years))
	for i, y := range r.Years {
		rows[i] = summaryRowView(y)
	}
	return summaryJSON{Years: rows, Total: summaryRowView(r.Total)}
}

func summaryRowView(s application.YearSummary) summaryRowJSON {
	row := summaryRowJSON{
		Year:          s.Year,
		Label:         s.Label,
		Policies:      s.Policies,
		Claims:        s.Claims,
		NilClaims:     s.NilClaims,
		Reopened:      s.Reopened,
		EarnedPremium: s.EarnedPremium,
		Paid:          s.Paid,
		Recovered:     s.Recovered,
	}
	if lr, ok := s.LossRatio(); ok {
		row.LossRatio = &lr
	}
	return row
}

// triangleView converts an annual triangle of a run of the period for JSON:
// NaN age-to-age factors (ages with no usable data) become null.
func triangleView(t triangle.Triangle, p shared.Period) triangleJSON {
	labels := make([]string, len(t.Cells))
	for i := range labels {
		labels[i] = p.YearLabel(t.StartYear + i)
	}
	factors := t.ATAFactors()
	ata := make([]*float64, len(factors))
	for i, f := range factors {
		if !math.IsNaN(f) {
			v := f
			ata[i] = &v
		}
	}
	return triangleJSON{Labels: labels, Cells: t.Cells, ATA: ata}
}

func distributionsView(d application.Distributions) distributionsJSON {
	return distributionsJSON{
		Severity:      histogramView(d.Severity),
		ReportLagDays: histogramView(d.ReportLagDays),
		CloseLagDays:  histogramView(d.CloseLagDays),
	}
}

func histogramView(h application.Histogram) histogramJSON {
	bins := make([]binJSON, len(h.Bins))
	for i, b := range h.Bins {
		bins[i] = binJSON{Lo: b.Lo, Hi: b.Hi, Count: b.Count}
	}
	return histogramJSON{Bins: bins}
}

func projectionView(p application.ReserveProjection) projectionJSON {
	covers := make([]coverJSON, len(p.Covers))
	for i, c := range p.Covers {
		covers[i] = coverView(c)
	}
	return projectionJSON{Valuation: p.Valuation.String(), Years: p.Years, Ages: p.Ages, Covers: covers}
}

func coverView(c application.CoverProjection) coverJSON {
	p := c.Projection
	methods := make([]methodJSON, len(p.Methods))
	for i, m := range p.Methods {
		methods[i] = methodJSON{
			ID:          m.ID,
			Unavailable: m.Unavailable,
			Ultimates:   list(m.Ultimates),
			Reserve:     m.Reserve,
			Factors:     list(m.Factors),
			PartFactors: list(m.PartFactors),
		}
		if m.Unavailable == "" && (m.ID == reserving.PaidCapeCod || m.ID == reserving.IncurredCapeCod) {
			methods[i].LossRatio = &m.LossRatio
		}
	}
	return coverJSON{
		Section:        c.Section,
		Unavailable:    c.Unavailable,
		LatestPaid:     list(p.LatestPaid),
		LatestIncurred: list(p.LatestIncurred),
		Actual:         list(p.Actual),
		ActualReserve:  p.ActualReserve,
		Paid:           list(c.Paid),
		Incurred:       list(c.Incurred),
		Methods:        methods,
	}
}

// list makes a nil slice encode as [] rather than null.
func list[T any](values []T) []T {
	return append([]T{}, values...)
}

// finite replaces NaN/±Inf (reachable when no reference band exists) with 0 so
// the response stays valid JSON.
func finite(f float64) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

func referenceView(l application.ReferenceLine) referenceJSON {
	return referenceJSON{ID: l.ID, Label: l.Label, Companies: l.Companies, MinPremium: l.MinPremium}
}

// checkView is a realism check's outcome.
func checkView(res application.RealismResult) realismJSON {
	r := res.Report
	return realismJSON{
		Reference:   referenceView(res.Reference),
		Sections:    res.Sections,
		LeftOut:     list(res.LeftOut),
		PaidShare:   res.PaidShare,
		PaidATA:     ageChecksView(r.PaidATA),
		IncurredATA: ageChecksView(r.IncurredATA),
		PaidShares:  ageChecksView(r.PaidShares),
		LossRatio: checkJSON{
			Value:  finite(r.LossRatio.Value),
			Lo:     finite(r.LossRatio.Band.Lo),
			Hi:     finite(r.LossRatio.Band.Hi),
			Within: r.LossRatio.Within,
		},
		LossRatioDrift: checkJSON{
			Value:  finite(r.LossRatioDrift.Value),
			Lo:     finite(r.LossRatioDrift.Band.Lo),
			Hi:     finite(r.LossRatioDrift.Band.Hi),
			Within: r.LossRatioDrift.Within,
		},
	}
}

func ageChecksView(checks []triangle.AgeCheck) []ageCheckJSON {
	out := make([]ageCheckJSON, len(checks))
	for i, c := range checks {
		out[i] = ageCheckJSON{
			Age: c.Age, Value: finite(c.Value),
			Lo: finite(c.Band.Lo), Hi: finite(c.Band.Hi),
			Within: c.Within,
		}
	}
	return out
}
