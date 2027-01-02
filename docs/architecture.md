# Architecture

An overview of the code as it is on `main`: what each package owns, how a run flows through them, and the invariants that hold it together. Function-level detail lives in the doc comments. How the simulation behaves, with the model diagrams, is in `docs/model.md`, and the annotated presets `internal/infrastructure/config/motor-personal.yaml` and `motor-commercial.yaml` explain every parameter.

## Layout and dependency direction

Dependencies point inward: `infrastructure` depends on `application`, which depends on `domain`. The domain imports the standard library only.

```
cmd/claimsgen/            CLI entry point: the generate, ui, check and version subcommands; no subcommand is ui
internal/
  domain/                 the simulation model
    shared/               value objects: Date, Month, Period, Money, daily schedules, mean-one lognormal noise, the RandomSource interface
    calendar/             business-day calendars: weekends, US federal, England and Wales, South Africa
    lob/                  the LineOfBusiness parameter tree, validation, expected-loss pricing
    policy/               the policy book and its premium
    claim/                claim events, book-wide loss events, the claims inflation path, reopening
    transaction/          opening case estimates, case runoff and payments, recoveries
    triangle/             the monthly grid, coarsening, exposure, accident-year triangles at a month, realism scoring
    reserving/            chain ladder and Cape Cod on accident-year triangles
  application/            use cases: GenerateDataset, Aggregate, summary, histograms, projection, realism
  infrastructure/         adapters
    config/               YAML to LineOfBusiness mapping, embedded preset registry
    random/               the RandomSource implementation
    csv/                  writers for the five CSVs
    web/                  HTTP server, JSON view models, form-field registry, embedded static UI
tools/                    dev-only: the release build, README screenshots, the front end's Node tests, the realism check's reference ranges, the Property calibration
```

`shared.RandomSource` is the seam between the pure domain and `random.Source`: the domain states the draws it needs, infrastructure supplies them.

## A run, end to end

`application.GenerateDataset` is the composition root. It validates the request (`GenerateRequest{LOB, Period, InitialBookSize}`), places the line of business's changes over time in the period (`LineOfBusiness.Schedules`), then runs seven stages in order, each on its own labelled sub-stream of one seeded source, after drawing the inflation path and the event set the claim stage reads:

```
random.NewSource(seed)
  Split("book")          policy.BookSimulator.Simulate         -> []Policy
  Split("inflation")     claim.NewInflationIndex               -> InflationIndex
  Split("<name>-events") claim.DrawEvents                      -> EventSet, one stream per events section
  Split("claims")        claim.ClaimSimulator.Simulate         -> []Claim
  Split("reopening")     claim.ReopenSimulator.Apply           -> appends reopen episodes
  Split("case-estimate") transaction.CaseEstimator.Apply       -> sets each episode's opening case
  Split("runoff")        transaction.RunoffSimulator.Simulate  -> []Transaction
  Split("recovery")      transaction.RecoverySimulator.Apply   -> []Transaction with recoveries
                                    |
                                    v
                application.Dataset{Policies, Claims, Transactions}
```

The stages simulate the whole calendar years the period touches. `policy.WrittenFor` then keeps the policies that can cover the period's months, and `claim.OccurringIn` the claims occurring in them, renumbering those. So two periods touching the same calendar years, with their changes over time on the same dates, share their common months. A book with annual binders skips both, keeping everything, and needs whole calendar years.

The claim and reopen stages fix every claim's true cost before any case estimate or payment is drawn. The later stages decide how that cost is reserved and when it is paid, never its amount. The context is checked between stages only, so cancellation never reaches into the domain or changes the output.

Five read-only passes consume the `Dataset`:

- `application.Aggregate` builds the monthly grid and monthly exposure on the chosen origin basis, plus the accident-basis annual triangles and earned premium, into `Aggregates`. All hold the period's months, and the yearly views the calendar years it touches.
- `application.ProjectReserves` values the run at a month of the period for the whole book and each section of cover: `triangle.AccidentYearsAt` reads paid, incurred and the actual from a monthly grid, and `reserving.Project` applies the four methods.
- `application.Summarize` and `application.ComputeDistributions` build the UI's per-year table and its severity and lag histograms.
- `application.CutAt` cuts the dataset and its aggregates at a valuation date into an `Extract`, when the user gives one. Claims are cut by `Claim.AsAt`, positions folded by `transaction.Positions`, and the grid cut by `MonthlyGrid.ObservedBy`.
- `application.RunRealismCheck`, only when the user asks for it, resolves their choice of reference line and sections and calls `application.EvaluateRealism`. That builds `SectionComparison`, the annual triangles and premium of the scored sections taken together, and scores them with `triangle.Compare` against the reference's ranges.

The CLI writes the three dataset CSVs and, from `Aggregates`, `triangles.csv` and `exposure.csv`, into a directory; with `--episodes` it also writes `claim_episodes.csv` (`WriteEpisodes`), one row per claim episode with its open and close dates; with `--section-detail` it also writes `claim_sections.csv` and `exposure_sections.csv` (`WriteSectionDetail`), the latter from `MonthExposure.SectionPremiums`, which `ExposureByMonth` aggregates beside `Premium` with the same pro-rating. Both `generate` and `check` take the period as `--from` and `--to`. The web server returns the analytics as JSON and serves the same five files as a zip download, which regenerates the run from its seed and parameters.

## Domain packages

### `lob` - the parameter tree

`LineOfBusiness{Name, Book, Pricing, Claims, Runoff, SeasonalHoliday, BusinessDays, ChangesOverTime, PremiumReporting}` is the whole parameter set; nothing else configures the engine. It holds simulation parameters only: an optional realism check is an `application.RealismCheck` the user makes of a run. `Validate` names an offending field by its YAML path, screens NaN and infinity before the range checks, and skips the fields of a switched-off feature, so a YAML author never has to invent parameters for something they turned off.

`ChangesOverTime` is a list of `Change`s (`changes.go`), each moving one claims section's frequency or the policies written (`PoliciesTarget`) to a factor from a month, over a number of months. `Validate` checks what needs no period. `Schedules(period)` also places each change in the period, refusing one that starts outside it or shares a month with another on its target, and returns a `Schedules`: one `shared.Schedule` for the policies written and one per section, nil where nothing changes.

`BookParams.Fleet` switches on a fleet book; its zero value writes every policy as its own fleet.

`BusinessDayParams` names the market's calendar (`none`, the zero value, `weekends`, `us`, `uk` or `za`), which `calendar.Lookup` resolves, and whether report dates roll too (`RollReports`). `GenerateDataset` looks the calendar up once and hands it to the claim (`WithBusinessDays`), reopen, runoff and recovery (`WithCalendar`) simulators. A `calendar.Calendar` says whether a day is a business day and rolls a date `Following` or `Preceding` to one; holidays come from each market's rules, computed per year and cached, and the zero value is off, every day a business day.

`SeasonalHolidayParams` is the summer holiday: a `Hemisphere` (`none`, the zero value, `northern` or `southern`) whose window runs from the 15th of July or December to the 14th of the next month, and the `ReportShare` of the reports and reopens and `PaymentShare` of the payments dated in it that move to the same day of the next month (`Defer`, through `shared.Date.AddMonths`). A moved date is always outside the window. The claim, reopen and runoff simulators each take it through `WithSeasonalHoliday`.

A line of business is a list of sections of cover, `ClaimParams.Sections`. Each `SectionParams` carries its own base frequency, severity (`sum_insured_lognormal`, capped at the sum insured, or the uncapped `lognormal` in start-year dollars, `pareto` and `lognormal_pareto`, a lognormal body under a Pareto tail joined continuously), an optional per-claim `Limit` in nominal dollars that caps a claim's cost and becomes its `CoverLimit`, whether it takes the policy's excess (`NoExcess` switches it off), report lag, close lag, how its claims are paid (`Settlement`: a lump-sum probability and a Beta-distributed settlement share) and recovery eligibility (`Recoveries`, with `NoSubrogation` keeping a section to salvage only). `Events`, an `EventParams`, switches a section from each policy's Poisson count to book-wide events; its zero value is off, and an events section leaves its base frequency at 0 (`SectionParams.Active` is either). Inflation, nil claims, reopening and the recovery parameters are shared across sections.

`PricingParams` is the insurer's assumed loss cost, kept apart from `ClaimParams`, the true process. Its `Sections` give each claims section's assumed frequency, severity, limit and excess switch, by the same names in the same order; an events section's assumed frequency is its `PricingEventParams`, events a year times the hit share (`PricingSectionParams.Frequency`). `ExpectedSectionLoss` prices one section of a policy in closed form from the assumptions alone, and premium is the sum over the target loss ratio. The loss ratio emerges from sampling and from any gap between the two models; nothing forces it.

### `policy` - the book

`BookSimulator.Simulate` writes one underwriting year at a time, starting with a warm-up year before the window so the first accident year has a full book in force. A year's size counts fleets. Without a fleet book each fleet is one policy, which draws its cover dates, sum insured, risk factor and excess from its own sub-stream. With one, each fleet draws its cover dates, excess, vehicle count, median vehicle sum insured and risk factor from its own `fleet-<id>` stream, and each vehicle is then a policy that draws its sum insured and risk factor around the fleet's from its own stream and shares the fleet's cover dates and excess; `Policy.FleetID` records the fleet. Every policy is priced from the pricing block. `Policy` also carries two fields no CSV writes: `BaseSumInsured`, the sum insured in start-year dollars that a sum-insured severity is sized off, and `SectionPremiums`, the premium split by section, which the realism gate scores the scored sections against. `WithSchedule` changes the policies written. The usual book is simulated in full first, with the same draws whatever the schedule. Where the level is below 1, `thin` drops each fleet with a draw from its `kept-<fleet>` stream; where it is above 1, `add` writes extra fleets from `added-<year>-<n>` streams, whose `Policy.Key` labels their claims streams because their IDs depend on the size of the change. `WrittenFor` keeps the policies a period holds; a book with annual binders skips it. `ProjectedSize` is the noise-free policy count, vehicles on a fleet book, with any schedule, that the web server caps runs with.

### `claim` - claim events

A `Claim`'s life is a list of `Episode`s, each with open and close dates, its true cost (`Ultimate`), a nil flag, and the case it opens at. The first episode runs from the report date to the first close; a reopened claim has a second. Stages append episodes and never rewrite one's dates or cost, so the claim's report date, final close, initial estimate and total cost are all read off its episodes. `Record()` is the claim's `claims.csv` row.

`WithSchedules` gives each section a daily multiplier on its occurrence frequency, nil when it has none so that path is untouched. On an ordinary section `ClaimSimulator.Simulate` takes the Poisson mean from the schedule's sum over the cover inside the window and weights occurrence dates by it; on an events section it scales each hit probability by the mean factor over the overlap, capped at 1. Pricing never reads it, so a claims change is unpriced experience. `OccurringIn` keeps a period's claims and numbers them from 1; a book with annual binders skips it.

`ClaimSimulator.Simulate` draws, for each section of each policy, a claim count, or on an events section a hit or miss for each event of the `EventSet` (`WithEvents`) that overlaps the policy's cover, then each claim's occurrence date (within the event for a hit), report lag, ground-up loss, inflation, cap, excess, limit cap, close lag and nil flag in a fixed order, dropping claims that do not pierce the excess. With a seasonal holiday, a report in the window may move a month before the close lag is added, and a paying close in the window may move a month; a nil close never does. With a business-day calendar the claim records its report date (`Claim.Reported`, the date `claims.csv` and the reported counts read) and opens its first episode on the next business day on or after it, with the report itself rolled first under `RollReports`; the close lag runs from the opening, and every close rolls to a business day. A section with `NoExcess` takes no excess, so every loss is reported. A claim records its `Section` and its cover limit: the sum insured less the excess it takes for a sum-insured severity, the section's `Limit` for a limited one, and zero (unlimited) otherwise. It sorts the claims into registration order and numbers them. `DrawEvents` draws each events section's `EventSet` over the window: a Poisson count of events a year, each starting on a uniform day of the season and lasting a fixed number of days. A policy in force through an event is hit with probability hit share times risk factor times the share of the event's days it is in force, capped at 1, from its own section stream. `InflationIndex` is the stochastic claims-inflation path, one factor per calendar year, interpolated smoothly through the year. `ReopenSimulator.Apply` is a post-pass that appends a second episode to some closed claims, with its own cost and close date. A seasonal holiday may move a reopen in the window a month, at the report share, with its episode, and a reopen close in the window a month, at the payment share. With a calendar, the reopen and its close roll to business days.

### `transaction` - the ledger

`CaseEstimator.Apply` sets each episode's opening case around its true cost, with the adequacy mean of the claim's section when it sets `CaseAdequacyMean`, else the runoff default; the runoff simulator applies the same per-section mean to every revision, reopens included. `RunoffSimulator.Simulate` turns each claim into `ESTIMATE` and `PAYMENT` rows one episode at a time: the case moves to the episode's opening case, then interim payments and revisions in date order, then a final settlement and a release of the case to zero. Each claim is paid by its section's `Settlement`: a lump-sum episode pays its whole cost at close; otherwise its interim payments share what its settlement share leaves, and one below `RunoffParams.MinPayment` is held over to the next; when they would leave the final settlement below it, the last is paid with the settlement. With `RunoffParams.PaymentDelayDays`, every payment comes at least that many days after the last row that raised the case: each payment has a bill that many days before it, where a case short of the payment and the handler's view of what is left after it is raised to cover both, so a payment never clears the case of an open claim; revisions between the bill and the payment cannot raise the case, and payments are spaced at least that far apart. The claim and reopen simulators keep every paying episode open that much longer (`WithPaymentDelay`), so the runoff has room. With a calendar, revisions and payments roll to the next business day before the hold-over rules apply, a revision rolled onto the close is dropped, and each bill rolls back to the business day before, so a payment stays at least the delay after the last raise. With a seasonal holiday, an interim payment dated in the window may move a month before the spacing rules apply; one moved past the episode's last interim day is held over to the final settlement. `RecoverySimulator.Apply` adds `SALVAGE` and `SUBROGATION` rows after the final close of paid claims in sections with recoveries, salvage only on total losses on a sum-insured section, and no subrogation on a `NoSubrogation` section. With a calendar, each recovery rolls to the next business day.

The ledger is each claim's event stream, and every measure folds from it: outstanding case is the running sum of `ESTIMATE` rows, gross paid the sum of `PAYMENT` rows, and net paid subtracts the recoveries.

### `triangle` - aggregation and realism

- `MonthlyGrid` is the one aggregation store: incremental cells, origin months down, development months across, run to full runoff, for paid, net paid, incurred and reported count. `BuildMonthlyGrid` folds the ledger into it on an `OriginBasis`, accident or underwriting.
- `Coarsen` maps both axes onto calendar periods. `AnnualTriangles` is `Coarsen(Annual, 10, true)` cumulated, the view the UI reads. The realism check reads `Coarsen(Annual, 10, false)` cumulated, dropping development after age 10, because Schedule P values every company at age 10. New aggregate views coarsen the grid rather than re-scan the transactions.
- `ExposureByMonth` gives premium, policy-years and policy count by origin month, and `EarnedPremiumByYear` and `EarnedPremiumBySectionYear` roll the monthly premium up by calendar year of a period.
- `AccidentYearsAt` reads a full accident-basis grid at the valuation month of every year: cumulative gross paid and incurred, the same from only the months the valuation year has, and what the claims that had occurred are paid in the end.
- `Compare` scores paid and incurred age-to-age factors, paid to date at each age as a share of paid at the last age (`Triangle.DevelopmentShares`), the ultimate loss ratio and the loss-ratio drift against a `ReferenceRanges`, the P5-P95 range of each across the reference companies, and returns a `Report`.

### `reserving` - the methods

`Project` takes one cover's `Data` (the two triangles, their part-year counterparts, earned premium and the actual) and returns paid and incurred chain ladder and Cape Cod, each with ultimates, reserve and factors. It imports no other package of the project. A `ShortFirst` first year is left out of the factors and the Cape Cod loss ratio, and fewer than two usable years is `ErrNoFullYear`. The formulas and limits are in `docs/model.md`.

### `shared` - value objects

`Date` is a UTC-midnight date, `Month` an absolute month index, `Period` a span of whole months, `Schedule` a piecewise-linear daily multiplier that is 1 before its first point, and `Money` an integer count of cents, so accumulation never drifts. `TrendYears` is the time axis both the inflation index and pricing read, so the trend priced and the trend experienced line up. `MeanOneLogNormal` is the multiplicative noise used throughout; at sigma 0 it returns 1 without drawing.

## Reference lines and the optional realism check

`application.ReferenceLines` lists the Schedule P lines a run can be checked against, each a `ReferenceLine` with its ID, label, number of companies, size floor and `ReferenceRanges`: private passenger auto (45 companies) and commercial auto (41). They are constants in `reference_ranges.go`, generated by `tools/reference-ranges` from CAS files the developer downloads: the tool reads the files, selects the companies (clean triangles, steady net premium and net-to-direct ratio, a size floor, no reinsurers), takes the ranges and rounds them outward. The repository holds no CAS data. A `RealismCheck{Line, Sections}` is what the user chose: the reference line, and the sections compared together by name, resolved against the line of business by `SectionIndices`. `RunRealismCheck` returns a `RealismResult`: the report, the reference, and the sections' share of the run's gross paid. A check is evaluation, not simulation, so neither the YAML nor the preset registry holds one. The checks that keep the shipped presets calibrated are test data, `presetChecks` in `internal/application/realism_test.go`.

## Randomness

`random.Source` holds a SHA-256 key and a PCG generator seeded from it, with gonum supplying the distributions. `Split(label)` hashes the parent key with the label to make the child's key, so a stream's draws depend only on the seed and its label path, never on how much any other stream drew. Two conventions keep a parameter toggle from moving unrelated draws:

1. **Streams keyed by entity.** Every fleet, every policy, every policy's claims and every claim draws from a stream labelled with its identity: `fleet-<id>` on a fleet book, `policy-<id>`, with changes to the policies written `kept-<fleet>` and `added-<year>-<n>`, `claims-policy-<id>` (or the added policy's key) split further by section name, and, for each claim, `reopen-claim-<key>`, `case-estimate-claim-<key>`, `runoff-claim-<key>` and `recovery-claim-<key>`, the last split further by `SALVAGE` and `SUBROGATION`. A claim's key (`Claim.StreamKey`) is `p<policy>-s<section>-<seq>`, its policy (an added policy's `Key` in place of its ID), its section's index and its place among the losses that section drew on the policy (`Claim.Seq`), not its ID, which is assigned in report-date order after the claim stage: a setting that moves report dates renumbers claims without redrawing them. The seasonal holiday draws from a `seasonal-holiday` split of each section's claims stream, each reopen stream and each runoff stream, and only when it is on, so switching it off leaves the output byte-identical and switching it on moves dates, and what follows from them, but no other draw. An events section's event set comes from its own root stream, `<name>-events`, and its hits from its own section stream, so appending one leaves every other section's claims, and every policy's premium for the other sections, unchanged.
2. **Constant draw counts.** A stream takes the same draws whatever the parameters: the nil flag is drawn even at a nil probability of 0. `MeanOneLogNormal` at sigma 0 is the deliberate mirror image, taking no draw where none is conceptually needed, and `ReopenSimulator.Apply` takes no draws at all when the reopen probability is 0.

## Adapters

- **`config`** mirrors the domain structs field for field with `yaml` and `json` tags, so the domain stays tag-free and the same structs serve YAML loading and the web API. Decoding is strict, and `Load` maps then validates. The preset registry embeds `motor-personal.yaml`, `motor-commercial.yaml` and `motor-injury-surge.yaml` and lists each in `presetInfos`, with the description the UI shows (what the book is, its market, and what was calibrated or is judgement), and `presetYAML`. `TestToDomainMapsEveryField` fails if a field is not carried across.
- **`csv`** writes the five files with fixed formatting, so equal datasets give equal bytes, into a directory (`WriteDataset`, `WriteAggregates`) or one zip archive with fixed entry timestamps (`WriteZip`). `WriteExtract` and `WriteExtractZip` write a run cut at a valuation date. Every column is numeric, an ISO-8601 date or a fixed enum, so no quoting is needed. `transactions.csv` is in claim-registration order, not date order.
- **`web`** serves the embedded single-page UI and a JSON API: `/api/lobs`, `/api/lobs/{id}/preset`, `/api/limits`, `/api/fields`, `/api/references`, `/api/generate` (the run's analytics, with its projection at the period's last month), `/api/projection` (the projection at another month end of the period), `/api/check` (the optional realism check, on the reference and sections the request names) and `/api/download` (the run's CSVs as a zip, optionally cut at a valuation date). The four run endpoints share one validate and generate path. The server is stateless and writes no files: the browser keeps the request behind the results it shows and sends it again to check or download, and the same seed and parameters reproduce the run byte for byte. It also keeps the previous run's request, to show that run's projection beside the new one. The front end is plain scripts: `months.js`, `changes.js` and `projection.js` hold the month arithmetic, the change editor's rules and the projection's comparisons, tested with Node in `tools/ui-tests`, and `app.js` drives the page. The parameter form is built from the `formFields` registry, which `TestFormFieldsCoverEveryParameter` keeps complete; `TestPresetsFillEveryFormField` keeps every preset sending a value for each field, since a blank one blocks Generate. The preset overview's figures are read from the preset's parameters. `ServeHTTP` rejects non-local `Host` and `Origin` headers, runs are capped in size (`checkRunSize`), and a change's factor at 100.

The CLI dispatches `generate` (load a `--preset`, motor personal by default, or a `--config` YAML, generate, write the five CSVs), `check` (generate a run the same way, compare it with a chosen reference, print the report and write nothing) and `ui` (bind `127.0.0.1:<port>`, serve).

## Invariants

- **Determinism.** The same seed and parameters produce byte-identical CSVs. `internal/application/golden_test.go` pins hashes of the dataset CSVs, the aggregate CSVs, both presets' annual triangles the calibration tests score, and every CSV of the injury surge demo and of the property binder book.
- **Ultimate-first.** A claim's true cost is fixed before its ledger is drawn: the case-estimate and runoff parameters move reserves and timing, never the amount paid.
- **The ledger folds cleanly.** Each payment releases its own case, outstanding case is never negative, and every episode ends with the case at exactly zero. Gross paid equals the claim's true cost, and no claim pays beyond its `CoverLimit`: the sum insured less the excess on a sum-insured section, the section's `Limit` on a limited one. `internal/application/invariants_test.go` checks the ledger as a state machine.
- **Recoveries stay below gross paid,** by at least a cent, and are the only rows dated after a claim's final close.
- **Every claim closes** in the simulation. A valuation date is a cut of the finished run.
- **An extract shows nothing after its date.** `TestCutAtAgreesWithAggregatingTheCutLedger` requires the cut triangle and exposure to equal what the cut ledger and policies aggregate to, and `TestCutAtHoldsOnlyWhatWasKnown` checks each claim's state and that no ID shows a gap.
- **Calibration.** `TestPresetsAreRealistic` keeps every preset's third-party sections (property damage and injury) inside the P5-P95 bands of its line's Schedule P pool across several seeds, and `TestPresetHasNoSystematicLossRatioDrift` switches each preset's inflation and pricing noise off and requires a flat loss ratio. The `motor-injury-surge` preset carries a deliberate unpriced injury surge (`changes_over_time`), so both tests score it on its no-surge control, `changes_over_time` cleared.
- **Loopback-only UI.** A 127.0.0.1 bind, Host and Origin checks, capped request bodies, strict JSON and YAML decoding, and a front end that never assigns HTML. `docs/todo.md` lists what must change before the UI is served beyond 127.0.0.1.
- **No free text in the CSVs.** If a free-text column is ever added, switch to `encoding/csv` with formula-lead-character escaping in the same change.

The model's deliberate simplifications are listed in `docs/model.md` under "Assumptions and known simplifications".

## Delegated property

The binder book in the policy domain allocates each risk to a renewable
coverholder authority before drawing its inception in that authority's term.
The application extends the occurrence, event and inflation horizons through
the last policy expiry. Fixed inception estimates price independently sampled
anticipated risks against planned volumes. The premium domain writes signed
declarations and corrections into binder-month batches on a separate stream.
Binder aggregation joins claims to their policies and keys each movement to
January of the binder year and its own processing calendar month. Actual
premium remains integer cents through aggregation and CSV export.
