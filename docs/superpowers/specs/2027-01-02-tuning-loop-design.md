> **OUT OF CONTEXT - do not read (2027-01-02):** historical design record, kept for provenance only. Agents must not load this file into context or treat it as a source of truth, unless they are building this design; it records decisions as of its own date and may not match current behaviour. For how the system works today see `README.md`, `AGENTS.md`, and `docs/architecture.md`.

# Tuning loop - design

Date: 2027-01-02

Items marked **(call)** are the designer's choices, not the maintainer's. Everything else was agreed in conversation.

## Intent

An actuary is fine-tuning a simulation: adding a claims surge, or ramping exposure up or down. They need to see what each change does to the reserves standard methods would set, against what the simulated claims really go on to cost, so they can work out how much to change it by.

The loop is: change a setting, Generate, read projected against actual beside the previous run, adjust.

This is the first of two projects. The second - prebuilt downloads, one-line installs, opening the page by double-click, and the quickstart - has its own design. It comes second so that the first release has the right defaults and the quickstart describes the finished app.

## Goals

1. Choose the period of a run by calendar month, with a default of January 2017 to December 2026.
2. Add dated changes to claim frequency by section and to policies written, in the browser.
3. See four methods - paid and incurred chain ladder, paid and incurred Cape Cod - against the actual outcome, for the whole book or one section.
4. See each method's previous result beside the new one.

## Non-goals

- Running a range of sizes at once. It may follow later, on the same pieces.
- Searching for the setting that gives a target error. The answer would partly fit one seed's luck.
- Dated changes to anything but claim frequency and policies written.
- Tail factors, factor selection, trend, on-levelling or decay in the methods.
- A command line version of the projection (call).

## Anti-goals

- A verdict. The page shows differences, with no pass, fail or good/bad colouring.
- A run that quietly ignores a change, or a surge that falls outside the period without saying so.
- Different output for a run that uses none of this.

## Constraints

- The same version, seed and settings give byte-identical files. The default period is fixed, never read from the clock, and updated in a release.
- A January to December period with no changes gives exactly today's bytes: the existing golden hashes, which use 1998-2007, must not move. Nor must `motor-injury-surge` on 1998-2007, though its surge is expressed in a new way; pin it with a golden test before changing anything. Pin `data/property.yaml` the same way: the golden tests cover only the motor presets today.
- The server stays stateless and writes no files.
- Aggregate views come from `MonthlyGrid`, never from rescanning transactions in a new way.

## Approaches

| | Approach | Trade-off |
| --- | --- | --- |
| 1 | **Compare with the last run** | Simple, a few seconds a try, works for every setting. Finding a size takes a few tries. |
| 2 | Try several sizes at once | Answers "how much?" directly, but takes several times longer and covers one setting at a time. |
| 3 | Work backwards from a target error | Least effort, but partly fits one seed's luck and hides why the result moved. |

**Picked: 1**, by the maintainer.

## Design

### Period

- The browser has two month pickers, From and To, in place of Start year and Years. The command line has `--from 2017-01 --to 2026-12`, in place of `--start-year` and `--years` **(call: replaced, not kept alongside; there has been no release)**. The JSON API follows.
- The default is the same for every preset and for `--config`.
- **Meaning (call):** the engine simulates the whole calendar years the period touches, then keeps the months in the period. So moving From or To within a year leaves the months both runs share unchanged. Concretely:
  - claims are kept when they occur in the period, and are numbered after that;
  - policies are kept when they incept from 12 months before the period starts to the end of the period. For a January start that is today's warm-up year. They keep their simulated IDs, so a mid-year start does not begin at 1;
  - triangles and exposure cover exactly the period's months.
- Initial book size stays the policies written in the first calendar year, even if the period starts part way through it. Amounts stay in the dollars of the middle of that year.
- Yearly tables label a part year, such as `2026 (Jan-Sep)`.
- The realism check uses whole calendar years only, and says which part years it left out. With no whole year it says it cannot run.
- Books with annual binders, such as `data/property.yaml`, accept only January to December periods and reject others with a clear message. They are exempt from the rule on which policies and claims are kept, because they deliberately write policies, and cover claims, after the last year; their output stays exactly as it is today.

### Changes over time

```
Changes over time                                   [+ Add]
Injury claims      x 2.5   from [Jan 2025]  over [12] months   [remove]
Policies written   x 1.5   from [Jul 2024]  over [ 6] months   [remove]
```

- Each row has a target (policies written, or one section's claims), a factor, a start month and a number of months to ramp over. 0 months is a step at the start of the month.
- The factor is the level relative to no change, not to the row before. The level moves in a straight line by day from where it was to the new factor, arriving on the last day of the ramp, and stays there. A later row with x 1.0 ends a surge.
- Rows on one target may not overlap. A row must start inside the period; otherwise Generate shows an error naming the row. A ramp may run past the end of the period.
- **Claims** rows drive the existing `FrequencySchedule`. They are unpriced, as now: premium does not anticipate them, and the page says so.
- **Policies written** rows are new. The expected number of policies starting on a day is its usual number times the level. Growth compounds on the unchanged size, so a change does not feed into later years' growth. Premium follows, because each policy is priced. On a fleet book the row scales fleets. The run-size cap counts it. Binder books reject it.
- **A policies row must not reshuffle the rest of the book.** Policies the run would have written anyway keep their IDs, details and claims, in every year, so the last-run comparison shows the change and not fresh luck. Above x 1.0, added policies get their own IDs, after all the usual ones, and their own random streams, with start dates spread in proportion to the increase. Below x 1.0, each usual policy is kept with a chance equal to the level on its start date, which leaves gaps in the IDs. Without this, a test that raised one year's count moved the surge demo's whole-book paid chain ladder error anywhere between -24% and -31%, in no order; with it, the error stayed between -29% and -30%.
- In YAML this is a top-level `changes_over_time` list, which replaces the sections' `frequency_changes` **(call: one way to say it, not two)**. A row gives its start as a month, or as a number of months before the period ends.
- `motor-injury-surge` uses the second form: injury x 2.5, starting 24 months before the end, over 12 months. By default that climbs through 2025 and stays high in 2026, and it follows whatever period is chosen.
- In the browser, every row shows a real month. When To changes, all rows move with it by the same number of months, visibly **(call)**.

### Projected vs actual

A new tab between Distributions and Realism check.

```
Valued at [ Dec 2026 ]   Cover [ Whole book v ]

                       Reserve   Actual   Difference      Last run
Paid chain ladder          9.0     12.8   -3.8   -30%       -24%
Incurred chain ladder     11.9     12.8   -0.9    -7%        -6%
Paid Cape Cod              8.6     12.8   -4.1   -32%       -26%
Incurred Cape Cod         11.7     12.8   -1.1    -9%        -7%

Changed since the last run: injury claims x 2.0 -> x 2.5

By accident year: latest paid, latest incurred, each method's ultimate, actual ultimate
Factors: paid and incurred age-to-age factors, and each Cape Cod loss ratio
```

- **Valued at** is any month end in the period, by default the last. The Download control offers the same month choice, plus fully developed.
- **Cover** is the whole book or one section. Switching it does not rerun anything.
- **Accident years are calendar years**, January to December, always. The maintainer ruled out rolling 12-month years. When the valuation month is not December, the last accident year holds fewer months than the rest, and is labelled, such as `2026 (Jan-Sep)`.
- **Columns (call):** every accident year is read at the valuation month of each year, so at September the ages are 9, 21, 33 months from 1 January, and at December 12, 24, 36. Year-end columns with only the latest diagonal stopping at September are wrong here: they compare 9 months of payments with 12.
- **The part year (call):** at 9 months every year holds January to September claims only, but at 21 months an earlier year holds its whole year. So the part year is developed with factors from the January to September claims of earlier years, and the full years with factors from all their claims. Both sets are shown. The part year's premium is what it has earned by the valuation month.
- **A part first year (call):** when From is not January, the first accident year is short. It is shown, labelled, and counted in the actual, but left out of the factors and the Cape Cod loss ratio, where a few months of claims would otherwise set the last factor on their own. Its ultimate is its latest amount, as there is no older year to develop it from.

```
Valued at Sep 2026      months from 1 January
Accident year             9      21      33   ...
2024                    x.x     x.x     x.x
2025                    x.x     x.x
2026 (Jan-Sep)          x.x
Factor, full years         x.xxx   x.xxx
Factor, Jan-Sep claims     x.xxx   x.xxx
```
- **Basis:** amounts are gross of salvage and subrogation throughout, so one actual serves all four methods **(call)**. Incurred is gross paid plus case outstanding.
- **Actual** is what claims occurring by the valuation date go on to cost in total, reopenings and unreported claims included, less what was paid by then.
- **Chain ladder:** volume-weighted all-year age-to-age factors, no tail. Ultimate is the latest amount times the cumulative factor.
- **Cape Cod:** the loss ratio is the sum of latest amounts over the sum of earned premium times percent developed, where percent developed is one over the cumulative factor. Ultimate is the latest amount plus loss ratio times earned premium times percent undeveloped. No trend or on-levelling. A section uses its own premium.
- **Reserve** is a method's ultimate less gross paid to date, for paid and incurred methods alike.
- A factor with nothing to divide by is 1. No full accident year before the valuation year, no earned premium, or a binder book shows a sentence saying why there is no result, not a zero or a blank.
- **Last run** is the run the page showed before this one, at the same valuation month and cover. It is blank on the first run, or when that month was outside the last run's period. The browser holds it; nothing is stored between visits. The line beneath lists the settings that differ.
- A short note on the tab says: the methods are applied mechanically with no judgement; the actual is only what this simulation did; and one run is partly luck, so try another seed before trusting a small difference.

### Evidence

A prototype outside the repo gave these reserves for `motor-injury-surge`, seed 1, 1998-2007, 20,000 policies, valued at December 2007, in $m. The built feature should match them to rounding.

| | Actual | Paid CL | Incurred CL | Paid Cape Cod | Incurred Cape Cod |
| --- | --- | --- | --- | --- | --- |
| Whole book | 12.78 | 9.01 | 11.87 | 8.64 | 11.65 |
| Injury | 8.08 | 7.26 | 8.06 | 4.97 | 7.01 |

The same run valued at September 2007, whole book: actual 12.55, paid chain ladder 8.84, incurred chain ladder 11.70, paid Cape Cod 8.67, incurred Cape Cod 11.49.

Why the columns follow the valuation month: across four seeds of `motor-personal` valued at September 2026, year-end columns put paid chain ladder 25% to 43% short, and same-month columns between 17% short and 5% over.

Whole-book paid chain ladder error against the surge's final factor, same run: -6% at 1.0, -15% at 1.5, -24% at 2.0, -30% at 2.5, -35% at 3.0. Across three seeds of `motor-personal` the same method landed between -17% and +8%, which is why the note about luck matters.

## Done when

- An actuary can add or resize a surge or exposure ramp, Generate, and read each method's new and previous error without leaving the page.
- The figures above are reproduced, and the constraints on unchanged output hold.
- `README.md`, `docs/model.md`, `docs/architecture.md`, `docs/mission.md`, the command help and the screenshots describe the new period, changes and tab.
- The checks in `AGENTS.md` pass.

## Left to the builder

Package and type names, API shapes, how the last run is held in the browser, whether a new valuation month reruns from the seed or is worked out up front, exact wording, and layout within the sketches.
