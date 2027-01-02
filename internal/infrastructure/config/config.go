// Package config maps YAML files onto the LineOfBusiness domain object.
// Decoding is strict: unknown keys fail, and the domain's own validation
// runs on every load.
package config

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/le-marais/claimsgen/internal/domain/lob"
)

//go:embed motor-personal.yaml
var motorPersonalYAML []byte

//go:embed motor-commercial.yaml
var motorCommercialYAML []byte

//go:embed motor-injury-surge.yaml
var motorInjurySurgeYAML []byte

// LOBParams mirrors the domain structs so the domain stays free of yaml tags.
// These exported types also serve as the JSON shape of the web API.

type LOBParams struct {
	PremiumReporting PremiumReportingParams `yaml:"premium_reporting" json:"premium_reporting"`
	Name             string                 `yaml:"name" json:"name"`
	Book             BookParams             `yaml:"book" json:"book"`
	Pricing          PricingParams          `yaml:"pricing" json:"pricing"`
	Claims           ClaimsParams           `yaml:"claims" json:"claims"`
	Runoff           RunoffParams           `yaml:"runoff" json:"runoff"`

	SeasonalHoliday SeasonalHolidayParams `yaml:"seasonal_holiday" json:"seasonal_holiday"`
	BusinessDays    BusinessDayParams     `yaml:"business_days" json:"business_days"`
	// ChangesOverTime is a list of changes, not form fields.
	ChangesOverTime []Change `yaml:"changes_over_time,omitempty" json:"changes_over_time"`
}

// BookParams mirrors lob.BookParams for YAML/JSON.
type PremiumReportingParams struct {
	Enabled                 bool    `yaml:"enabled" json:"enabled"`
	CorrectionProbability   float64 `yaml:"correction_probability" json:"correction_probability"`
	DelayedBatchProbability float64 `yaml:"delayed_batch_probability" json:"delayed_batch_probability"`
}
type BookParams struct {
	AnnualBinders       bool                 `yaml:"annual_binders" json:"annual_binders"`
	GrowthFactor        float64              `yaml:"growth_factor" json:"growth_factor"`
	SizeVolatility      float64              `yaml:"size_volatility" json:"size_volatility"`
	Spread              float64              `yaml:"spread" json:"spread"`
	SumInsuredMedian    float64              `yaml:"sum_insured_median" json:"sum_insured_median"`
	SumInsuredInflation float64              `yaml:"sum_insured_inflation" json:"sum_insured_inflation"`
	ExcessChoices       []ExcessChoiceParams `yaml:"excess_choices" json:"excess_choices"`
	Fleet               FleetParams          `yaml:"fleet" json:"fleet"`
}

// FleetParams mirrors lob.FleetParams for YAML/JSON.
type FleetParams struct {
	Size            FleetSizeParams `yaml:"size" json:"size"`
	SumInsuredSigma float64         `yaml:"sum_insured_sigma" json:"sum_insured_sigma"`
	RiskSpread      float64         `yaml:"risk_spread" json:"risk_spread"`
}

// FleetSizeParams mirrors lob.FleetSizeParams for YAML/JSON.
type FleetSizeParams struct {
	Median float64 `yaml:"median" json:"median"`
	Sigma  float64 `yaml:"sigma" json:"sigma"`
}

// ExcessChoiceParams mirrors lob.ExcessChoice for YAML/JSON.
type ExcessChoiceParams struct {
	Value  float64 `yaml:"value" json:"value"`
	Weight float64 `yaml:"weight" json:"weight"`
}

// PricingParams mirrors lob.PricingParams for YAML/JSON.
type PricingParams struct {
	TargetLossRatio      float64                `yaml:"target_loss_ratio" json:"target_loss_ratio"`
	AdequacyVolatility   float64                `yaml:"adequacy_volatility" json:"adequacy_volatility"`
	Sections             []PricingSectionParams `yaml:"sections" json:"sections"`
	NilProbability       float64                `yaml:"nil_probability" json:"nil_probability"`
	ReopenProbability    float64                `yaml:"reopen_probability" json:"reopen_probability"`
	ReopenEstimateFactor float64                `yaml:"reopen_estimate_factor" json:"reopen_estimate_factor"`
	InflationMean        float64                `yaml:"inflation_mean" json:"inflation_mean"`
}

// PricingSectionParams mirrors lob.PricingSectionParams for YAML/JSON.
type PricingSectionParams struct {
	Name          string             `yaml:"name" json:"name"`
	BaseFrequency float64            `yaml:"base_frequency" json:"base_frequency"`
	Severity      SeverityParams     `yaml:"severity" json:"severity"`
	Limit         float64            `yaml:"limit" json:"limit"`
	NoExcess      bool               `yaml:"no_excess" json:"no_excess"`
	Events        PricingEventParams `yaml:"events" json:"events"`
}

// PricingEventParams mirrors lob.PricingEventParams for YAML/JSON.
type PricingEventParams struct {
	PerYear  float64 `yaml:"per_year" json:"per_year"`
	HitShare float64 `yaml:"hit_share" json:"hit_share"`
}

// ClaimsParams mirrors lob.ClaimParams for YAML/JSON.
type ClaimsParams struct {
	Sections       []SectionParams  `yaml:"sections" json:"sections"`
	Inflation      InflationParams  `yaml:"inflation" json:"inflation"`
	NilProbability float64          `yaml:"nil_probability" json:"nil_probability"`
	Recoveries     RecoveriesParams `yaml:"recoveries" json:"recoveries"`
	Reopening      ReopeningParams  `yaml:"reopening" json:"reopening"`
}

// SectionParams mirrors lob.SectionParams for YAML/JSON.
type SectionParams struct {
	Name          string           `yaml:"name" json:"name"`
	BaseFrequency float64          `yaml:"base_frequency" json:"base_frequency"`
	Severity      SeverityParams   `yaml:"severity" json:"severity"`
	Limit         float64          `yaml:"limit" json:"limit"`
	NoExcess      bool             `yaml:"no_excess" json:"no_excess"`
	ReportLag     ReportLagParams  `yaml:"report_lag" json:"report_lag"`
	CloseLag      CloseLagParams   `yaml:"close_lag" json:"close_lag"`
	Settlement    SettlementParams `yaml:"settlement" json:"settlement"`
	Recoveries    bool             `yaml:"recoveries" json:"recoveries"`
	NoSubrogation bool             `yaml:"no_subrogation" json:"no_subrogation"`
	Events        EventParams      `yaml:"events" json:"events"`
	// CaseAdequacyMean overrides the runoff case adequacy mean for the section;
	// 0 uses the runoff value.
	CaseAdequacyMean float64 `yaml:"case_adequacy_mean,omitempty" json:"case_adequacy_mean"`
}

// Change mirrors lob.Change for YAML/JSON.
type Change struct {
	Target          string  `yaml:"target" json:"target"`
	Factor          float64 `yaml:"factor" json:"factor"`
	From            string  `yaml:"from,omitempty" json:"from"`
	MonthsBeforeEnd float64 `yaml:"months_before_end,omitempty" json:"months_before_end"`
	OverMonths      float64 `yaml:"over_months,omitempty" json:"over_months"`
}

// EventParams mirrors lob.EventParams for YAML/JSON.
type EventParams struct {
	PerYear          float64 `yaml:"per_year" json:"per_year"`
	HitShare         float64 `yaml:"hit_share" json:"hit_share"`
	DurationDays     float64 `yaml:"duration_days" json:"duration_days"`
	SeasonStartMonth float64 `yaml:"season_start_month" json:"season_start_month"`
	SeasonMonths     float64 `yaml:"season_months" json:"season_months"`
}

// InflationParams mirrors lob.InflationParams for YAML/JSON.
type InflationParams struct {
	Mean       float64 `yaml:"mean" json:"mean"`
	Volatility float64 `yaml:"volatility" json:"volatility"`
}

// RecoveriesParams mirrors lob.RecoveryParams for YAML/JSON.
type RecoveriesParams struct {
	Salvage     RecoveryTypeParams `yaml:"salvage" json:"salvage"`
	Subrogation RecoveryTypeParams `yaml:"subrogation" json:"subrogation"`
}

// RecoveryTypeParams mirrors lob.RecoveryTypeParams for YAML/JSON.
type RecoveryTypeParams struct {
	Probability   float64 `yaml:"probability" json:"probability"`
	MeanShare     float64 `yaml:"mean_share" json:"mean_share"`
	Concentration float64 `yaml:"concentration" json:"concentration"`
	LagMedianDays float64 `yaml:"lag_median_days" json:"lag_median_days"`
	LagSigma      float64 `yaml:"lag_sigma" json:"lag_sigma"`
}

// ReopeningParams mirrors lob.ReopeningParams for YAML/JSON.
type ReopeningParams struct {
	Probability    float64 `yaml:"probability" json:"probability"`
	EstimateFactor float64 `yaml:"estimate_factor" json:"estimate_factor"`
	EstimateSigma  float64 `yaml:"estimate_sigma" json:"estimate_sigma"`
	LagMedianDays  float64 `yaml:"lag_median_days" json:"lag_median_days"`
	LagSigma       float64 `yaml:"lag_sigma" json:"lag_sigma"`
}

// SeverityParams mirrors lob.SeverityParams for YAML/JSON.
type SeverityParams struct {
	Kind           string  `yaml:"kind" json:"kind"`
	MedianFraction float64 `yaml:"median_fraction" json:"median_fraction"`
	Sigma          float64 `yaml:"sigma" json:"sigma"`
	Median         float64 `yaml:"median" json:"median"`
	Scale          float64 `yaml:"scale" json:"scale"`
	Alpha          float64 `yaml:"alpha" json:"alpha"`
}

// ReportLagParams mirrors lob.ReportLagParams for YAML/JSON.
type ReportLagParams struct {
	Median float64 `yaml:"median" json:"median"`
	Sigma  float64 `yaml:"sigma" json:"sigma"`
}

// CloseLagParams mirrors lob.CloseLagParams for YAML/JSON.
type CloseLagParams struct {
	Shape          float64 `yaml:"shape" json:"shape"`
	MeanDays       float64 `yaml:"mean_days" json:"mean_days"`
	SizeReference  float64 `yaml:"size_reference" json:"size_reference"`
	SizeElasticity float64 `yaml:"size_elasticity" json:"size_elasticity"`
	RiskLoading    float64 `yaml:"risk_loading" json:"risk_loading"`
}

// SettlementParams mirrors lob.SettlementParams for YAML/JSON.
type SettlementParams struct {
	LumpSumProbability float64 `yaml:"lump_sum_probability" json:"lump_sum_probability"`
	Share              float64 `yaml:"share" json:"share"`
	Concentration      float64 `yaml:"concentration" json:"concentration"`
}

// RunoffParams mirrors lob.RunoffParams for YAML/JSON.
type RunoffParams struct {
	CaseAdequacyMean  float64 `yaml:"case_adequacy_mean" json:"case_adequacy_mean"`
	CaseAdequacySigma float64 `yaml:"case_adequacy_sigma" json:"case_adequacy_sigma"`
	PaymentsPerYear   float64 `yaml:"payments_per_year" json:"payments_per_year"`
	Concentration     float64 `yaml:"concentration" json:"concentration"`
	MinPayment        float64 `yaml:"min_payment" json:"min_payment"`
	PaymentDelayDays  float64 `yaml:"payment_delay_days" json:"payment_delay_days"`
	RevisionsPerYear  float64 `yaml:"revisions_per_year" json:"revisions_per_year"`
	RevisionSigma     float64 `yaml:"revision_sigma" json:"revision_sigma"`
}

// SeasonalHolidayParams mirrors lob.SeasonalHolidayParams for YAML/JSON.
type SeasonalHolidayParams struct {
	Hemisphere   string  `yaml:"hemisphere" json:"hemisphere"`
	ReportShare  float64 `yaml:"report_share" json:"report_share"`
	PaymentShare float64 `yaml:"payment_share" json:"payment_share"`
}

// BusinessDayParams mirrors lob.BusinessDayParams for YAML/JSON.
type BusinessDayParams struct {
	Calendar    string `yaml:"calendar" json:"calendar"`
	RollReports bool   `yaml:"roll_reports" json:"roll_reports"`
}

func decode(r io.Reader) (LOBParams, error) {
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	var dto LOBParams
	if err := dec.Decode(&dto); err != nil {
		return LOBParams{}, fmt.Errorf("parsing config: %w", err)
	}
	return dto, nil
}

// Load reads a line of business definition from YAML and validates it.
func Load(r io.Reader) (lob.LineOfBusiness, error) {
	dto, err := decode(r)
	if err != nil {
		return lob.LineOfBusiness{}, err
	}
	l := dto.ToDomain()
	if err := l.Validate(); err != nil {
		return lob.LineOfBusiness{}, fmt.Errorf("invalid config: %w", err)
	}
	return l, nil
}

// PresetInfo identifies one embedded line of business preset and describes
// it to someone choosing between them. The descriptions carry no parameter
// values the UI can read from the preset itself, so they cannot go stale.
type PresetInfo struct {
	ID   string
	Name string
	// Summary says what the book is.
	Summary string
	// Market says whose currency, calendar and policy terms it uses.
	Market string
	// Basis says which parameters were calibrated to data and which are
	// judgement.
	Basis string
}

const usMarket = "US dollars, US federal holidays and US-style liability limits. The book is illustrative: it is not an industry average or any insurer's data."

// New presets are registered here and in presetYAML; the UI picks them up
// with no further changes.
var presetInfos = []PresetInfo{
	{
		ID:      "motor-personal",
		Name:    "Personal motor (illustrative, US)",
		Summary: "A whole personal motor book, one vehicle per policy: own damage, weather, third-party property damage and third-party injury.",
		Market:  usMarket,
		Basis:   "Third-party settlement lags and injury's opening reserves were calibrated so that liability develops like US private passenger auto liability in Schedule P, 1998-2007. Claim frequencies and sizes, and everything about own damage and weather, are judgement.",
	},
	{
		ID:      "motor-commercial",
		Name:    "Commercial motor fleet (illustrative, US)",
		Summary: "A whole commercial motor book written as fleets, one policy per vehicle: own damage, weather, third-party property damage and third-party injury.",
		Market:  usMarket,
		Basis:   "Third-party settlement lags, injury's opening reserves and the target loss ratio were calibrated to US commercial auto liability in Schedule P, 1998-2007. Claim frequencies and sizes, and everything about own damage and weather, are judgement.",
	},
	{
		ID:      "motor-injury-surge",
		Name:    "Injury surge demo",
		Summary: "The personal motor book with a surge in third-party injury claims that premium does not allow for. It shows why reserving by peril beats reserving by size. The surge builds over the 12 months before the run's last 12 months and holds to the end, so run at least 24 months.",
		Market:  usMarket,
		Basis:   "A scenario, not a typical book. Claims inflation, pricing inflation and the summer holiday are off, weather falls all year, and own damage, property damage and weather settle more slowly than in the personal motor preset.",
	},
}

var presetYAML = map[string][]byte{
	"motor-personal":     motorPersonalYAML,
	"motor-commercial":   motorCommercialYAML,
	"motor-injury-surge": motorInjurySurgeYAML,
}

// Presets lists the embedded presets in display order.
func Presets() []PresetInfo {
	return slices.Clone(presetInfos)
}

// PresetIDs lists the embedded presets' IDs in display order.
func PresetIDs() []string {
	ids := make([]string, len(presetInfos))
	for i, p := range presetInfos {
		ids[i] = p.ID
	}
	return ids
}

// unknownPreset names the presets there are, since the ID is typed by hand
// on the command line.
func unknownPreset(id string) error {
	return fmt.Errorf("unknown preset %q; choose from %s", id, strings.Join(PresetIDs(), ", "))
}

// PresetParams returns a preset's raw parameter set, e.g. to prefill an editor.
func PresetParams(id string) (LOBParams, error) {
	b, ok := presetYAML[id]
	if !ok {
		return LOBParams{}, unknownPreset(id)
	}
	return decode(bytes.NewReader(b))
}

// Preset returns an embedded preset as a validated domain object.
func Preset(id string) (lob.LineOfBusiness, error) {
	b, ok := presetYAML[id]
	if !ok {
		return lob.LineOfBusiness{}, unknownPreset(id)
	}
	return Load(bytes.NewReader(b))
}

// LoadFile loads a line of business definition from a YAML file.
func LoadFile(path string) (lob.LineOfBusiness, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return lob.LineOfBusiness{}, fmt.Errorf("opening config: %w", err)
	}
	return Load(bytes.NewReader(b))
}

// MotorPersonal returns the embedded personal motor preset.
func MotorPersonal() (lob.LineOfBusiness, error) {
	return Load(bytes.NewReader(motorPersonalYAML))
}

func (d LOBParams) ToDomain() lob.LineOfBusiness {
	excesses := make([]lob.ExcessChoice, len(d.Book.ExcessChoices))
	for i, e := range d.Book.ExcessChoices {
		excesses[i] = lob.ExcessChoice{Value: e.Value, Weight: e.Weight}
	}
	pricingSections := make([]lob.PricingSectionParams, len(d.Pricing.Sections))
	for i, sec := range d.Pricing.Sections {
		pricingSections[i] = lob.PricingSectionParams{
			Name:          sec.Name,
			BaseFrequency: sec.BaseFrequency,
			Severity:      sec.Severity.toDomain(),
			Limit:         sec.Limit,
			NoExcess:      sec.NoExcess,
			Events:        lob.PricingEventParams{PerYear: sec.Events.PerYear, HitShare: sec.Events.HitShare},
		}
	}
	sections := make([]lob.SectionParams, len(d.Claims.Sections))
	for i, sec := range d.Claims.Sections {
		sections[i] = lob.SectionParams{
			CaseAdequacyMean: sec.CaseAdequacyMean,
			Name:             sec.Name,
			BaseFrequency:    sec.BaseFrequency,
			Severity:         sec.Severity.toDomain(),
			Limit:            sec.Limit,
			NoExcess:         sec.NoExcess,
			ReportLag: lob.ReportLagParams{
				Median: sec.ReportLag.Median,
				Sigma:  sec.ReportLag.Sigma,
			},
			CloseLag: lob.CloseLagParams{
				Shape:          sec.CloseLag.Shape,
				MeanDays:       sec.CloseLag.MeanDays,
				SizeReference:  sec.CloseLag.SizeReference,
				SizeElasticity: sec.CloseLag.SizeElasticity,
				RiskLoading:    sec.CloseLag.RiskLoading,
			},
			Settlement: lob.SettlementParams{
				LumpSumProbability: sec.Settlement.LumpSumProbability,
				Share:              sec.Settlement.Share,
				Concentration:      sec.Settlement.Concentration,
			},
			Recoveries:    sec.Recoveries,
			NoSubrogation: sec.NoSubrogation,
			Events: lob.EventParams{
				PerYear:          sec.Events.PerYear,
				HitShare:         sec.Events.HitShare,
				DurationDays:     sec.Events.DurationDays,
				SeasonStartMonth: sec.Events.SeasonStartMonth,
				SeasonMonths:     sec.Events.SeasonMonths,
			},
		}
	}
	var changes []lob.Change
	for _, c := range d.ChangesOverTime {
		changes = append(changes, lob.Change{
			Target:          c.Target,
			Factor:          c.Factor,
			From:            c.From,
			MonthsBeforeEnd: c.MonthsBeforeEnd,
			OverMonths:      c.OverMonths,
		})
	}
	return lob.LineOfBusiness{
		ChangesOverTime:  changes,
		Name:             d.Name,
		PremiumReporting: lob.PremiumReportingParams(d.PremiumReporting),
		Book: lob.BookParams{
			AnnualBinders:       d.Book.AnnualBinders,
			GrowthFactor:        d.Book.GrowthFactor,
			SizeVolatility:      d.Book.SizeVolatility,
			Spread:              d.Book.Spread,
			SumInsuredMedian:    d.Book.SumInsuredMedian,
			SumInsuredInflation: d.Book.SumInsuredInflation,
			ExcessChoices:       excesses,
			Fleet: lob.FleetParams{
				Size:            lob.FleetSizeParams{Median: d.Book.Fleet.Size.Median, Sigma: d.Book.Fleet.Size.Sigma},
				SumInsuredSigma: d.Book.Fleet.SumInsuredSigma,
				RiskSpread:      d.Book.Fleet.RiskSpread,
			},
		},
		Pricing: lob.PricingParams{
			TargetLossRatio:      d.Pricing.TargetLossRatio,
			AdequacyVolatility:   d.Pricing.AdequacyVolatility,
			Sections:             pricingSections,
			NilProbability:       d.Pricing.NilProbability,
			ReopenProbability:    d.Pricing.ReopenProbability,
			ReopenEstimateFactor: d.Pricing.ReopenEstimateFactor,
			InflationMean:        d.Pricing.InflationMean,
		},
		Claims: lob.ClaimParams{
			Sections: sections,
			Inflation: lob.InflationParams{
				Mean:       d.Claims.Inflation.Mean,
				Volatility: d.Claims.Inflation.Volatility,
			},
			NilProbability: d.Claims.NilProbability,
			Recoveries: lob.RecoveryParams{
				Salvage:     d.Claims.Recoveries.Salvage.toDomain(),
				Subrogation: d.Claims.Recoveries.Subrogation.toDomain(),
			},
			Reopening: lob.ReopeningParams{
				Probability:    d.Claims.Reopening.Probability,
				EstimateFactor: d.Claims.Reopening.EstimateFactor,
				EstimateSigma:  d.Claims.Reopening.EstimateSigma,
				LagMedianDays:  d.Claims.Reopening.LagMedianDays,
				LagSigma:       d.Claims.Reopening.LagSigma,
			},
		},
		Runoff: lob.RunoffParams{
			CaseAdequacyMean:  d.Runoff.CaseAdequacyMean,
			CaseAdequacySigma: d.Runoff.CaseAdequacySigma,
			PaymentsPerYear:   d.Runoff.PaymentsPerYear,
			Concentration:     d.Runoff.Concentration,
			MinPayment:        d.Runoff.MinPayment,
			PaymentDelayDays:  d.Runoff.PaymentDelayDays,
			RevisionsPerYear:  d.Runoff.RevisionsPerYear,
			RevisionSigma:     d.Runoff.RevisionSigma,
		},
		SeasonalHoliday: lob.SeasonalHolidayParams{
			Hemisphere:   lob.Hemisphere(d.SeasonalHoliday.Hemisphere),
			ReportShare:  d.SeasonalHoliday.ReportShare,
			PaymentShare: d.SeasonalHoliday.PaymentShare,
		},
		BusinessDays: lob.BusinessDayParams{
			Calendar:    d.BusinessDays.Calendar,
			RollReports: d.BusinessDays.RollReports,
		},
	}
}

func (s SeverityParams) toDomain() lob.SeverityParams {
	return lob.SeverityParams{
		Kind:           lob.SeverityKind(s.Kind),
		MedianFraction: s.MedianFraction,
		Sigma:          s.Sigma,
		Median:         s.Median,
		Scale:          s.Scale,
		Alpha:          s.Alpha,
	}
}

func (r RecoveryTypeParams) toDomain() lob.RecoveryTypeParams {
	return lob.RecoveryTypeParams{
		Probability:   r.Probability,
		MeanShare:     r.MeanShare,
		Concentration: r.Concentration,
		LagMedianDays: r.LagMedianDays,
		LagSigma:      r.LagSigma,
	}
}
