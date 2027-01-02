// Package policy simulates the policy book: the exposure that claims arise
// from.
package policy

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/le-marais/claimsgen/internal/domain/lob"
	"github.com/le-marais/claimsgen/internal/domain/shared"
)

// Policy is one 12-month motor policy covering one vehicle. On a fleet book
// it is one vehicle on a fleet's contract, sharing the fleet's cover dates and
// excess.
type Policy struct {
	BinderID   int
	BinderYear int
	ID         int
	// FleetID is the fleet the vehicle is on. Without a fleet book every
	// policy is its own fleet, and FleetID equals ID.
	FleetID    int
	CoverStart shared.Date
	CoverEnd   shared.Date
	SumInsured shared.Money
	Excess     shared.Money
	RiskFactor float64
	Premium    shared.Money
	// BaseSumInsured is the sum insured in start-year dollars: SumInsured
	// deflated by the book's sum-insured drift to the policy's underwriting
	// year. Own-damage severity is sized off it, so the claim stage reads a
	// self-describing field instead of needing the book's drift rate. Never
	// written to CSV.
	BaseSumInsured float64
	// SectionPremiums splits Premium by section of cover, in the order of the
	// line of business's sections, each priced the same way on that section's
	// expected loss. The realism gate scores a section's claims against its
	// premium. Never written to CSV.
	SectionPremiums []shared.Money
	// Key is the random stream label of a policy added by a change to the
	// policies written: its year and its place among the year's added
	// fleets, and on a fleet book its place on the fleet. It is empty for a
	// usual policy, one the run writes with no change. An added policy's ID
	// depends on the size of the change and its Key does not. Never written to
	// CSV.
	Key string
}

// StreamKey labels the policy's claims stream: its Key, or its ID for a usual
// policy.
func (p Policy) StreamKey() string {
	if p.Key != "" {
		return p.Key
	}
	return fmt.Sprint(p.ID)
}

// BookSimulator generates the policy book for a run.
type BookSimulator struct {
	book    lob.BookParams
	pricing lob.PricingParams
	written *shared.Schedule // nil means no change
}

// NewBookSimulator builds a book simulator from the book and pricing
// parameters; pricing parameters drive premium (independent of the claims
// model that generates experience).
func NewBookSimulator(book lob.BookParams, pricing lob.PricingParams) *BookSimulator {
	return &BookSimulator{book: book, pricing: pricing}
}

// WithSchedule sets the daily multiplier on the policies written. The default,
// nil, is no change.
func (s *BookSimulator) WithSchedule(written *shared.Schedule) *BookSimulator {
	s.written = written
	return s
}

// Simulate produces the book. With a schedule it is the usual book, the one
// written with no change, less the policies dropped where the level is below
// 1, plus those added where it is above. The usual book is simulated in full
// first and takes the same draws whatever the schedule, so the policies kept
// have the IDs and details they have without it. Added policies come after all
// the usual ones, with IDs running on from the last of them, dropped or not.
func (s *BookSimulator) Simulate(src shared.RandomSource, startYear, years, initialSize int) []Policy {
	book, written := s.simulateUsual(src, startYear, years, initialSize)
	if s.written == nil {
		return book
	}
	last := book[len(book)-1]
	return s.add(src, s.thin(src, book), written, last)
}

// simulateUsual produces the usual book: policies written over the given
// calendar years, plus a warm-up underwriting year before the first. The warm-up
// year's policies are in force when the run window opens, so the first
// accident year has a full book behind it rather than one ramping up from
// nothing (MR-6); the claim stage keeps only their in-window occurrences. It
// is sized initialSize / GrowthFactor, with no noise, so initialSize stays the
// size of the first window year.
//
// A year's size is a number of fleets; without a fleet book each fleet is one
// policy. Each later year's size is the previous year's size times the growth
// factor times a mean-1 lognormal noise, so the book trends upward but can
// shrink in individual years. Each year's policies are priced to that year's
// target loss ratio: the pricing target times mean-1 lognormal noise of sigma
// AdequacyVolatility, drawn on its own sub-stream so the knob never moves any
// other draw. The underwriting years are returned with the book.
func (s *BookSimulator) simulateUsual(src shared.RandomSource, startYear, years, initialSize int) ([]Policy, []underwritingYear) {
	sizeSrc := src.Split("book-size")
	adequacySrc := src.Split("pricing-adequacy")
	var book []Policy
	var written []underwritingYear
	size := warmUpSize(s.book, initialSize)
	fleetID := 0
	for y := -1; y < years; y++ {
		switch {
		case y == 0:
			size = initialSize
		case y > 0:
			noise := shared.MeanOneLogNormal(sizeSrc, s.book.SizeVolatility)
			size = int(math.Round(float64(size) * s.book.GrowthFactor * noise))
			if size < 1 {
				size = 1
			}
		}
		uw := underwritingYear{
			startYear: startYear,
			year:      startYear + y,
			size:      size,
			lossRatio: s.pricing.TargetLossRatio * shared.MeanOneLogNormal(adequacySrc, s.pricing.AdequacyVolatility),
			medianSI:  s.book.SumInsuredMedian * math.Pow(s.book.SumInsuredInflation, float64(y)),
			siDrift:   math.Pow(s.book.SumInsuredInflation, float64(y)),
		}
		written = append(written, uw)
		for i := 0; i < size; i++ {
			fleetID++
			if s.book.Fleet.Enabled() {
				fleetSrc := src.Split(fmt.Sprintf("fleet-%d", fleetID))
				start := drawStart(fleetSrc, uw.year)
				book = s.simulateFleet(src, fleetSrc, book, len(book)+1, fleetID, start, "", uw)
				continue
			}
			policySrc := src.Split(fmt.Sprintf("policy-%d", fleetID))
			book = append(book, s.simulatePolicy(policySrc, fleetID, drawStart(policySrc, uw.year), uw))
		}
	}
	return book, written
}

// thin drops usual fleets where the level is below 1: each is kept with a
// chance equal to the level on its start date, by a draw from its own stream.
// A fleet's vehicles share its start date and are kept or dropped together.
// Dropped policies leave gaps in the IDs.
func (s *BookSimulator) thin(src shared.RandomSource, book []Policy) []Policy {
	fleetID, kept := 0, true // fleet IDs start at 1
	return slices.DeleteFunc(book, func(p Policy) bool {
		if p.FleetID != fleetID {
			fleetID = p.FleetID
			factor := s.written.Factor(p.CoverStart)
			kept = factor >= 1 || src.Split(fmt.Sprintf("kept-%d", fleetID)).Uniform() < factor
		}
		return !kept
	})
}

// add writes the extra fleets where the level is above 1: each year, its
// usual size times the mean increase over its days, with start dates in
// proportion to the increase. last is the last usual policy simulated, which
// the added IDs follow. Each added fleet draws from a stream named by its year
// and its place in it, so a larger change of the same shape adds the same
// fleets and then more.
func (s *BookSimulator) add(src shared.RandomSource, book []Policy, written []underwritingYear, last Policy) []Policy {
	id, fleetID := last.ID, last.FleetID
	for _, uw := range written {
		increase := s.increaseIn(uw.year)
		count := increase.count(uw.size)
		for k := 1; k <= count; k++ {
			key := fmt.Sprintf("added-%d-%d", uw.year, k)
			keySrc := src.Split(key)
			start := increase.pick(keySrc.Uniform())
			fleetID++
			if s.book.Fleet.Enabled() {
				before := len(book)
				book = s.simulateFleet(src, keySrc, book, id+1, fleetID, start, key, uw)
				id += len(book) - before
				continue
			}
			id++
			p := s.simulatePolicy(keySrc, id, start, uw)
			p.Key = key
			book = append(book, p)
		}
	}
	return book
}

// increase is how far the level is above 1 on each day of a year, summed from
// the year's first day.
type increase struct {
	first      shared.Date
	cumulative []float64
}

func (s *BookSimulator) increaseIn(year int) increase {
	first, days := yearDays(year)
	x := increase{first: first, cumulative: make([]float64, days)}
	total := 0.0
	for d := range x.cumulative {
		total += math.Max(s.written.Factor(first.AddDays(d))-1, 0)
		x.cumulative[d] = total
	}
	return x
}

func (x increase) total() float64 { return x.cumulative[len(x.cumulative)-1] }

// count is the number of fleets added to a year of the given usual size.
func (x increase) count(size int) int {
	return int(math.Round(float64(size) * x.total() / float64(len(x.cumulative))))
}

// pick maps a uniform u in [0, 1) to a day, weighted by its increase. A day
// with no increase is never picked.
func (x increase) pick(u float64) shared.Date {
	target := u * x.total()
	day := sort.Search(len(x.cumulative), func(d int) bool { return x.cumulative[d] > target })
	// Rounding can put the target on the total: clamp to the last day with an
	// increase, the first to reach it.
	day = min(day, sort.SearchFloat64s(x.cumulative, x.total()))
	return x.first.AddDays(day)
}

// WrittenFor keeps the policies of a book that a run of the period holds:
// those whose cover starts from 12 months before the period to its end. Cover
// is 365 days, so no policy starting earlier or later can be in force in it,
// though one starting on the first kept day can end before the period starts.
// The book is simulated in whole calendar years, so a period starting or ending
// mid-year leaves some out. The rest keep their order and IDs, so the IDs need
// not start at 1 or run without gaps.
func WrittenFor(book []Policy, p shared.Period) []Policy {
	first, last := p.From.Add(-12).Start(), p.To.End()
	var kept []Policy
	for _, pol := range book {
		if !pol.CoverStart.Before(first) && !pol.CoverStart.After(last) {
			kept = append(kept, pol)
		}
	}
	return kept
}

// underwritingYear is what every policy written in one underwriting year
// shares.
type underwritingYear struct {
	startYear, year int
	// size is the number of fleets the usual book writes in the year.
	size int
	// lossRatio is the target loss ratio the year's policies are priced to.
	lossRatio float64
	// medianSI is the book's median sum insured, drifted to the year, and
	// siDrift the drift.
	medianSI, siDrift float64
}

// warmUpSize is the size of the warm-up underwriting year: the first window
// year's size with one year of growth taken off, at least one policy. A
// non-positive growth factor, which validation rejects but ProjectedSize may
// see first, takes nothing off.
func warmUpSize(book lob.BookParams, initialSize int) int {
	if !(book.GrowthFactor > 0) {
		return max(1, initialSize)
	}
	return max(1, int(math.Round(float64(initialSize)/book.GrowthFactor)))
}

// ProjectedSize is about the number of policies a run would write if every
// year's size noise came out at its mean of 1: the warm-up year plus the
// initial size compounded by the growth factor, summed over the years, times
// the expected vehicles per fleet on a fleet book. The written schedule, nil
// for no change, multiplies each year by its mean level over the year's days,
// after growth, so a change does not compound. It mirrors the growth rule in
// Simulate and lets a caller size a run before paying for it. The result is
// a float64 because a large growth factor over many years overflows an int
// long before the run would ever finish.
func ProjectedSize(book lob.BookParams, startYear, years, initialSize int, written *shared.Schedule) float64 {
	level := func(year int) float64 {
		if written == nil {
			return 1
		}
		first, days := yearDays(year)
		return written.Sum(first, days) / float64(days)
	}
	total, size := float64(warmUpSize(book, initialSize))*level(startYear-1), float64(initialSize)
	for y := 0; y < years; y++ {
		if y > 0 {
			size = math.Max(size*book.GrowthFactor, 1) // Simulate floors each year at 1
		}
		total += size * level(startYear+y)
	}
	return total * book.Fleet.ExpectedSize()
}

// simulatePolicy draws a policy that is a fleet of one, from its own stream:
// sum insured, risk factor and excess, in that order, after the caller has
// drawn its cover start from the same stream.
func (s *BookSimulator) simulatePolicy(src shared.RandomSource, id int, start shared.Date, uw underwritingYear) Policy {
	var binderID, binderYear int
	if s.book.AnnualBinders {
		attach := src.Split("binder-attachment")
		b := annualBinder(uw.year, 1+int(attach.Uniform()*Coverholders))
		start = b.Inception.AddDays(int(attach.Uniform() * float64(shared.DaysBetween(b.Inception, b.Expiry)+1)))
		binderID, binderYear = b.ID, b.YearOfAccount
	}
	sumInsured, riskFactor := s.drawVehicle(src, uw.medianSI, 1)
	excess := s.drawExcess(src)
	p := s.price(id, id, start, sumInsured, riskFactor, excess, uw)
	p.BinderID, p.BinderYear = binderID, binderYear
	return p
}

// simulateFleet writes one fleet's vehicles onto the book, with policy IDs
// from firstID. The fleet draws what its vehicles share from its own stream,
// fleetSrc, in a fixed order: cover start, which the caller has drawn, excess,
// vehicle count, median vehicle sum insured and risk factor. Each vehicle then
// draws its own sum insured and risk factor around the fleet's from its policy
// stream, a split of src, so the fleet sets the level and the book's spread is
// what is left between its vehicles. A usual vehicle's stream is named by its
// policy ID, and an added fleet's by the fleet's key and its place on it.
func (s *BookSimulator) simulateFleet(src, fleetSrc shared.RandomSource, book []Policy, firstID, fleetID int, start shared.Date, fleetKey string, uw underwritingYear) []Policy {
	f := s.book.Fleet
	excess := s.drawExcess(fleetSrc)
	vehicles := max(1, int(math.Round(fleetSrc.LogNormal(math.Log(f.Size.Median), f.Size.Sigma))))
	medianSI := uw.medianSI * fleetSrc.LogNormal(0, f.SumInsuredSigma)
	risk := 1.0
	if f.RiskSpread > 0 {
		risk = meanOneGamma(fleetSrc, f.RiskSpread)
	}
	for v := range vehicles {
		id := firstID + v
		key, label := "", fmt.Sprintf("policy-%d", id)
		if fleetKey != "" {
			key = fmt.Sprintf("%s-%d", fleetKey, v+1)
			label = key
		}
		sumInsured, riskFactor := s.drawVehicle(src.Split(label), medianSI, risk)
		p := s.price(id, fleetID, start, sumInsured, riskFactor, excess, uw)
		p.Key = key
		book = append(book, p)
	}
	return book
}

// drawStart draws a cover start uniformly through the year.
func drawStart(src shared.RandomSource, year int) shared.Date {
	first, days := yearDays(year)
	return first.AddDays(int(src.Uniform() * float64(days)))
}

// yearDays is a calendar year's first day and its number of days.
func yearDays(year int) (first shared.Date, days int) {
	first = shared.NewDate(year, time.January, 1)
	return first, shared.DaysBetween(first, shared.NewDate(year+1, time.January, 1))
}

// drawVehicle draws a vehicle's sum insured, lognormal around medianSI with
// sigma Spread, and its risk factor, a mean-one gamma with standard deviation
// Spread scaled by the fleet's risk factor.
func (s *BookSimulator) drawVehicle(src shared.RandomSource, medianSI, fleetRisk float64) (sumInsured, riskFactor float64) {
	sumInsured = src.LogNormal(math.Log(medianSI), s.book.Spread)
	return sumInsured, fleetRisk * meanOneGamma(src, s.book.Spread)
}

// meanOneGamma draws a gamma with mean 1 and the given standard deviation.
func meanOneGamma(src shared.RandomSource, sd float64) float64 {
	sd2 := sd * sd
	return src.Gamma(1/sd2, sd2)
}

// price prices one vehicle to its underwriting year's target loss ratio.
func (s *BookSimulator) price(id, fleetID int, start shared.Date, sumInsured, riskFactor, excess float64, uw underwritingYear) Policy {
	// Trend the assumed loss cost to the middle of the cover, where the
	// average claim occurs, on the same time axis as the claims inflation
	// index (MR-3).
	midCover := start.AddDays(182)
	inflation := math.Pow(s.pricing.InflationMean, shared.TrendYears(midCover, uw.startYear))

	total := 0.0
	sections := make([]shared.Money, len(s.pricing.Sections))
	for i := range sections {
		loss := s.pricing.ExpectedSectionLoss(i, sumInsured, excess, riskFactor, inflation, uw.siDrift)
		total += loss
		sections[i] = shared.FromDollars(loss / uw.lossRatio)
	}

	return Policy{
		ID:         id,
		FleetID:    fleetID,
		CoverStart: start,
		CoverEnd:   start.AddDays(364),
		SumInsured: shared.FromDollars(sumInsured),

		BaseSumInsured: shared.FromDollars(sumInsured).Dollars() / uw.siDrift,
		Excess:         shared.FromDollars(excess),
		RiskFactor:     riskFactor,
		Premium:        shared.FromDollars(total / uw.lossRatio),

		SectionPremiums: sections,
	}
}

func (s *BookSimulator) drawExcess(src shared.RandomSource) float64 {
	total := 0.0
	for _, c := range s.book.ExcessChoices {
		total += c.Weight
	}
	u := src.Uniform() * total
	for _, c := range s.book.ExcessChoices {
		u -= c.Weight
		if u < 0 {
			return c.Value
		}
	}
	return s.book.ExcessChoices[len(s.book.ExcessChoices)-1].Value
}
