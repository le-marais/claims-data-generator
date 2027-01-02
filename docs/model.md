# The model

How claimsgen simulates a book of business, what it assumes, and how the
optional realism check works. Start with the [README](../README.md) for what the
tool does and how to run it.

## How the simulation works

A run is a pipeline of seven stages over one line of business. Each stage reads its block of the line-of-business YAML and draws from its own labelled random sub-stream. The claim and reopening stages fix every claim's true cost before any case estimate or payment is drawn, so the later stages decide how that cost is reserved and when it is paid, never its gross amount.

The diagrams in this section are the model documentation. They show each stage's random draws and the parameters behind them, named by their YAML key within their block: a section's `close_lag.mean_days` appears as `mean_days`, and `internal/infrastructure/config/motor-personal.yaml` annotates the preset's values. `LN(x)` is mean-one lognormal noise with sigma `x`: it scatters a value around itself without moving its average, and a sigma of 0 switches it off.

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 480}}}%%
flowchart TD
    yaml[/"line-of-business YAML<br/>book, pricing, claims, runoff,<br/>seasonal_holiday, business_days,<br/>changes_over_time"/]
    seed(["seed"])
    subgraph sim["Simulation: seven stages, in order"]
        s1["1 - Policy book<br/>fleets, cover dates, sum insured, excess,<br/>risk factor, premium"]
        s2["2 - Claims inflation path and loss events<br/>one random factor per calendar year;<br/>book-wide events for an events section"]
        s3["3 - Claim events<br/>occurrence, report and close dates,<br/>true cost"]
        s4["4 - Reopening<br/>an optional second episode"]
        s5["5 - Opening case estimates<br/>the handler's first view of the true cost"]
        s6["6 - Case runoff<br/>revisions, interim payments,<br/>final settlement"]
        s7["7 - Recoveries<br/>salvage and subrogation after close"]
        s1 --> s3
        s2 --> s3
        s3 --> s4 --> s5 --> s6 --> s7
    end
    policiesCsv[("policies.csv")]
    claimsCsv[("claims.csv")]
    transactionsCsv[("transactions.csv")]
    grid["monthly grid<br/>incremental cells by origin<br/>and development month"]
    exposure["exposure by origin month"]
    trianglesCsv[("triangles.csv")]
    exposureCsv[("exposure.csv")]
    realism{{"optional realism check<br/>chosen sections against<br/>Schedule P bands"}}
    projection{{"projected vs actual<br/>reserving methods at a valuation month,<br/>beside what the claims went on to cost"}}
    yaml --> sim
    seed --> sim
    s1 --> policiesCsv
    s5 --> claimsCsv
    s7 --> transactionsCsv
    claimsCsv & transactionsCsv --> grid
    policiesCsv --> exposure
    grid --> trianglesCsv
    exposure --> exposureCsv
    grid -. "accident years" .-> realism
    grid -. "accident years" .-> projection
    policiesCsv -. "earned premium" .-> projection
```

### The period

A run covers a period of whole months, from `--from` to `--to`, both included: January 2017 to December 2026 unless told otherwise. The engine simulates the whole calendar years the period touches and keeps its months:

- the policies whose cover starts from 12 months before the period to its end, as cover lasts 365 days;
- the claims occurring in the period, each followed to closure, however long after the period that is;
- premium and exposure earned or written in the period's months.

A book with annual binders is not cut like this. It keeps every policy written, the warm-up year included, and every claim occurring from the first calendar year to the last cover expiry, so both run on past the period. Its monthly grid and exposure still have origin months in the period only. On the binder basis an origin is a binder year, so a year's origin holds its binders' policies and claims that fall after the period too.

So two periods that touch the same calendar years, with the same changes over time, hold the same policies and claims in the months they share. Claim and transaction IDs, numbered within the period, can differ. The initial book size is the number of policies, or fleets, written in the first calendar year, even when the period starts part way through it. In the diagrams below, the window is those calendar years, extended on a binder book to the last cover expiry. Yearly figures are for calendar years, and a part year is labelled with its months, such as `2026 (Jan-Sep)`. A book with annual binders needs whole calendar years, January to December.

### Policy book and premium

Premium and claims come from two separate models. The `pricing` block is what the insurer assumes about its claims, and it sets premium; the `claims` and `runoff` blocks are what actually happens. The loss ratio is whatever the two produce.

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 480}}}%%
flowchart LR
    subgraph assumed["pricing block: what the insurer assumes"]
        assumptions["each section's base_frequency or events,<br/>severity, limit and no_excess,<br/>nil_probability, reopen_probability,<br/>reopen_estimate_factor, inflation_mean"]
    end
    subgraph actual["claims and runoff blocks: what happens"]
        truth["true frequency and severity,<br/>the simulated inflation path,<br/>nil claims, reopens"]
    end
    premium["premium<br/>expected loss / target_loss_ratio"]
    experience["claims experience<br/>paid and incurred"]
    lossRatio{{"loss ratio<br/>emerges, never forced"}}
    assumptions --> premium
    truth --> experience
    premium --> lossRatio
    experience --> lossRatio
```

The book is written one underwriting year at a time, and every policy is priced from the pricing block alone:

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 480}}}%%
flowchart TD
    size["each underwriting year: the number of fleets<br/>warm-up year before the window: initial_book_size / growth_factor<br/>first window year: initial_book_size<br/>later years: previous × growth_factor × LN(size_volatility)<br/>then changes over time to the policies written"]
    priced["the year's priced loss ratio<br/>target_loss_ratio × LN(adequacy_volatility)"]
    fleetSet{"fleet block<br/>set?"}
    draws["each policy is a fleet of one, and draws<br/>cover start: uniform over the year, cover end: start + 364 days<br/>sum insured: lognormal, sigma spread, median sum_insured_median<br/>drifting by sum_insured_inflation a year<br/>risk factor: gamma, mean 1, standard deviation spread<br/>excess: weighted pick from excess_choices"]
    fleet["each fleet draws<br/>cover start: uniform over the year, cover end: start + 364 days<br/>excess: weighted pick from excess_choices<br/>vehicles: lognormal, median size.median, sigma size.sigma,<br/>rounded, at least 1<br/>median vehicle sum insured: sum_insured_median, drifting by<br/>sum_insured_inflation a year, × lognormal, sigma sum_insured_sigma<br/>fleet risk factor: gamma, mean 1, standard deviation risk_spread"]
    vehicle["each vehicle is a policy with the fleet's cover dates and excess<br/>sum insured: lognormal, sigma spread, median the fleet's<br/>risk factor: the fleet's × gamma, mean 1, standard deviation spread"]
    expected["expected loss under the pricing block, section by section<br/>expected cost above the excess, or from the first dollar<br/>on a no_excess section, from the section's assumed severity:<br/>sum_insured_lognormal, capped at the sum insured<br/>lognormal, pareto or lognormal_pareto,<br/>capped at the section's limit, if set<br/>× base_frequency, or events.per_year × events.hit_share<br/>on an events section, × risk factor<br/>× (1 - nil_probability<br/>+ reopen_probability × reopen_estimate_factor)<br/>trended at inflation_mean to the middle of the cover"]
    premium["premium = expected loss / the year's priced loss ratio<br/>kept per section too, for the realism check"]
    size -- "that many" --> fleetSet
    fleetSet -- "no" --> draws --> expected
    fleetSet -- "yes" --> fleet -- "that many vehicles" --> vehicle --> expected
    expected --> premium
    priced --> premium
```

Each year's book size is the previous year's size times a growth factor times random noise, so the book trends upward but can shrink in individual years. The size counts fleets: without a `fleet` block (the personal preset) each fleet is one policy, and with one (the commercial preset) a fleet is one contract, written first, and each of its vehicles is then a policy drawn around the fleet's values. A fleet sets the level of its vehicles' sums insured and risk, and `spread` is what is left between the vehicles of one fleet; the fleet risk factor makes its vehicles' claim frequencies move together. The book starts with a warm-up underwriting year before the first calendar year, so the first accident year has a full book in force instead of one ramping up from nothing. Its claims, like any other policy's, are kept when they occur in the period (on a binder book, from the first calendar year on). Premium is the insurer's assumed loss cost divided by `target_loss_ratio`, independent of the claims model that generates experience. `adequacy_volatility` makes each underwriting year's rates miss the target by a random factor, as in an underwriting cycle. The target sets premium, not experience: the realized loss ratio lands around the target rather than on it, moved by claim sampling, the simulated inflation path, and any gap between the pricing and claims assumptions.

### Claim events

Each section of each policy produces its claims independently, from its own block of `claims.sections`. All three presets have four sections: `own_damage`, the insured vehicle, `third_party_property`, damage to other people's vehicles and property, `third_party_injury`, bodily injury to others, and `weather`, hail and storm damage to the insured vehicle, which arrives in book-wide events (see "Loss events" below). The severity draw below fixes the claim's true ultimate cost; no later stage changes it, though a reopen adds a separate second amount.

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 480}}}%%
flowchart TD
    count["each section: number of claims, Poisson<br/>base_frequency × risk factor<br/>× share of the cover inside the run window<br/>× the section's mean change-over-time factor over it, if set;<br/>an events section: one per event that hits the policy"]
    occurrence["occurrence date:<br/>uniform over the cover inside the window, weighted by<br/>the section's change-over-time factor if set,<br/>or over the event's days the policy is in force"]
    report["report date = occurrence + lognormal lag<br/>report_lag: median, sigma;<br/>in the holiday window, chance seasonal_holiday.report_share<br/>of moving to the same day next month;<br/>rolled to a business day with business_days.roll_reports"]
    kind{"severity kind?"}
    siLoss["sum_insured_lognormal: base-year sum insured<br/>× lognormal fraction, median median_fraction,<br/>sigma sigma"]
    lognormalLoss["lognormal: median median,<br/>sigma sigma, in start-year dollars"]
    paretoLoss["pareto: minimum scale,<br/>tail index alpha"]
    splicedLoss["lognormal_pareto: lognormal body, median median,<br/>sigma sigma, below scale; Pareto tail,<br/>index alpha, above it; continuous at scale"]
    index["claims inflation index<br/>each year × inflation.mean × LN(inflation.volatility),<br/>compounded from 1.0, smooth through the year"]
    trended["× the index at the occurrence date"]
    cap["sum_insured_lognormal only: capped at the sum insured,<br/>a total loss"]
    excess["the excess: the policy's,<br/>or 0 on a no_excess section"]
    pierce{"loss above<br/>the excess?"}
    dropped(["never reported"])
    ultimate["ultimate = loss - excess<br/>the claim's true cost"]
    limitCap["capped at the section's limit, if set"]
    closeDate["the claim opens on the report date, or the next business day;<br/>close date = opening + gamma lag, rolled to a business day<br/>close_lag: shape, mean mean_days<br/>× (cost in start-year dollars / size_reference) ^ size_elasticity<br/>× risk factor ^ risk_loading"]
    nilFlag["nil claim? probability nil_probability<br/>a nil claim's first episode pays nothing;<br/>a paying claim closes runoff.payment_delay_days later;<br/>a paying close in the holiday window, chance<br/>seasonal_holiday.payment_share of moving a month"]
    count --> occurrence --> report --> kind
    kind -- "sum_insured_lognormal" --> siLoss
    kind -- "lognormal" --> lognormalLoss
    kind -- "pareto" --> paretoLoss
    kind -- "lognormal_pareto" --> splicedLoss
    siLoss --> trended
    lognormalLoss --> trended
    paretoLoss --> trended
    splicedLoss --> trended
    index --> trended
    trended --> cap --> excess --> pierce
    pierce -- "no" --> dropped
    pierce -- "yes" --> ultimate --> limitCap --> closeDate --> nilFlag
```

Losses that do not exceed the excess are never reported, so the reported frequency sits below `base_frequency`. A section with `no_excess: true` takes no excess and pays every loss from the first dollar, as liability cover usually does: every preset's two liability sections, so third parties are paid in full. In the presets, report lags are short for own damage and property damage and longer for injury claims, so there are claims incurred but not yet reported to estimate. Own-damage and property-damage claims settle in weeks to months. Injury claims are rarer and heavy-tailed - a lognormal body of small claims under a Pareto tail (`lognormal_pareto`), whose share of claims keeps the density continuous where the tail starts - and settle in a slow long-tail regime calibrated to the matching Schedule P auto liability line, so paid losses keep developing at later ages; commercial injury settles more slowly than personal. Property damage is a lognormal in start-year dollars. Injury and property damage are capped at their per-claim limits (`limit`: $100,000 and $50,000 in the personal preset, $1m on both in the commercial preset, as a combined single limit would), which cover a claim's whole life, reopen included. A limit is nominal, a contract term that claims inflation does not trend, so inflation erodes it over the years; a claim settled at its limit settles like a claim of the limit's size. In every section, settlement time lengthens smoothly with claim size. A share of reported claims are nil - they close without any payment at their first close.

### Changes over time

`changes_over_time` is a list of changes to one claims section's frequency, or to the number of policies written. Each names its `target` (a section, or `policies`), the `factor` it arrives at, its start (`from`, a month such as `2025-01`, or `months_before_end`, which counts back from the period's last month, 1 being that month) and `over_months`, the months the level takes to get there.

```yaml
changes_over_time:
  - {target: third_party_injury, factor: 2.5, months_before_end: 24, over_months: 12}
  - {target: policies, factor: 1.5, from: "2024-07", over_months: 6}
```

The factor is the level relative to no change, not relative to the change before it: 1 is no change, 2 is double and 0 none at all. The level starts at 1. With `over_months: 0` it steps to the factor on the first day of the start month; otherwise it moves linearly in days from the previous level on that day to the factor on the last day of the ramp. It then holds until the target's next change. A change must start in the period, though its ramp may run past the end, and two changes of one target may not share a month. A change of a section that draws no claims is an error, and so is a change to policies written on a book with annual binders.

**Claim frequency.** A section's Poisson mean uses the level's sum over the days of the cover inside the window, and occurrence dates are drawn in proportion to the level, so a rising level adds claims late in it. On an events section it scales each event's hit probability by the mean level over the event's overlap with the policy's cover, capped at 1, so hits stop rising at the cap. Claims changes are unpriced: pricing never reads them, so premium does not follow and the loss ratio moves. The `motor-injury-surge` preset uses one for its injury surge.

**Policies written.** The level applies by cover start date, so the policies in force follow over the next year. The run writes the usual book, the one with no change, in full first. Each year's book grows from the usual size, so a change does not compound with growth.

- Where the level is below 1, each usual fleet (a policy, without a fleet book) is kept with probability equal to the level on its cover start, and dropped otherwise. Dropped policies leave gaps in the policy IDs.
- Where the level is above 1, a year adds fleets numbering its usual size times the mean increase (level less 1, where positive) over its days, rounded, with cover starts in proportion to the increase. The rounding is per year, so a small rise on a very small book adds nothing. Added policies are priced like any other, so premium follows exposure, and take IDs after the usual ones.

The usual policies never move when policies are added. Each added fleet is named by its year and its place among that year's added fleets, so a larger change of the same shape adds the same fleets and then more. Moving a ramp's start or changing its length redraws that year's added policies: their cover starts move, and their premium and claims with them.

### Projected vs actual

The browser page values a run at a month end in the period, the last one to begin with, and sets what four standard methods would have reserved beside what the claims went on to cost. It does this for the whole book and for each section of cover, gross of recoveries.

- The accident years are the calendar years from the start of the period to the valuation month. Each is read at the valuation month of its own and every later year, so age is in months from 1 January: 12, 24, ... when valuing at December, and 9, 21, ... at September.
- The paid triangle is cumulative gross paid. The incurred triangle is case outstanding plus gross paid. Both hold only what was dated by then.
- Premium is what each accident year had earned by the valuation date, on the section's share of premium for one section.
- The actual ultimate is what the claims that had occurred by the valuation month are paid in the end, including those not yet reported and any later reopen. Every reserve, actual included, is an ultimate less gross paid to date.

**Chain ladder.** Age-to-age factors are volume-weighted: the sum of the next column over the sum of this one, across the years that have both. A factor with nothing to divide by is 1. A year's ultimate is its latest amount times the product of the factors still ahead of it.

**Cape Cod.** With each year's share developed `p` = 1 / that product, the loss ratio is the sum of latest amounts over the sum of premium × `p`, and a year's ultimate is its latest amount plus loss ratio × premium × (1 - `p`). It needs earned premium.

Each method is run on paid and on incurred. Their limits:

- No tail factor: nothing develops beyond the oldest age, so any later development is missing from every year, most of all on long-tail sections in a short period.
- No trend, on-levelling, decay or judgement. One loss ratio is used for all years.
- A valuation month other than December leaves the last year with part of its months. It is developed with factors of its own, taken from the earlier years' claims occurring in the same months. Cape Cod's `p` for that year comes from them too.
- A period starting after January has a short first year. It is left out of the factors and the Cape Cod loss ratios and keeps its latest amount under Cape Cod. The factor into the oldest age, which only that year could give, is then 1.
- A cumulative factor of zero leaves nothing to divide by: chain ladder takes that year's ultimate to zero, while Cape Cod treats it as fully developed and keeps its latest amount.
- There is no result until there is at least one full accident year before the valuation year, and none for a book with annual binders.

One run is one draw: part of any difference is luck, so try another seed before trusting a small one.

### Loss events

A section with an `events` block - `weather` in the presets - draws its claims from book-wide events, such as hail storms, instead of each policy's own Poisson count. This is the generator's only event clustering: one event hits many policies within a few days, so its claims land in one or two origin months as a spike.

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 480}}}%%
flowchart TD
    events["each calendar year of the window, its own stream:<br/>number of events, Poisson per_year"]
    start["each event: start on a uniform day of the season,<br/>season_months from the first of season_start_month<br/>(all year when season_months is 0),<br/>lasting duration_days"]
    inForce{"policy in force<br/>during the event?"}
    skip(["not exposed"])
    hit{"hit? the policy's own section stream<br/>probability hit_share × risk factor<br/>× share of the event's days in force, at most 1"}
    miss(["no claim"])
    claimDraw["a loss on a uniform day of the event the policy is in force,<br/>then the claim simulation above: report lag,<br/>severity, excess, close lag, nil flag"]
    events --> start --> inForce
    inForce -- "no" --> skip
    inForce -- "yes" --> hit
    hit -- "no" --> miss
    hit -- "yes" --> claimDraw
```

A policy in force for a whole year expects `per_year × hit_share × risk factor` claims, which is how the `pricing` block's `events` prices the section. The events are drawn from the section's own root stream (`weather-events`) and the hits from the policy's own section stream, so adding an events section leaves every other section's claims and premium unchanged. In the personal and commercial presets weather has 4 events a year in the April-September hail season (`motor-injury-surge` runs them all year), each lasting 3 days and hitting 0.35% of the personal book, 0.3% of the commercial vehicles, at risk factor 1: 0.014 and 0.012 claims per policy-year, about 15% and 13% of own damage's frequency. Weather is sized off the sum insured like own damage, takes the policy's excess, reports within days and settles in weeks. A written-off vehicle yields salvage, but there is no at-fault third party to subrogate against (`no_subrogation: true`). Across seeds 1-30 of a 1998-2007 run (4,000 policies, 1,500 fleets) weather is about 9.5% of the personal preset's reported claims and 9.7% of its premium, and 7.8% and 6.7% of the commercial preset's. The realism check's references cannot speak for it: Schedule P's auto liability lines have no physical damage.

Claims inflation is a stochastic path: each calendar year's factor is a mean level (a per-line-of-business knob) times lognormal noise, compounding from the start year and drawn from its own labelled sub-stream so it stays reproducible and independent of the other stages. The index sits at each year's compounded value in the middle of the year and moves smoothly between years rather than stepping each 1 January.

### A claim's life

From occurrence to final close, with the optional reopen. A claim's dates, cost and any reopen are all drawn before its first transaction is written; the runoff then draws how the case and the payments get from report to close.

```mermaid
stateDiagram-v2
    state "Occurred, not yet reported<br/>(pure IBNR)" as Unreported
    state "Open, first episode<br/>revisions and interim payments" as FirstEpisode
    state reopens <<choice>>
    state "Reopened, second episode<br/>revisions and interim payments" as SecondEpisode
    state "Closed for good" as Settled
    state "Recoveries received" as Recovered
    [*] --> Unreported: occurrence date
    Unreported --> FirstEpisode: report date, the case opens
    FirstEpisode --> reopens: close date, the case released to zero
    reopens --> SecondEpisode: reopening.probability, after a lognormal lag,<br/>deferred a month at seasonal_holiday.report_share in the holiday,<br/>on a business day
    reopens --> Settled: otherwise
    SecondEpisode --> Settled: second close date, the case released to zero
    Settled --> Recovered: sections with recoveries, after a lognormal lag
    Settled --> [*]
    Recovered --> [*]
```

A closed claim can reopen once: the case is re-raised a lognormal lag (`lag_median_days`, `lag_sigma`) after the first close, a second episode develops and pays an additional amount, and the claim closes for good. The reopen's additional cost is `estimate_factor` times the claim's ultimate with `LN(estimate_sigma)` noise, capped at the cover the claim has left on own damage and on a section with a `limit` (a claim already paid up to its sum insured or its limit does not reopen), and the second close lag comes from the same close-lag regime as the first. A nil claim that reopens pays in its second episode. claims.csv shows the final close date; the reopen is visible in transactions as the case re-raised after a release to zero. Setting the reopen probability to 0 switches reopening off.

The simulation has no valuation date: every claim runs to closure. An extract at a valuation date is cut from the finished run (see "Valuation date" below), so the run it came from is the true outcome to test a reserving method against.

### Case estimates and payments

Each episode turns the claim's true cost into a ledger of `ESTIMATE` and `PAYMENT` rows:

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 480}}}%%
flowchart TD
    opening["the claim opens: the case is set<br/>ESTIMATE = ultimate × LN(case_adequacy_sigma) / case_adequacy_mean"]
    events["events on days strictly inside the episode<br/>revisions: Poisson, revisions_per_year × years open<br/>interim payments: none for a lump sum, chance settlement.lump_sum_probability;<br/>otherwise Poisson, payments_per_year × years open, sharing<br/>(1 - share) × ultimate by Dirichlet(concentration) weights in date order,<br/>share ~ Beta, mean settlement.share, settlement.concentration;<br/>a payment under min_payment is held over to the next,<br/>and the last is paid at close if it would leave less;<br/>payments at least payment_delay_days from the open,<br/>the close and each other;<br/>with business_days, every event on a business day,<br/>each bill rolled back to keep the delay;<br/>a payment in the holiday window, chance seasonal_holiday.payment_share<br/>of moving a month, held over to the close if that is too late"]
    nextEvent{"next event,<br/>in date order"}
    revise["ESTIMATE moves the case to<br/>remaining cost × case_adequacy_mean ^ (u - 1)<br/>× LN(revision_sigma × (1 - u)),<br/>u = elapsed share of the episode"]
    pay["PAYMENT, then an ESTIMATE<br/>releasing the same amount"]
    bill["payment_delay_days before each payment: a case<br/>short of it and of what is left after it is raised to cover both;<br/>until the payment, a revision may lower the case but not raise it"]
    settle["close date: a final PAYMENT of the remaining ultimate,<br/>then an ESTIMATE releasing the case to exactly zero"]
    opening --> events --> nextEvent
    nextEvent -- "revision" --> revise --> nextEvent
    nextEvent -- "bill" --> bill --> nextEvent
    nextEvent -- "interim payment" --> pay --> nextEvent
    nextEvent -- "close date" --> settle
```

The claim opens at a case estimate drawn around its ultimate - `case_adequacy_mean` (the `runoff` default, which a section may override with its own `case_adequacy_mean`, applying to its opening cases and every revision, reopens included) sets whether cases open deficient or redundant, which moves reserves and incurred development but never the loss cost - payments split the ultimate over the claim's life, and the case estimate is a noisy view of the remaining cost that settles as the claim ages. The opening bias decays over the claim's life rather than vanishing at the first revision, so incurred keeps developing in one direction - upward in the personal and commercial presets, whose cases open deficient - for incurred-based and IBNER methods to pick up. A nil episode draws revisions but no payments: its handler, who does not know it will pay nothing, revises the case around its current level, and the case is released to zero at close. A reopened claim's second episode opens at a reopen estimate drawn the same way as the opening case, and runs the same loop on the reopen's additional cost.

How a claim is paid follows its section's `settlement`. With chance `lump_sum_probability` a paying episode is paid in one settlement at close, and so is one that draws no interim payment. Otherwise the final settlement is a Beta-distributed share of the cost, with mean `share`, and the interim payments split the rest. In the presets about nine in ten own-damage claims and three in four property damage claims pay once; one paid in instalments ends on a small balance, about a quarter of its cost on average. Injury claims rarely pay once and usually end on their largest payment, a settlement of about 60% of the cost on average. An interim payment below `min_payment` is held over to the next, and the final settlement has the same floor: when the instalments would leave less than `min_payment` for close, the last one is paid with the settlement instead.

Every payment comes at least `payment_delay_days` after the last `ESTIMATE` that raised the case: the opening case at report, a reopen, a revision up, or the bill for the payment itself. A case short of a bill is raised that many days before the payment, and no revision in between raises it. Before an interim payment the case covers the payment and the handler's view of what is left after it, so a payment never clears the case of a claim still open. A paying claim and every reopen stay open that much longer, and payments come at least that far apart. The presets use 7 days, so no claim is paid within a week of being reported. With 0 there is no delay, and a payment above the case raises it on the day.

The ledger is a stream of events that every measure folds from. The first row of every claim is its initial case estimate on the day the claim opens - its report date, or with a business-day calendar the next business day - so the outstanding case at any time is the running sum of `ESTIMATE` amounts. Every payment carries a matching case reduction. At close the outstanding case is exactly zero and total paid equals the ultimate (zero for a nil claim that does not reopen), and no claim pays beyond its cover: the sum insured minus excess for own damage, the section's `limit` for a limited section. Gross paid is the sum of a claim's `PAYMENT` rows; net paid subtracts its `SALVAGE` and `SUBROGATION` rows; incurred is the outstanding case plus net paid.

An illustrative own-damage claim with an ultimate of 4000.00, an illustrative `case_adequacy_mean` of 0.90 and a drawn settlement share of 0.35. The amounts are made up, but they follow the rules above:

| Date | Type | Amount | Outstanding case | Gross paid | What happened |
| --- | --- | ---: | ---: | ---: | --- |
| 2001-03-14 | ESTIMATE | 4800.00 | 4800.00 | 0.00 | reported: 4000 × noise 1.08 / 0.90 |
| 2001-04-13 | ESTIMATE | -637.67 | 4162.33 | 0.00 | revision at u = 1/3: aims at 4000 × 0.90 ^ (-2/3), noise 0.97 |
| 2001-04-28 | PAYMENT | 2600.00 | 4162.33 | 2600.00 | interim payment: the whole 65% pool in one payment |
| 2001-04-28 | ESTIMATE | -2600.00 | 1562.33 | 2600.00 | the payment releases its own case |
| 2001-05-23 | ESTIMATE | -115.17 | 1447.16 | 2600.00 | revision at u = 0.78: aims at 1400 × 0.90 ^ (-0.22), noise 1.01 |
| 2001-06-12 | PAYMENT | 1400.00 | 1447.16 | 4000.00 | close: settles the remaining ultimate |
| 2001-06-12 | ESTIMATE | -1400.00 | 47.16 | 4000.00 | the payment releases its own case |
| 2001-06-12 | ESTIMATE | -47.16 | 0.00 | 4000.00 | the rest of the case is released to zero |
| 2001-12-09 | SUBROGATION | 3120.00 | 0.00 | 4000.00 | 180 days after close: net paid is now 880.00 |

Incurred ends each of those days at 4800.00, 4162.33, 4162.33, 4047.16 and 4000.00 - drifting down, because the case opened redundant - and falls to 880.00 when the subrogation arrives.

transactions.csv is emitted in claim-registration order, not date order: all of a claim's rows are written together, and because recovery rows can post-date a claim's close date, a later claim's rows can carry earlier dates. Sort by date yourself if your reserving tool expects a date-ordered ledger.

### Summer holiday

Claims handling slows over the summer holiday. The `seasonal_holiday` block takes a share of the reports and payments the simulation dates in the holiday window and moves each to the same day of the next month, on top of what that month already holds. The window is 15 July to 14 August for `hemisphere: northern` and 15 December to 14 January for `southern`; `none`, the default, switches it off.

- A report in the window moves with chance `report_share`. The close lag runs from the report, so the claim's whole timeline moves back with it. A reopen in the window moves the same way, and its episode with it, so fewer claims reopen during the holiday and more just after it.
- A payment in the window moves with chance `payment_share`: an interim payment, or a final settlement together with the close date it lands on. A nil claim's close pays nothing and stays. An interim payment moved past the claim's last day for one is paid with the final settlement instead.

A moved date always lands outside the window, so nothing moves twice, and no claim's cost changes. The personal and commercial presets use the northern summer (`motor-injury-surge` has it off), with half of reports and reopens and 60% of payments moved, so the slowdown is plain in monthly triangles and in single claim ledgers; these are judgement values, since Schedule P is annual and says nothing about months. Northern moves stay within the calendar year, so they show in the monthly triangles and leave the annual ones almost unchanged. Southern moves from late December cross the year end.

### Business days

Claims are processed on business days. With a `business_days.calendar`, every transaction and processing event - each case estimate, payment, close, reopen and recovery - falls on a business day of the market; a date that lands on a weekend or public holiday moves to the next business day. Occurrence dates never move.

- `calendar`: `none` (the default, off), `weekends` (Saturday and Sunday only), `us` (US federal holidays), `uk` (England and Wales bank holidays) or `za` (South African public holidays). Holidays come from each market's rules, with its weekend substitutes; one-off holidays, such as royal events or election days, and bank holidays moved in a particular year are not modelled.
- `roll_reports`: off, a report keeps the day it is made, and a claim reported at a weekend or on a holiday is opened, with its case, on the next business day; on, the report date itself moves to the next business day. `claims.csv` shows the report date; the claim's first transaction is on the day it opens.

The close lag runs from the day the claim opens. A payment's bill rolls back to the business day before, so every payment still comes at least `payment_delay_days` calendar days after the case was last raised. Interim payments and revisions roll before the hold-over rules apply, and a revision rolled onto the close is dropped. Rolling takes no random draws, so `none` reproduces the output without the block exactly. All three presets use `us`; the personal preset leaves reports on any day, as policyholders report motor claims at weekends, and the commercial preset rolls them, as fleets report through an office or broker. Weekend and holiday work lands on the next business day, so Mondays carry about two and a half days' processing.

### Recoveries

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 480}}}%%
flowchart TD
    closed["claim at its final close"]
    eligible{"section with recoveries<br/>and paid above zero?"}
    noRecovery(["no recoveries"])
    totalLoss{"sum-insured total loss<br/>paid in its first episode?"}
    salvage{"salvage?<br/>salvage.probability"}
    salvageRow["SALVAGE = gross paid × Beta share<br/>mean_share, concentration<br/>dated final close + lognormal lag,<br/>rolled to a business day"]
    subrogation{"subrogation?<br/>subrogation.probability;<br/>never on a no_subrogation section"}
    subrogationRow["SUBROGATION = gross paid × Beta share<br/>mean_share, concentration<br/>dated final close + lognormal lag,<br/>rolled to a business day"]
    done(["done: total recovered<br/>always below gross paid"])
    closed --> eligible
    eligible -- "no" --> noRecovery
    eligible -- "yes" --> totalLoss
    totalLoss -- "yes" --> salvage
    totalLoss -- "no" --> subrogation
    salvage -- "yes" --> salvageRow --> subrogation
    salvage -- "no" --> subrogation
    subrogation -- "yes" --> subrogationRow --> done
    subrogation -- "no" --> done
```

Claims in a section with `recoveries: true` - own damage and weather, in the presets - can yield subrogation (the payout is recovered from an at-fault third party), unless the section sets `no_subrogation: true`, as weather does: hail has no at-fault third party. Total losses on a sum-insured section, where the vehicle is written off at its sum insured less excess, can yield salvage (the wreck is sold; a liability claim settled at its limit leaves none). Each is a Beta-distributed share of the claim's gross paid, so salvage is sized off the vehicle's value, received a lognormal lag (`lag_median_days`, `lag_sigma`) after the final close date - subrogation typically much later than salvage. Recoveries are pure cash events: the case estimate stays gross, and a claim's total recovered is always below its gross paid. Recovery rows are the only transactions dated after a claim's final close. Setting a recovery type's probability to 0 switches it off.

### Reproducibility

Every independent decision is drawn from its own labelled sub-stream keyed by the seed and a label path. Each label hashes its parent's key, so a stream's draws depend only on the seed and its path, never on how much any other stream drew:

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 480}}}%%
flowchart LR
    seed(["seed"])
    book["book"]
    bookStreams["book-size<br/>pricing-adequacy<br/>policy-1, policy-2, ...<br/>fleet-1, ..., on a fleet book<br/>with changes to policies written:<br/>kept-1, ... and added-year-1, ..."]
    inflation["inflation"]
    events["weather-events<br/>one per events section"]
    claims["claims"]
    claimStreams["claims-policy-1, ..."]
    sectionStreams["own_damage<br/>third_party_property<br/>third_party_injury<br/>weather"]
    holidayStreams["seasonal-holiday"]
    reopening["reopening"]
    reopenStreams["reopen-claim-p1-s0-1, ..."]
    caseEstimate["case-estimate"]
    caseStreams["case-estimate-claim-p1-s0-1, ..."]
    runoff["runoff"]
    runoffStreams["runoff-claim-p1-s0-1, ..."]
    recovery["recovery"]
    recoveryStreams["recovery-claim-p1-s0-1, ..."]
    recoveryKinds["SALVAGE<br/>SUBROGATION"]
    seed --> book --> bookStreams
    seed --> inflation
    seed --> events
    seed --> claims --> claimStreams --> sectionStreams
    seed --> reopening --> reopenStreams
    seed --> caseEstimate --> caseStreams
    seed --> runoff --> runoffStreams
    sectionStreams & reopenStreams & runoffStreams --> holidayStreams
    seed --> recovery --> recoveryStreams --> recoveryKinds
```

The same seed and config therefore produce byte-identical output, and toggling a knob is invisible to unrelated draws: changing one section, adding one after the others, or turning nil claims, reopening, salvage, subrogation, the summer holiday or business days on or off, never reshuffles the draws of any other claim or stage. Each claim's later streams are labelled by its policy, section and place among that section's losses on the policy (`p<policy>-s<section>-<n>`, where an added policy goes by its year and place, not its ID), not by its `claim_id`, which follows the order claims are reported in: a setting that moves report dates renumbers claims without redrawing their case estimates, payments, reopens or recoveries. (Salvage and subrogation amounts remain linked through the rule that a claim's total recovered stays below its gross paid, which is an accounting constraint, not a random draw.)

### Monthly triangles and exposure

The two aggregate files are folded from the dataset, never simulated:

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 480}}}%%
flowchart TD
    ledger[("claims.csv and transactions.csv")]
    policies[("policies.csv")]
    fold["fold each claim's rows into the month they fall in<br/>paid: PAYMENT<br/>paid_net: PAYMENT - SALVAGE - SUBROGATION<br/>incurred: ESTIMATE + PAYMENT - SALVAGE - SUBROGATION<br/>reported_count: claims, by report month"]
    grid["monthly grid<br/>origin month × development month,<br/>incremental, run to full runoff"]
    trianglesCsv[("triangles.csv<br/>on the chosen origin basis")]
    exposure["exposure by origin month<br/>premium, policy-years, policy count<br/>earned day pro-rata, or written at inception"]
    exposureCsv[("exposure.csv")]
    annual["annual triangles, accident years only<br/>10 development years, later development<br/>folded into the last<br/>the UI's triangle tab"]
    ledger --> fold --> grid --> trianglesCsv
    policies --> exposure --> exposureCsv
    grid -- "coarsened" --> annual
```

`triangles.csv` is one row per (origin month, development month) cell:

```
origin_month,dev_month,paid,paid_net,incurred,reported_count
```

Cells are **incremental**, not cumulative - the movement in that development
month - so they aggregate up by simple addition: sum cells into quarters or
years, or take a running sum along a row for the cumulative triangle. Development
months are numbered from 1, where 1 is the origin month itself, and run to full
runoff, so the file includes development after the period ends. With
`--valuation-date` it holds only the rows where `origin_month + dev_month - 1`
is at or before the valuation month. Every cell is written, zeros included, so the
grid's extent is explicit.

`paid` is gross of recoveries, `paid_net` subtracts salvage and subrogation, and
`incurred` is gross case plus net paid. `reported_count` counts claims in the
development month they were **reported**, not the month they occurred.

`exposure.csv` is one row per origin month on the same axis:

```
origin_month,premium,exposure_units,policies
```

`--origin-basis accident` (the default) keys a claim on the month it occurred and
reports exposure earned in each month, day pro-rata. `--origin-basis
underwriting` keys a claim on its policy's inception month and reports exposure
written in that month, so a policy's whole premium and whole term land at
inception. `--origin-basis binder` keys on the
binder year and is for a configuration with annual binders, such as
`data/property.yaml` (see `data/property-calibration.md`). The basis governs
these two files only: the annual triangles and the
realism check stay on the accident basis, because the Schedule P reference data
is an accident-year presentation.

On the underwriting basis, a policy incepting before the period has no origin
month, so neither its premium nor its claims appear. Exposure is written in full
at inception while the claim occurrences scored against it stop at the period's
last month, so the final twelve origin months carry a full policy-year of premium against a fraction of
a policy-year of claims and read as immature by construction. The accident
basis does not have this asymmetry: exposure and claims are both truncated the
same way at the period's last month. A book with annual binders keeps its claims
after the period, so its underwriting basis is not cut short in this way.

### Valuation date

`--valuation-date` cuts the finished run at a month end and writes only what an
insurer would have held then. It draws nothing, so the run behind it is the same
run with or without it.

- A policy is known once its cover starts, and a claim once it is reported.
- A claim shows the episodes opened by the date. It is open from its report until
  its latest episode closes, and a claim closed by the date that reopens later
  shows as closed. Paid, recovered and outstanding are folded from its
  transactions to the date. A claim reported when the office is shut is opened on
  the next business day, so at the date it can be reported with no case yet.
- Claim IDs follow report order, so the known claims are numbered from 1 without
  gaps. Transactions are renumbered, because they are numbered claim by claim and
  the gaps would show how many movements each claim has to come. Policy IDs are
  kept so the two runs join, so a cut inside an underwriting year leaves gaps where
  policies have not incepted yet.
- The triangle keeps the cells up to the valuation month and the exposure its
  origin months. The date must be a month end so both are whole months.
- On a book with binders or premium reporting, what is known of a policy depends
  on the declarations processed, not its inception, so a valuation date is an
  error there.

## Parameters per line of business

All behavior is driven by a YAML file mapped to the `LineOfBusiness` domain object - see `internal/infrastructure/config/motor-personal.yaml` and `motor-commercial.yaml` beside it for the annotated presets. The top-level blocks are `book`, `pricing`, `claims`, `runoff`, `seasonal_holiday` and `business_days` - `pricing` holds the insurer's assumed loss cost, kept separate from the `claims` block that generates the true experience. Both list the line's sections of cover under `sections`, by the same names in the same order: each claims section sets its own frequency, or the book-wide `events` it draws its claims from, severity, per-claim `limit`, whether it takes the excess (`no_excess`), report lag, close lag, how its claims are paid (`settlement`) and recovery eligibility (`recoveries`, `no_subrogation`), and an optional case adequacy mean (`case_adequacy_mean`). An optional top-level list, `changes_over_time`, moves claim frequency or policies written during the run (see "Changes over time" above). The YAML holds simulation parameters only. The optional realism check's reference and sections are chosen when it is run, not in the YAML. A new short-tail class is a YAML file for the CLI (`generate --config my-lob.yaml` is pure YAML, no code changes); surfacing it as a UI preset also needs the YAML embedded and registered, with a description, in the preset registry in `internal/infrastructure/config/config.go`.

## Assumptions and known simplifications

The model deliberately trades some realism for a clean, reproducible engine. The main simplifications a reviewer should know about:

- **Own-damage severity trends at the claims index only and is capped at the sum insured.** Own-damage losses are sized off a fixed base-year sum insured, trended by the claims-inflation index at the occurrence date alone, and capped at the policy's sum insured - so own damage and third party share the single claims-inflation trend and own damage can never exceed the cover. Third-party losses (property damage and injury) carry the same claims-inflation index and are not capped at the sum insured; the policy pays each up to its section's nominal `limit`.
- **Case adequacy bias decays on a fixed path.** Every claim's case closes the adequacy gap the same way, geometrically to parity at close, so case development is systematic and smooth; real case reserving also shifts with handlers, claim types and reserving reviews.
- **Nil claims draw severity and probability independently of claim size**; real withdrawn or nil claims skew small.
- **Business-day calendars are rule-based.** The `us`, `uk` and `za` calendars follow each market's standing holiday rules; one-off holidays and bank holidays moved in a particular year are not modelled, and every business day has the same capacity, so work rolled off a weekend lands on the Monday in full.
- **Event clustering is one simple weather model.** An events section's claims cluster in book-wide events of a fixed length, starting uniformly through a fixed season, and every policy in force is equally exposed apart from its risk factor: there is no geography, so an event's footprint is a random share of the whole book, and the vehicles of one fleet are hit independently. Event counts are Poisson with no year-to-year correlation, and an event's size varies only through its hit draws. Every other section's occurrences are uniform within each cover period, unless the section has a change over time, and independent across policies (the only other cross-policy link is the shared inflation path).
- **Only frequency and policies written change over time.** Severity, mix, case handling and pricing have no dated changes.
- **Seasonality is the summer holiday and the weather season only.** The holiday window is fixed per hemisphere, and moves reports and payments only; case revisions keep their dates.
- **Each year's book is an independent cohort** - no policy renews, so per-policy claim histories never correlate across years.
- **A fleet is fixed for its policy year.** Its vehicles share the fleet's cover dates, excess and the level of their values and risk, and no vehicle joins or leaves mid-term.
- **The presets' pricing assumptions start from the claims parameters.** Each shipped `pricing` block uses the same values as its `claims` block, so the book carries no systematic mispricing and its loss ratio lands around `target_loss_ratio`: across seeds 1-40 the personal preset's whole-book ultimate loss ratio, gross of recoveries as pricing is, fell between 0.93 and 1.08 times the target, and the commercial preset's between 0.91 and 1.09, mostly from the simulated inflation path; for the personal preset net of recoveries, the basis the realism check uses, it was about 0.83-0.97 times the target. A small `adequacy_volatility` (0.03) scatters each underwriting year's pricing around the target. Real cycles are larger and persist across years, which this independent per-year noise does not model. Set the `pricing` block away from the claims values to model underpricing, overpricing, or adverse experience. One small built-in gap: the reopen uplift ignores the cap that holds a reopen within the cover left, on own damage or a limited section, so claims near their limit are slightly overpriced.

## The realism check

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 480}}}%%
flowchart TD
    dataset["generated dataset"]
    profile[/"your choices<br/>a Schedule P line and the sections to compare"/]
    section["chosen sections together<br/>their claims against<br/>each policy's premium for them"]
    triangles["accident-year triangles, 10 development years<br/>paid net of recoveries,<br/>incurred: paid plus case, earned premium"]
    metrics["paid age-to-age factors<br/>incurred age-to-age factors<br/>paid to date as a share of paid at age 10<br/>ultimate loss ratio<br/>loss-ratio drift between the two halves<br/>of the accident years"]
    references[("the line's Schedule P companies, accident years 1998-2007,<br/>steady premium and reinsurance<br/>private passenger auto: 45, $5m a year and up<br/>commercial auto: 41, $1m a year and up")]
    bands["P5-P95 band for each metric<br/>across the companies,<br/>drift relative to their median"]
    result(["metrics inside their band,<br/>and the sections' share of gross paid"])
    dataset --> section --> triangles --> metrics --> result
    profile --> section
    profile --> references
    references --> bands --> result
```

The check is optional and belongs to the user, not to a preset: nothing is
compared until you choose a reference and the sections to compare, in the UI's
"Realism check" tab or with `claimsgen check`. It compares a run with
the P5-P95 range across Schedule P companies in the CAS loss reserving database
(accident years 1998-2007), on one of two lines. It compares the run's whole calendar years, whichever years they are, with those accident years. It names any part year it leaves out, and needs at least one whole year. The ranges are constants in
`internal/application/reference_ranges.go`; the repository does not hold the
data (see `tools/reference-ranges/README.md`):

- `private_passenger_auto`: Part 1B, private passenger auto
  liability/medical. It includes bodily injury and property damage liability,
  personal injury protection, medical payments and uninsured motorist.
- `commercial_auto`: Part 1C, commercial auto/truck liability/medical.

Both lines exclude physical damage, which is Part 1J and has no 10-year
history. Compare liability sections with them - `third_party_property` and
`third_party_injury` in the presets - and leave own damage and weather out. The
chosen sections are compared together: their claims against their share of
premium. The result states their share of the run's gross paid, which is how
much of the run it speaks for. On the default runs the two liability sections
are 29% of gross paid in `motor-personal` and 46% in `motor-commercial`.

A metric outside its band is not an error. It means the configuration develops
differently from those companies, which may be what you want: the injury surge
preset pushes the loss-ratio drift out of its band by design. Nor is a run
inside every band proof that it is realistic: the check says nothing about
claim frequency and size on their own, or about sections you left out.

Schedule P losses are net of reinsurance and include defence costs, and they
are compared with net earned premium. The generated losses are gross of
reinsurance and exclude defence costs, which the presets' calibration absorbs
implicitly.

Each line's pool is the companies with every accident year known to age 10
that its criteria select: clean triangles, with no negative cumulative paid or
incurred and no accident year without any, the first two dataset selection
rules of the multiplicative-error chain ladder paper; net premium steady
across the years and a steady
reinsurance programme (coefficients of variation of net premium and of the
net-to-direct premium ratio under Meyers' limits for the line, CAS Monograph
1, 2015: 0.45 and 0.125 for personal auto, 0.399 and 0.125 for commercial
auto), at least a size floor of net premium a year, so claim sampling noise in
small books does not set the band edges, and no reinsurers. Of 121 private
passenger auto companies, the rules keep 45 at $5m a
year and up. Commercial auto companies are smaller: of 137,
the rules keep 41 at $1m a year and up, where a $5m
floor would keep 25, too few for steady P5-P95 bands. No commercial auto
reinsurer passes the limits.

Paid and incurred age-to-age development factors, paid to date at each age as a
share of paid at age 10, the ultimate loss ratio, and the loss-ratio drift
between the two halves of the accident years are compared with the P5-P95 bands
observed across those companies. The paid shares score the pattern the factors
compound to, so a book at the same edge of every factor band still falls outside; both
sides take them on the fully developed square. Schedule P values every company
at age 10, so the check drops generated development after age 10 rather than
folding it into the last age, and completes each company's triangles to age 10
with its later reported development: every accident year is compared at the same
age on both sides, and the loss ratio is not scored on immature recent years.
Incurred is reported incurred on both sides, as Meyers defines incurred
losses: each company's Schedule P incurred less its bulk and IBNR reserves
(Part 2 less Part 4), against the generated paid plus case. Neither side
counts claims not yet reported, a company's bulk reserve, held early and
released later, does not move the incurred factors, and the loss ratio and
its drift are taken on reported incurred at age 10. A backstop filter drops any company carrying no scorable signal. The paid comparison is net of
recoveries, matching how Schedule P reports paid losses. The
drift band is each company's drift over the pool's median: the accident years
span the 2001-2004 hard market, which improved most companies' later years
alike, and the generator models no market cycle, so the band keeps the spread
between companies and leaves out the level they share.

Separately from the check, two development tests keep the shipped presets
calibrated. `TestPresetsAreRealistic` requires each preset's two liability
sections to stay inside the bands of the matching line across several seeds.
`TestPresetHasNoSystematicLossRatioDrift` switches the model's inflation and
pricing noise off and requires the loss ratio to stay flat, which catches
systematic drift such as pricing and claims inflation trending apart. The
injury surge preset's surge is deliberate drift, so both tests run it with
`changes_over_time` cleared.
