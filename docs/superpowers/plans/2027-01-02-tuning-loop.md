# Tuning loop implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** An actuary can set the run's period by month, add dated claims surges and exposure ramps, and see four reserving methods against the simulated outcome beside the previous run.

**Architecture:** The engine keeps simulating whole calendar years; `application` then keeps the months in a `shared.Period`. Dated changes become `shared.Schedule` daily multipliers that the claim and book simulators read. A new pure package `internal/domain/reserving` projects from cumulative triangles that `MonthlyGrid` supplies, and the page shows the result with the last run held in the browser.

**Tech stack:** Go 1.26 standard library, gonum, yaml.v3; plain HTML, CSS and JS; Node only for tests under `tools/`.

**Spec:** `docs/superpowers/specs/2027-01-02-tuning-loop-design.md` (read it; its banner is for other agents).

## Global constraints

- Work on branch `feature/tuning-loop`. Commit per task. Never push.
- Same version, seed and settings give byte-identical files. The default period is fixed, never read from the clock.
- Existing golden hashes must not change, nor the two Task 1 adds. A moved hash is a bug in the change, not a hash to update.
- Dependencies point inwards: `domain` imports no other layer, `application` orchestrates, `infrastructure` adapts.
- Tests are table-driven, in external packages (`package foo_test`); internal ones use `_internal_test.go`.
- Docs, comments and page text: sentence-case headings, spaced hyphens ( - ) not em dashes, facts only.
- No pass, fail or good/bad colouring on the projection.
- No new dependency. No `omitempty` on a parameter's `json` tag.
- Before each commit: `gofmt -l .` prints nothing, `go vet ./...` passes, and the packages touched pass. `golangci-lint` is not installed here; CI runs it.
- Commit messages end with `Co-Authored-By: Claude Opus 5.6 <noreply@anthropic.com>`.

## Review focus

1. To before From, or a malformed month: a message naming the period, before any time is spent on the run (Task 3).
2. A change that falls outside the period after the period moves, including the surge demo on a period under 24 months: an error naming the row, never a silently missing surge (Tasks 4 and 6).
3. A valuation in the first accident year, a one-month period, a section switched off, or nothing paid yet: a sentence or a plain zero, never NaN, which also breaks the JSON response (Tasks 7 and 8).
4. A slip such as x 250 for x 2.5: refused by a cap in the browser, not minutes of work (Task 6).
5. A cancelled or failed run, or a different preset: the last run shown stays the last good one, and a section the last run lacks shows a blank (Task 9).

---

### Task 1: Pin today's surge and binder output

**Files:** Modify `internal/application/golden_test.go`.

**Produces:** `csvHash(t *testing.T, req application.GenerateRequest) string`, a digest of the five CSVs (`policies.csv`, `claims.csv`, `transactions.csv`, `triangles.csv`, `exposure.csv`, in that order) on the accident basis, seed 1.

- [ ] **Step 1:** Add `TestGoldenSurgeAndBinderBooks`, table-driven over: `motor-injury-surge`, 1998, 10 years, initial book 500; and `../../data/property.yaml` through `config.LoadFile`, 1998, 3 years, initial book 500. Each compares `csvHash` with a constant (`wantSurgeHash`, `wantBinderHash`), failing with got and want. For the binder book also digest whatever extra files `WriteDataset` writes for it: hash every file in the directory in name order instead of the fixed five.
- [ ] **Step 2:** Run `go test -run TestGoldenSurgeAndBinderBooks ./internal/application`; it fails printing both digests. Paste them in, on unmodified engine code. Run again twice: PASS.
- [ ] **Step 3:** Commit: `Pin the surge demo's and the binder book's output`.

### Task 2: A period of months in the engine

**Files:**
- Create: `internal/domain/shared/period.go`, `period_test.go`
- Modify: `internal/application/{generate,aggregate,summary,realism,valuation}.go`, `internal/domain/triangle/exposure.go`, `internal/domain/policy/book.go`, `internal/domain/claim/claim.go`, and callers in `cmd` and `web`, which wrap their years in `CalendarYears` for now
- Test: `internal/application/period_test.go`, plus existing tests moved to the new signatures

**Produces:**
```go
package shared
type Period struct{ From, To Month } // both inclusive
func CalendarYears(startYear, years int) Period
func ParseMonth(s string) (Month, error)      // "2017-01"
func (p Period) Validate() error              // "period: ends 2016-12, before it starts 2017-01"
func (p Period) Months() int
func (p Period) Contains(d Date) bool
func (p Period) StartYear() int
func (p Period) Years() int                   // calendar years it touches
func (p Period) WholeYears() (Period, bool)   // its January to December years; false when there are none
func (p Period) YearLabel(year int) string    // "2026", or "2026 (Jan-Sep)", or "2026 (Sep)" for a part year
func (p Period) String() string               // "2017-01 to 2026-12"

package policy
func WrittenFor(book []Policy, p shared.Period) []Policy // cover start from 12 months before From to the end of To
package claim
func OccurringIn(claims []Claim, p shared.Period) []Claim // kept in order, renumbered from 1
package triangle
func EarnedPremiumByYear(policies []policy.Policy, p shared.Period) []float64 // one per calendar year touched, only the period's months

package application
var DefaultPeriod = shared.CalendarYears(2017, 10)
type GenerateRequest struct { LOB lob.LineOfBusiness; Period shared.Period; InitialBookSize int }
// Aggregates.Period replaces StartYear and Years.
func Aggregate(ds Dataset, p shared.Period, basis triangle.OriginBasis) (Aggregates, error)
func Summarize(ds Dataset, p shared.Period) SummaryReport       // YearSummary gains Label string
func CheckValuationDate(date shared.Date, p shared.Period) error
func RunRealismCheck(ds Dataset, l lob.LineOfBusiness, p shared.Period, check RealismCheck) (RealismResult, error) // result gains LeftOut []string, part-year labels
func EvaluateRealism(ds Dataset, p shared.Period, sections []int, ref triangle.ReferenceRanges) (triangle.Report, error)
func SectionComparison(ds Dataset, p shared.Period, sections []int) (triangle.Comparison, error)
```

Decisions: domain simulators keep their `startYear, years` arguments, called with `p.StartYear(), p.Years()`. `GenerateDataset` applies `WrittenFor` to the book straight after simulating it and `OccurringIn` straight after `ClaimSimulator.Simulate`. Claim streams use `Claim.Seq`, so renumbering is safe. Books with `AnnualBinders` skip both filters and reject a period that is not whole calendar years: `period: a book with annual binders needs whole calendar years, January to December, got 2017-07 to 2026-12`. `Summarize` counts a policy only when its cover starts in the period. The realism check compares the whole years only; its `PaidShare` numerator counts only claims in those years; with none it errors `realism check: needs at least one whole calendar year, got <period>`.

- [ ] **Step 1:** Write `period_test.go`: `ParseMonth` accepts `2017-01`, rejects `2017-13`, `2017-1`, `2017`, empty; labels `2026`, `2026 (Jan-Sep)`, `2017 (Jul-Dec)`, `2026 (Mar-Mar)` must read `2026 (Mar)`; `WholeYears` of 2017-07 to 2026-09 is 2018-01 to 2025-12, of 2017-07 to 2018-06 is false; `Validate` rejects To before From.
- [ ] **Step 2:** Write `internal/application/period_test.go` for a 1999-07 to 2000-09 run against the 1999-01 to 2000-12 run (personal preset, seed 1, initial book 2000):
  - the claims of the full run occurring in the shorter period equal the short run's claims in every field but ID, with the same transactions apart from IDs;
  - short-run policies all start from 1998-07-01 to 2000-09-30 and keep their full-run IDs and fields;
  - the grid has 15 origin months from 1999-07 and the exposure rows equal the full run's rows for those months;
  - `Summarize` labels are `1999 (Jul-Dec)`, `2000 (Jan-Sep)`, its policy counts sum to the policies starting in the period, and its earned premium sums to the exposure rows' premium;
  - the realism check on 1999-07 to 2001-06 leaves out `1999 (Jul-Dec)` and `2001 (Jan-Jun)`, and on 1999-07 to 2000-06 errors;
  - the binder book rejects 1999-07 to 2000-12.
- [ ] **Step 3:** Run both; they fail to compile. Implement. Run `go test ./...`: PASS, with every golden hash unchanged.
- [ ] **Step 4:** Commit: `Run any period of whole months`.

### Task 3: Choose the period in the browser and on the command line

**Files:** Modify `cmd/claimsgen/main.go`, `main_test.go`; `internal/infrastructure/web/{server,viewmodel}.go`, `server_test.go`; `static/index.html`, `static/app.js`, `static/style.css`. Create `static/months.js`, `tools/ui-tests/months.test.js`. Modify `.github/workflows/ci.yml` (one step in the `test` job: `node --test tools/ui-tests/*.test.js`).

**Produces:**
- Flags `--from` and `--to` (`YYYY-MM`), defaults from `application.DefaultPeriod`; `--start-year` and `--years` are gone.
- JSON: requests carry `"from": "2017-01", "to": "2026-12"`; run info echoes them; summary rows, and each triangle, carry `label` and `labels`; the check response carries `left_out`; `/api/limits` adds `default_from` and `default_to`. `start_year` and `years` are gone. Empty `from` or `to` is a 400.
- `months.js`, plain functions, exported for Node behind `if (typeof module !== "undefined")`: `shiftMonth("2025-01", -1) === "2024-12"`, `monthsBetween(a, b)`, `monthList(from, to)` latest first, `monthEnd("2026-02") === "2026-02-28"`, `monthName("2026-09") === "Sep 2026"`.

Decisions: a month picker is a month `<select>` beside a year number input, built by `monthField(id, value)` in `app.js`, because Firefox and Safari do not support `<input type="month">`. `maxYears` stays 100 and counts calendar years touched. The Download control lists fully developed, then every month of the period, latest first, sending `valuation_date` as the month end. Binder books cannot be reached from the page, so need nothing here.

- [ ] **Step 1:** Tests: CLI default run is byte-identical to `--from 2017-01 --to 2026-12`; `--from 2017-02 --to 2017-01`, `--from 2017` and `--to 2017-13` exit 2 with `period` or the flag's name in stderr; the same bodies give a 400; a body with `start_year` gives a 400; download at `2026-09-30` matches the CLI's `--valuation-date 2026-09-30`; `/api/limits` returns `2017-01` and `2026-12`. Node tests for the five `months.js` functions, including year ends and a leap February.
- [ ] **Step 2:** Run `go test ./cmd/... ./internal/infrastructure/web` and `node --test tools/ui-tests/*.test.js`: FAIL. Implement; update existing tests to the new fields. Run again: PASS.
- [ ] **Step 3:** Start the page on a spare port and confirm with HTTP requests that it serves and that a 2017-07 to 2026-09 run returns labels `2017 (Jul-Dec)` and `2026 (Jan-Sep)`.
- [ ] **Step 4:** Commit: `Choose the period by month`.

### Task 4: Changes over time, for claims

**Files:**
- Create: `internal/domain/shared/schedule.go`, `schedule_test.go` (moved from `internal/domain/claim/frequency.go` and its schedule unit tests); `internal/domain/lob/changes.go`, `changes_test.go`
- Modify: `internal/domain/lob/lob.go`, `internal/domain/claim/claim.go`, `internal/application/generate.go`, `internal/infrastructure/config/config.go`, `motor-injury-surge.yaml`, `internal/infrastructure/web/fields_internal_test.go`, and tests using `FrequencyChanges`

**Produces:**
```go
package shared
type SchedulePoint struct { Date Date; Factor float64 }
type Schedule struct{ ... }
func NewSchedule(points []SchedulePoint) (*Schedule, error) // nil, nil when empty or all 1, as now
// Factor, Sum and Pick unchanged.

package lob
const PoliciesTarget = "policies"
type Change struct {
    Target          string  // a claims section's name, or PoliciesTarget
    Factor          float64 // level relative to no change
    From            string  // "2025-01"; or
    MonthsBeforeEnd float64 // whole months, counting the start month; exactly one of the two is set
    OverMonths      float64 // whole months; 0 is a step
}
type Schedules struct { Policies *shared.Schedule; Sections []*shared.Schedule } // nil is no change
// LineOfBusiness gains ChangesOverTime []Change; SectionParams loses FrequencyChanges.
func (l LineOfBusiness) Schedules(p shared.Period) (Schedules, error)

package claim
func (s *ClaimSimulator) WithSchedules(sections []*shared.Schedule) *ClaimSimulator
```
YAML and JSON: `changes_over_time` with `target`, `factor`, `from`, `months_before_end`, `over_months`. The config type mirrors the field names exactly, which `TestToDomainMapsEveryField` enforces; numbers are `float64` for the same reason.

Decisions, for a row with start month s, factor f, over n months, level L before it:
- n > 0: points `(first day of s, L)` and `(last day of month s+n-1, f)`. n = 0: points `(day before s, L)` and `(first day of s, f)`. Skip a point that repeats the previous point's date.
- Rows on one target are sorted by start; L is the previous row's factor, 1 at first. A row occupies months s to s+max(n,1)-1, and two rows on a target may not share a month.
- `MonthsBeforeEnd` m starts at `p.To.Add(1-m)`.
- `Validate` checks what needs no period: known target, no section named `policies` when a change exists, factor finite and not negative, whole non-negative months, exactly one start. `Schedules` checks the rest. Errors name the row from 1: `change 1 (third_party_injury): starts 2005-12, outside the period 2006-01 to 2007-12`; `change 2 (third_party_injury): overlaps change 1`.
- `GenerateDataset` calls `Schedules` before any simulation. Until Task 5 a policies change returns an error.
- The surge preset becomes `{target: third_party_injury, factor: 2.5, months_before_end: 24, over_months: 12}`; rewrite its comments and its `Summary`, which must say the surge builds through the second-to-last year and holds in the last.

- [ ] **Step 1:** `changes_test.go`: the surge row on 1998-2007 gives factor 1 on 2006-01-01, 2.5 on 2006-12-31 and 2007-12-31, and the same `Sum` for 2006 as points (2006-01-01, 1), (2006-12-31, 2.5); on 2017-2026 it starts 2025-01-01; a step; a surge ended by a x 1.0 row; back-to-back ramps; every error above, one table row each, including the surge preset on a 12-month period.
- [ ] **Step 2:** Run: FAIL. Implement, moving the schedule and its tests. Run `go test ./...`: PASS with `wantSurgeHash` unchanged.
- [ ] **Step 3:** Commit: `Express claims surges as changes over time`.

### Task 5: Changes over time, for policies written

**Files:** Modify `internal/domain/policy/book.go`, `book_test.go`, `internal/domain/claim/claim.go`, `internal/application/generate.go`, `internal/infrastructure/web/server.go`. Create `internal/application/changes_test.go`.

**Produces:**
```go
func (s *BookSimulator) WithSchedule(written *shared.Schedule) *BookSimulator
func ProjectedSize(book lob.BookParams, startYear, years, initialSize int, written *shared.Schedule) float64
// Policy gains Key string, never written to CSV: the stream label of an added policy, empty for a usual one.
func (p Policy) StreamKey() string // Key, or the ID
// claim.Claim gains PolicyKey string, used by Claim.StreamKey in place of the policy ID when set.
```

Algorithm (the spec requires that usual policies never move):
1. Simulate the usual book exactly as now, remembering each year's size and `underwritingYear`.
2. Thin it: a usual fleet (or policy) whose start date has factor below 1 is kept when a uniform from `src.Split(fmt.Sprintf("kept-%d", fleetID))` is below the factor. Dropped ones leave gaps in the IDs.
3. Add to it: for each year, `round(size x mean over the year's days of max(factor-1, 0))` added fleets. Added fleet k of year y draws from `src.Split(fmt.Sprintf("added-%d-%d", y, k))`, with its start date picked from day weights `max(factor-1, 0)` by the first uniform. Compute each year's cumulative weights once and search them per policy. Fleet and policy IDs run on sequentially after the last usual one. `Key` is `added-<year>-<k>`, with `-<vehicle>` on a fleet book.
4. The claims stream label becomes `"claims-policy-" + pol.StreamKey()`.

`AnnualBinders` with a policies change is an error: `change 1 (policies): not supported for a book with annual binders`. The web run-size cap uses the schedule.

- [ ] **Step 1:** Tests, personal preset and a fleet book, seed 1, 1998-2000, policies changes starting 1999-07 over 6 months:
  - x 1.5 and x 2.0: every usual policy and its claims are present with the same fields (claims compared without IDs); added policies have IDs above every usual one; the x 1.5 run's added policies, by `Key`, are all in the x 2.0 run with the same start date, sum insured and claims;
  - a step x 1.5 from 2000-01 gives 1.5 times the usual 2000 count, within 1;
  - x 0 from 2000-01 writes nothing that year; x 0.5 keeps between 45% and 55% of a year of at least 2,000;
  - `ProjectedSize` is within 5% of the written count for x 2.0;
  - the binder book errors.
- [ ] **Step 2:** Run: FAIL. Implement. Run `go test ./...`: PASS, goldens unchanged.
- [ ] **Step 3:** Commit: `Ramp the policies written from a chosen month`.

### Task 6: Edit changes in the browser

**Files:** Modify `static/{index.html,app.js,style.css}`, `internal/infrastructure/web/{server.go,server_test.go}`. Create `static/changes.js`, `tools/ui-tests/changes.test.js`.

**Produces:** `changes.js`, exported for Node as `months.js` is:
- `rowsFromPreset(changes, to)` - every row with a real `from` month;
- `shiftRows(rows, oldTo, newTo)` - every row moved by the same number of months;
- `changeProblem(rows, from, to)` - a sentence naming the first row outside the period or overlapping another, or `""`.

Decisions: the fieldset "Changes over time" sits between Run and Line of business parameters. Target options are "Policies written" and "<Section> claims" for each section. Rows send `from` with `months_before_end: 0`. Reset and a preset change restore the preset's rows. Under the list: "Claims changes are not priced: premium does not allow for them." The server caps `factor` at `maxChangeFactor = 100`, served in `/api/limits` and mirrored as the input's `max`.

- [ ] **Step 1:** Node tests: the surge preset row with To 2026-12 gives `2025-01`; moving To to 2026-09 gives `2024-10`; a row before From is named. Server tests: factor 250 is a 400 naming `change 1`; a change outside the period is a 400 naming it; a policies x 2.0 change raises the returned policy count; a policies change that takes the run over the size cap is a 400.
- [ ] **Step 2:** Run: FAIL. Implement. Run both suites: PASS.
- [ ] **Step 3:** Commit: `Add claims surges and exposure ramps in the browser`.

### Task 7: The four methods

**Files:** Create `internal/domain/reserving/reserving.go`, `reserving_test.go`; `internal/domain/triangle/valuation.go`, `valuation_test.go`.

**Produces:**
```go
package triangle
// AccidentYears is a grid read at one month of every year, gross of recoveries. Row i is accident year
// StartYear+i; cell [i][k] is the cumulative amount of that year's claims by the valuation month of year
// StartYear+i+k. The Part triangles hold only claims from the months the valuation year has.
type AccidentYears struct {
    StartYear int
    Paid, Incurred, PartPaid, PartIncurred [][]float64
    Actual []float64 // gross paid in full, by claims occurring by the valuation month
}
func (g MonthlyGrid) AccidentYearsAt(valuation shared.Month) AccidentYears // g is a full accident-basis grid

package reserving
type Data struct {
    Paid, Incurred, PartPaid, PartIncurred [][]float64
    Premium, Actual []float64 // per accident year
    ShortFirst bool           // the first year is short: left out of the factors and the Cape Cod ratio
}
type Method struct {
    ID string // paid_chain_ladder, incurred_chain_ladder, paid_cape_cod, incurred_cape_cod
    Ultimates []float64; Reserve float64
    Factors, PartFactors []float64 // age-to-age
    LossRatio float64              // Cape Cod only
    Unavailable string
}
type Projection struct {
    LatestPaid, LatestIncurred, Actual []float64
    ActualReserve float64
    Methods []Method // in the order above
}
var ErrNoFullYear = errors.New("needs at least one full accident year before the valuation year")
func Project(d Data) (Projection, error)
```

Decisions: gross incurred in a cell is `Incurred + Paid - PaidNet`. Formulas are the spec's "Projected vs actual" section: volume-weighted all-year factors, no tail, 1 where there is nothing to divide by; the valuation year (last row) uses factors from the Part triangles of earlier years; the other years use the full ones; a short first year's ultimate is its latest amount. The Cape Cod ratio counts the valuation year at its own percent developed. No earned premium makes the Cape Cod methods `Unavailable: "needs earned premium"`, leaving chain ladder. No result is ever NaN or infinite.

- [ ] **Step 1:** `reserving_test.go` with a hand-worked 3-year case: paid `{{100,150,165},{110,165},{120}}`, part equal to full, premium `{200,220,240}`. Paid chain ladder factors 1.5 and 1.1, ultimates 165, 181.5, 198, reserve 94.5. Cape Cod ratio `450/(200+200+240/1.65)` and ultimates from it, to 1e-9. Then: a part valuation year with different part factors; `ShortFirst`; one year only gives `ErrNoFullYear`, as do two years with `ShortFirst`; zero premium; an all-zero triangle gives zeros.
- [ ] **Step 2:** `valuation_test.go`: on a small simulated or hand-built grid, a December valuation's `Paid` equals the calendar-year annual triangle's upper-left cells; at September, row sums match a direct sum over monthly cells, and no claim after the valuation month is counted in `Actual`.
- [ ] **Step 3:** Run: FAIL. Implement. PASS. Commit: `Add chain ladder and Cape Cod projections`.

### Task 8: Projection use case and API

**Files:** Create `internal/application/projection.go`, `projection_test.go`. Modify `internal/infrastructure/web/{server,viewmodel}.go`, `server_test.go`.

**Produces:**
```go
type CoverProjection struct { Section string /* "" is the whole book */; Projection reserving.Projection; Unavailable string }
type ReserveProjection struct { Valuation shared.Month; Years []string; Ages []int /* months from 1 January */; Covers []CoverProjection }
func ProjectReserves(ds Dataset, l lob.LineOfBusiness, p shared.Period, valuation shared.Month) (ReserveProjection, error)
```
JSON: `/api/generate` gains `projection` at the period's last month; `POST /api/projection` takes a run request plus `valuation_date` and returns the same object: `valuation`, `years`, `ages`, `covers[]` of `section`, `unavailable`, `latest_paid`, `latest_incurred`, `actual`, `actual_reserve`, `methods[]` of `id`, `unavailable`, `ultimates`, `reserve`, `factors`, `part_factors`, `loss_ratio` (null for chain ladder).

Decisions: covers are the whole book then each section in order; a section uses `sectionsOf` and its own premium. Premium is earned on the accident basis by the valuation month, whatever origin basis the run uses. `ShortFirst` is From not being January. Binder books: every cover `Unavailable: "not available for a book with annual binders"`. A valuation outside the period is an error.

- [ ] **Step 1:** `TestProjectReservesMatchesThePrototype`: `motor-injury-surge`, seed 1, 1998-2007, initial book 20000. In $m, each within 0.005:

  | Valuation, cover | Actual | Paid CL | Incurred CL | Paid Cape Cod | Incurred Cape Cod |
  | --- | --- | --- | --- | --- | --- |
  | 2007-12, whole book | 12.78 | 9.01 | 11.87 | 8.64 | 11.65 |
  | 2007-12, third_party_injury | 8.08 | 7.26 | 8.06 | 4.97 | 7.01 |
  | 2007-09, whole book | 12.55 | 8.84 | 11.70 | 8.67 | 11.49 |

- [ ] **Step 2:** More tests: every month of a 2-year run encodes to JSON with no error, and months in the first year give the `ErrNoFullYear` sentence; a one-month period generates and returns that sentence; a section with base frequency 0 gives zeros; the underwriting basis gives the same projection as the accident basis; `/api/projection` at the last month equals the generate response's.
- [ ] **Step 3:** Run: FAIL. Implement. PASS. Commit: `Project reserves against the simulated outcome`.

### Task 9: Projected vs actual tab

**Files:** Modify `static/{index.html,app.js,style.css}`, `server_test.go` (static assets). Create `static/projection.js`, `tools/ui-tests/projection.test.js`.

**Produces:** `projection.js`, exported for Node:
- `errorShare(reserve, actual)` - null when actual is 0;
- `previousError(lastProjection, section, methodId)` - null when the last run lacks it;
- `describeChanges(before, after, fieldGroups)` - sentences such as `injury claims x 2.0 -> x 2.5`, for seed, period, book size, preset, changes over time and every form field; at most 6, then `and N more`.

Decisions: layout, columns and wording follow the spec's sketches. Tab order: Summary, Triangles, Distributions, Projected vs actual, Realism check. Cover switches without a request. A new valuation month calls `/api/projection` for the shown run and, when its period holds that month, the last run; the newest choice wins if two are in flight. `lastRun` is set from the shown run only when a new run succeeds. The Jan-to-month factor row shows only for a part valuation year. Money is in $m to one decimal in the headline table, with the full figure in the tooltip.

Note on the tab: "These methods are applied mechanically, with no actuarial judgement. The actual is what this simulation's claims went on to cost, not a forecast of a real book. One run is partly luck: try another seed before trusting a small difference."

- [ ] **Step 1:** Node tests for the three functions: a zero actual; a section missing from the last run; no change; a changed surge factor; an added and a removed change; seven changes.
- [ ] **Step 2:** Run: FAIL. Implement. PASS. Add the new scripts to the static asset test.
- [ ] **Step 3:** Drive the page in a real browser (Firefox is installed): generate the surge demo, raise the surge to x 3.0, generate again. The headline table shows the new and last errors, the changes line names the surge, and the valuation and cover controls work. Save a screenshot outside the repo and look at it.
- [ ] **Step 4:** Commit: `Show projected reserves against actual, beside the last run`.

### Task 10: Documents

**Files:** Modify `README.md`, `docs/{mission,model,architecture}.md`, `AGENTS.md`, `data/property-calibration.md`, `cmd/claimsgen/main.go` (usage), `tools/screenshots/screenshots.js`, `docs/screenshots/*`. Delete this plan.

- [ ] **Step 1:** Update every mention of the years, `--start-year`, `--years`, `frequency_changes` and the surge's 2006 and 2007. README: the default period, the flags table, a short section on changes over time and one on projected vs actual, and the valuation example at `2026-12-31`. `model.md`: the period, both kinds of change, and the methods with their limits. `architecture.md`: the new package, types and endpoint. `mission.md`: what it does. AGENTS.md's examples must still run.
- [ ] **Step 2:** `grep -rnE "start-year|--years|frequency_changes|FrequencyChange|start_year" --include=* . ` outside `.git` and `docs/superpowers/specs` finds nothing stale. Run each README command.
- [ ] **Step 3:** Regenerate the screenshots, adding `ui-projection.png`. The tool needs Chrome, which is not installed here: if it cannot run, leave the images, say so in the report, and do not fake them.
- [ ] **Step 4:** Delete this plan. Run `gofmt -l .`, `go vet ./...`, `go test ./...`, `node --test tools/ui-tests/*.test.js`. Commit: `Describe the period, changes over time and projected vs actual`.
