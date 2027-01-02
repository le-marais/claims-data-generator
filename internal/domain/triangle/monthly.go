package triangle

import (
	"fmt"
	"time"

	"github.com/le-marais/claimsgen/internal/domain/claim"
	"github.com/le-marais/claimsgen/internal/domain/policy"
	"github.com/le-marais/claimsgen/internal/domain/premium"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/transaction"
)

// Measure names one of the quantities a triangle carries.
type Measure int

const (
	MeasurePaid            Measure = iota // payments, gross of recoveries
	MeasurePaidNet                        // payments net of salvage and subrogation
	MeasureIncurred                       // gross case movements plus net paid
	MeasureReported                       // claim counts, by report month
	MeasureDeclaredPremium                // actual declared premium in dollars
)

// MonthlyGrid holds incremental monthly triangles: row o is origin month
// StartMonth.Add(o), and slice index d holds development period d+1, so index
// 0 is development period 1 - the origin month itself. Every row is DevPeriods
// wide.
//
// Cells are incremental, not cumulative: a cell is the movement in that
// development month. Increments sum, so any coarser origin or development
// grain is a plain sum over cells (see Coarsen) and a cumulative view is a
// running sum along a row.
type MonthlyGrid struct {
	DeclaredPremiumCents [][]int64
	Basis                OriginBasis
	StartMonth           shared.Month
	DevPeriods           int
	Paid                 [][]float64
	PaidNet              [][]float64
	Incurred             [][]float64
	Reported             [][]int
	// ValuationMonths is the number of calendar months from StartMonth that
	// have been observed, for a grid cut at a valuation date (see
	// ObservedBy), and zero for a fully developed one.
	ValuationMonths int
}

// ObservedBy cuts the grid at the end of a month: origin months after it are
// dropped, and cells after its diagonal are zeroed and no longer part of the
// triangle (see RowPeriods). The rectangle is as wide as the oldest origin is
// old, so its width says nothing about later development. month must not
// precede StartMonth.
func (g MonthlyGrid) ObservedBy(month shared.Month) MonthlyGrid {
	months := shared.MonthsBetween(g.StartMonth, month) + 1
	origins := min(g.Origins(), months)
	out := MonthlyGrid{
		Basis:           g.Basis,
		StartMonth:      g.StartMonth,
		DevPeriods:      months,
		Paid:            newFloatCells(origins, months),
		PaidNet:         newFloatCells(origins, months),
		Incurred:        newFloatCells(origins, months),
		Reported:        newIntCells(origins, months),
		ValuationMonths: months,
	}
	for o := range origins {
		n := min(out.RowPeriods(o), g.DevPeriods)
		copy(out.Paid[o][:n], g.Paid[o])
		copy(out.PaidNet[o][:n], g.PaidNet[o])
		copy(out.Incurred[o][:n], g.Incurred[o])
		copy(out.Reported[o][:n], g.Reported[o])
	}
	return out
}

// RowPeriods is the number of development periods origin row o holds: all of
// them in a fully developed grid, and those up to the valuation month in one
// cut at a valuation date.
func (g MonthlyGrid) RowPeriods(o int) int {
	if g.ValuationMonths == 0 {
		return g.DevPeriods
	}
	return g.ValuationMonths - o
}

// Cells counts the grid's cells (see RowPeriods).
func (g MonthlyGrid) Cells() int {
	n := 0
	for o := range g.Origins() {
		n += g.RowPeriods(o)
	}
	return n
}

// Origins returns the number of origin months in the grid.
func (g MonthlyGrid) Origins() int { return len(g.Paid) }

// Cell reads one cell with a 1-based development period. Reported counts
// convert to float64. Indices outside the grid read as zero.
func (g MonthlyGrid) Cell(m Measure, origin, dev int) float64 {
	if m == MeasureDeclaredPremium {
		if origin < 0 || origin >= len(g.DeclaredPremiumCents) || dev < 1 || dev > len(g.DeclaredPremiumCents[origin]) {
			return 0
		}
		return float64(g.DeclaredPremiumCents[origin][dev-1]) / 100
	}
	if m == MeasureReported {
		if origin < 0 || origin >= len(g.Reported) || dev < 1 || dev > len(g.Reported[origin]) {
			return 0
		}
		return float64(g.Reported[origin][dev-1])
	}
	var cells [][]float64
	switch m {
	case MeasurePaidNet:
		cells = g.PaidNet
	case MeasureIncurred:
		cells = g.Incurred
	default:
		cells = g.Paid
	}
	if origin < 0 || origin >= len(cells) || dev < 1 || dev > len(cells[origin]) {
		return 0
	}
	return cells[origin][dev-1]
}

// BuildMonthlyGrid aggregates a dataset into incremental monthly triangles.
// originMonths origin months are keyed from startMonth; a claim whose origin
// falls outside that span is skipped, along with all of its movements.
//
// Development runs to full runoff: DevPeriods is the widest development period
// any in-span claim reaches, so no movement is dropped, including development
// after the run window ends. ObservedBy cuts the grid at a valuation date.
func BuildMonthlyGrid(
	policies []policy.Policy,
	claims []claim.Claim,
	txs []transaction.Transaction,
	startMonth shared.Month,
	originMonths int,
	basis OriginBasis,
	declarations ...premium.Declaration,
) (MonthlyGrid, error) {
	if err := basis.Validate(); err != nil {
		return MonthlyGrid{}, err
	}
	if originMonths < 1 {
		return MonthlyGrid{}, fmt.Errorf("origin months: must be at least 1, got %d", originMonths)
	}
	rows, err := originRows(policies, claims, basis, startMonth, originMonths)
	if err != nil {
		return MonthlyGrid{}, err
	}

	// Pass one sizes the rectangle: the widest development period reached by
	// any movement of any in-span claim, floored at one column.
	devPeriods := 1
	widen := func(claimID int, event shared.Month) {
		row, ok := rows[claimID]
		if !ok {
			return
		}
		if d := devPeriod(startMonth, row, event); d > devPeriods {
			devPeriods = d
		}
	}
	for _, c := range claims {
		widen(c.ID, c.ReportDate().Month())
	}
	for _, tx := range txs {
		widen(tx.ClaimID, tx.Date.Month())
	}

	binderOrigins := map[int]int{}
	if basis == BinderYear {
		for _, p := range policies {
			if p.BinderID == 0 {
				return MonthlyGrid{}, fmt.Errorf("policy %d has no binder", p.ID)
			}
			binderOrigins[p.BinderID] = shared.MonthsBetween(startMonth, shared.NewMonth(p.BinderYear, time.January))
		}
		for _, decl := range declarations {
			row, ok := binderOrigins[decl.BinderID]
			if !ok {
				return MonthlyGrid{}, fmt.Errorf("declaration %d has unknown binder %d", decl.ID, decl.BinderID)
			}
			if row >= 0 && row < originMonths {
				devPeriods = max(devPeriods, devPeriod(startMonth, row, decl.Processed.Month()))
			}
		}
	}
	g := MonthlyGrid{
		Basis:      basis,
		StartMonth: startMonth,
		DevPeriods: devPeriods,
		Paid:       newFloatCells(originMonths, devPeriods),
		PaidNet:    newFloatCells(originMonths, devPeriods),
		Incurred:   newFloatCells(originMonths, devPeriods),
		Reported:   newIntCells(originMonths, devPeriods),
	}

	if basis == BinderYear && declarations != nil {
		g.DeclaredPremiumCents = make([][]int64, originMonths)
		for i := range g.DeclaredPremiumCents {
			g.DeclaredPremiumCents[i] = make([]int64, devPeriods)
		}
		for _, decl := range declarations {
			row := binderOrigins[decl.BinderID]
			if row >= 0 && row < originMonths {
				g.DeclaredPremiumCents[row][devPeriod(startMonth, row, decl.Processed.Month())-1] += int64(decl.Amount)
			}
		}
	}
	// Pass two places every movement. The weights match the annual triangles
	// this grid replaces: paid counts payments only; net paid subtracts
	// recoveries; incurred adds every case movement and payment and subtracts
	// recoveries, so it is gross case plus net paid.
	for _, c := range claims {
		row, ok := rows[c.ID]
		if !ok {
			continue
		}
		g.Reported[row][devPeriod(startMonth, row, c.ReportDate().Month())-1]++
	}
	for _, tx := range txs {
		row, ok := rows[tx.ClaimID]
		if !ok {
			continue
		}
		d := devPeriod(startMonth, row, tx.Date.Month()) - 1
		amount := tx.Amount.Dollars()
		switch {
		case tx.Type == transaction.Payment:
			g.Paid[row][d] += amount
			g.PaidNet[row][d] += amount
			g.Incurred[row][d] += amount
		case tx.Type.IsRecovery():
			g.PaidNet[row][d] -= amount
			g.Incurred[row][d] -= amount
		default:
			g.Incurred[row][d] += amount
		}
	}
	return g, nil
}

// originRows maps each claim to its grid row, dropping claims whose origin
// falls outside the grid. On the underwriting basis a claim whose policy is
// absent from the book is an error rather than a silent drop.
func originRows(policies []policy.Policy, claims []claim.Claim, basis OriginBasis, startMonth shared.Month, originMonths int) (map[int]int, error) {
	var coverStart map[int]shared.Month
	if basis == UnderwritingMonth || basis == BinderYear {
		coverStart = make(map[int]shared.Month, len(policies))
		for _, p := range policies {
			coverStart[p.ID] = p.CoverStart.Month()
			if basis == BinderYear {
				coverStart[p.ID] = shared.NewMonth(p.BinderYear, time.January)
			}
		}
	}
	rows := make(map[int]int, len(claims))
	for _, c := range claims {
		origin := c.OccurrenceDate.Month()
		if basis == UnderwritingMonth || basis == BinderYear {
			m, ok := coverStart[c.PolicyID]
			if !ok {
				return nil, fmt.Errorf("claim %d: policy %d is not in the book", c.ID, c.PolicyID)
			}
			origin = m
		}
		row := shared.MonthsBetween(startMonth, origin)
		if row < 0 || row >= originMonths {
			continue
		}
		rows[c.ID] = row
	}
	return rows, nil
}

// devPeriod returns the 1-based development month of an event for the origin
// row, clamped to at least 1. The clamp cannot fire on generated data - a
// policy's cover start precedes its claims' occurrences, which precede their
// report dates, which precede their transactions - but this is a public domain
// function and must not index out of range on hand-built input.
func devPeriod(startMonth shared.Month, row int, event shared.Month) int {
	d := shared.MonthsBetween(startMonth.Add(row), event) + 1
	if d < 1 {
		return 1
	}
	return d
}

func newFloatCells(rows, cols int) [][]float64 {
	cells := make([][]float64, rows)
	for i := range cells {
		cells[i] = make([]float64, cols)
	}
	return cells
}

func newIntCells(rows, cols int) [][]int {
	cells := make([][]int, rows)
	for i := range cells {
		cells[i] = make([]int, cols)
	}
	return cells
}
