# claimsgen

claimsgen generates fully synthetic, transaction-level insurance claims data for
reserving research, teaching, demonstrations and testing. It runs on your own
machine, from the command line or a local browser page. Nothing in the output is
real, so there are no data governance concerns.

One run simulates a book of business - policies, claims, and every case estimate
movement, payment and recovery - and adds up the monthly triangles and exposure
from it.

**Before you use the data:**

- **It is fully developed unless you ask for a valuation date.** Every claim runs
  to closure, including development after the last accident year. Add
  `--valuation-date` to get what an insurer would have known at a month end, and
  compare your reserves with the full run (see
  [Reserve it at a valuation date](#reserve-it-at-a-valuation-date)).
- **The presets are illustrative.** They are not industry averages or any
  insurer's data. [Presets](#presets) says which numbers were calibrated and
  which are judgement.
- **It is reproducible.** The same version, seed and settings give
  byte-identical files.

## Quickstart

You need [Go](https://go.dev/dl/) 1.26 or later. There is no release to download
yet.

```
git clone https://github.com/le-marais/claimsgen.git
cd claimsgen
go build ./cmd/claimsgen
./claimsgen
```

Your browser opens on the claimsgen page. Choose a preset and hit Generate, then
[tune the simulation](#tune-a-simulation). On Windows the program is
`claimsgen.exe`, and double-clicking it does the same.

To write the files from the command line instead:

```
./claimsgen generate
```

That writes the default personal motor book, January 2017 to December 2026 with
20,000 policies written in 2017, into `./output/` (about 28 MB).

## Tune a simulation

The browser page lets you change what happens to a book and see what that does
to the reserves standard methods would set.

1. Choose the period with **From** and **To**. The default is January 2017 to
   December 2026, and a run can start or end part way through a year.
2. Change something: a setting under **Line of business parameters**, or a row
   under **Changes over time**.
3. Hit **Generate**.
4. Read the **Projected vs actual** tab, adjust, and Generate again. The tab
   shows how the last run did beside this one.

![Projected vs actual for the injury surge demo, with the last run beside it](docs/screenshots/ui-projection.png)

### Changes over time

**+ Add change** adds a row with four settings:

- **Applies to** - the claim frequency of one section of cover, or the number of
  policies written.
- **Factor** - the level compared with no change. 1 is no change, 1.5 is half as
  much again, 0.5 is half and 0 is none. The browser accepts up to 100.
- **From** - the month the change starts. It must be inside the period. When you
  change the run's **To**, every change on the page moves by as many months,
  including months you typed.
- **Over months** - how long the level takes to reach the factor. 0 means at
  once.

A change holds until the next change to the same thing, so add a second row with
factor 1 to go back to normal. Two changes to the same thing cannot share a
month.

**Claims changes** are not priced. Premium does not allow for them, so the loss
ratio moves.

**Changes to policies written** move premium and claims together. They act on
the date cover starts, so the number of policies in force follows over the next
year.

- Adding policies leaves the usual policies and their claims as they were.
  Claim and transaction numbers can change.
- The number added is rounded for each year, so a small rise on a very small
  book adds nothing.
- Moving the start or the length of a rise gives that year's added policies new
  cover dates.

In your own YAML file the same changes look like this, for use with `--config`:

```yaml
changes_over_time:
  - {target: third_party_injury, factor: 2.5, from: "2025-01", over_months: 12}
  - {target: policies, factor: 1.5, from: "2024-07", over_months: 6}
```

### Projected vs actual

The tab values the run at a month end, chosen under **Valued at**. It starts at
the last month of the run. The methods see only what was known by then.

- Four methods are shown: paid and incurred chain ladder, and paid and incurred
  Cape Cod.
- **Reserve** is the method's ultimate less what had been paid.
- **Actual** is what the claims that had occurred by then went on to pay, less
  what had been paid.
- **Difference** is reserve less actual. A negative figure means the reserve
  falls short.
- **Cover** picks the whole book or one section.
- **Last run** shows the previous run's difference, and a line below names the
  settings you changed.

Below these are the figures by accident year and the triangle with its factors.
Amounts are gross of recoveries.

The methods are applied mechanically, with no judgement. There is no tail
factor, so the oldest accident year is treated as fully developed. There is also
no trend and no on-levelling. One run is partly luck: try another seed before trusting a
small difference. [docs/model.md](docs/model.md#projected-vs-actual) gives the
formulas and limits.

To try it, choose the **Injury surge demo** and Generate. Then change the
surge's factor from 2.5 to 3, Generate again and compare with **Last run**.

## Presets

| ID | Name | What it is | Default run |
| --- | --- | --- | --- |
| `motor-personal` (default) | Personal motor (illustrative, US) | A whole personal motor book, one vehicle per policy | 257,000 policies, 34,000 claims |
| `motor-commercial` | Commercial motor fleet (illustrative, US) | A whole commercial motor book written as fleets, one policy per vehicle | 936,000 policies, 117,000 claims |
| `motor-injury-surge` | Injury surge demo | The personal motor book with a surge in injury claims that premium does not allow for, to show why reserving by peril beats reserving by size | 257,000 policies, 34,000 claims |

All three are in US dollars, follow US federal holidays and use US-style
liability limits. "Motor" is auto, "excess" is the deductible, and "own damage"
is collision and the other physical damage to the insured's vehicle, apart from
weather.

**Main defaults.** Frequency is claims per 1,000 policy-years before small losses
drop out below the excess. Typical loss is the approximate median.

| Section of cover | Personal: frequency | Typical loss | Limit | Settles in | Commercial: frequency | Typical loss | Limit | Settles in |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Own damage | 96 | $2,400 | sum insured | 40 days | 90 | $2,800 | sum insured | 45 days |
| Third-party property | 30 | $1,800 | $50,000 | 80 days | 40 | $2,500 | $1m | 90 days |
| Third-party injury | 10 | $5,000 | $100,000 | 650 days | 12 | $10,000 | $1m | 900 days |
| Weather | 14 | $3,000 | sum insured | 50 days | 12 | $3,500 | sum insured | 55 days |

Premium targets a loss ratio of 72% for personal and 56% for commercial. The
result lands near the target, not on it. The browser page shows the same
defaults for whichever preset you choose, and the annotated files in
`internal/infrastructure/config/` explain every parameter.

**Where the numbers come from.** The third-party settlement lags and injury's
opening reserves, and the commercial preset's target loss ratio, were calibrated
so that the *liability* sections develop like US auto liability in Schedule P,
1998-2007. Claim frequencies and sizes, and everything about own damage and
weather, are judgement. In the default runs that judgement covers most of the
personal book: own damage and weather are 71% of its gross paid, and 54% of the
commercial book's.

**The injury surge demo** raises third-party injury claim frequency from x1.0 to
x2.5 over the 12 months before the run's last 12 months, and holds it there to
the end. On the default period the rise is January to December 2025. The surge is counted back
from the end of the period, so it follows the period you choose, which must be at
least 24 months. Claims inflation, pricing inflation and the summer holiday are off,
weather falls all year, and own damage, property damage and weather settle more
slowly than in `motor-personal`, so that peril alone drives development.

## Output files

A run covers the months of its period. Yearly figures are for calendar years, so
a period starting or ending part way through a year has a part year, labelled
like `2026 (Jan-Sep)`.

| File | One row per | Holds |
| --- | --- | --- |
| `policies.csv` | policy | fleet, cover dates, sum insured, excess, risk factor, premium. Includes policies whose cover starts up to 12 months before the period, to cover its first months |
| `claims.csv` | claim | policy, occurrence, report and final close dates, initial case estimate. Holds the claims that occur in the period, followed to closure |
| `transactions.csv` | transaction | claim, date, type (`ESTIMATE`, `PAYMENT`, `SALVAGE`, `SUBROGATION`) and amount. Rows are grouped by claim, not in date order |
| `triangles.csv` | origin month and development month | **incremental** paid, paid net of recoveries, incurred, and reported claim count |
| `exposure.csv` | origin month | premium, exposure in policy-years, policy count |

A book with annual binders, such as `data/property.yaml`, runs whole calendar
years only and is not cut to the period. Its `policies.csv` and `claims.csv`
also hold policies and claims after the period ends. `triangles.csv` and
`exposure.csv` still have origin months up to the period's last month only.

`ESTIMATE` rows are movements in the outstanding case estimate, so a claim's
outstanding case is their running sum.

Optional files: `--section-detail` adds `claim_sections.csv` (each claim's
section of cover) and `exposure_sections.csv` (premium by origin month and
section). `--episodes` adds `claim_episodes.csv` (each claim's open and close
dates, with a reopening as episode 2).

[docs/model.md](docs/model.md#monthly-triangles-and-exposure) defines the
triangle and exposure measures in full.

## Reserve it at a valuation date

Run the same seed twice, once cut at a valuation date and once in full:

```
./claimsgen generate --seed 42 --valuation-date 2026-12-31 --out ./known
./claimsgen generate --seed 42 --out ./truth
```

Set reserves from `known`, then compare them with what the claims in `truth` went
on to cost. Policy and claim IDs match between the two. The valuation date must be
a month end. In `known`:

- `policies.csv` holds the policies incepted by the date, and `claims.csv` the
  claims reported by it. Claims not yet reported are only in `truth`.
- `claims.csv` has four more columns: `status` (`OPEN` or `CLOSED`), `paid`,
  `recovered` and `outstanding`. An open claim's `close_date` is blank. A claim
  reported but not yet opened also has a blank `initial_estimate`.
- A closed claim may reopen later in `truth`; nothing in `known` says so.
- `transactions.csv` is numbered afresh, so `transaction_id` does not match
  `truth`. Gaps in the original numbers would show how many movements were to come.
- `triangles.csv` stops at the valuation month: cells not yet observed are absent,
  not zero.

In the browser, choose a month end beside Download CSVs. Books with binders, such
as `data/property.yaml`, do not support a valuation date yet.

## Command line options

```
./claimsgen generate --preset motor-commercial --seed 42 --from 2017-01 --to 2026-12 --out ./output
```

| Flag | Meaning | Default |
| --- | --- | --- |
| `--preset` | a preset from the table above | `motor-personal` |
| `--config` | your own line of business YAML, instead of a preset | |
| `--seed` | master random seed | 1 |
| `--out` | output directory | `./output` |
| `--from` | first month of the run, as `YYYY-MM` | `2017-01` |
| `--to` | last month of the run, as `YYYY-MM` | `2026-12` |
| `--initial-book-size` | policies written in the first calendar year, or fleets on a fleet book | 20000 |
| `--origin-basis` | what the monthly triangles and exposure are keyed on: `accident`, `underwriting`, or `binder` for a configuration with annual binders | `accident` |
| `--valuation-date` | write only what was known at this month end, as `YYYY-MM-DD` | fully developed |
| `--section-detail`, `--episodes` | also write the optional files above | off |

## Browser page

`./claimsgen`, or `./claimsgen ui`, serves a page on your machine only and opens
it in your browser. It uses port 8080, or a free port when that is taken;
`--port` chooses one, and `--no-open` leaves the browser alone. Close the window
or press Ctrl+C to stop it.

It describes each preset, lets you choose the period, edit every parameter and
add changes over time, and shows per-year results, development triangles,
distributions and projected vs actual. Download CSVs saves the same five files
the command line writes, fully developed or as at a month end.

![The preset description shown before a run](docs/screenshots/ui-preset.png)

![Per-year results after a run](docs/screenshots/ui-summary.png)

| Development triangles | Distributions |
| --- | --- |
| ![Paid development triangle heatmap with age-to-age factors](docs/screenshots/ui-triangles.png) | ![Severity and lag distribution histograms](docs/screenshots/ui-distributions.png) |

## Use your own assumptions

Edit the parameters in the browser, or copy a preset's YAML from
`internal/infrastructure/config/`, change it, and run:

```
./claimsgen generate --config my-lob.yaml
```

A new short-tail class needs no code. `data/property.yaml` is a worked example
outside motor: delegated commercial property with binders and premium
declarations, described in
[data/property-calibration.md](data/property-calibration.md).

### Optional: check your settings against industry data

If you want a sense check, claimsgen can compare a run's claims development and
loss ratio with the range seen across US insurers in Schedule P. You choose the
reference and the sections, in the browser's Realism check tab or with:

```
./claimsgen check --config my-lob.yaml --reference private_passenger_auto --sections third_party_property,third_party_injury
```

The references are `private_passenger_auto` (45 companies) and `commercial_auto`
(41). Both are liability only, so leave physical damage out. A metric outside the
range is information, not an error, and the result says how much of the run it
covers. Only the whole calendar years of the period are compared, and the result
names any part year left out. [docs/model.md](docs/model.md#the-realism-check) explains the method and
its limits.

![The optional realism check](docs/screenshots/ui-check.png)

## Learn more

- [docs/model.md](docs/model.md) - how the simulation works, with diagrams, and
  its [known simplifications](docs/model.md#assumptions-and-known-simplifications)
- [docs/mission.md](docs/mission.md) and [docs/roadmap.md](docs/roadmap.md) -
  what the project is for and where it is going
- [docs/architecture.md](docs/architecture.md) - how the code is laid out

## Development

```
go test ./...
go vet ./...
golangci-lint run ./...
node --test tools/ui-tests/*.test.js
```

CI runs these, gofmt and `govulncheck` on every pull request. To regenerate the
screenshots, start the page with `claimsgen ui --port 8093 --no-open`, then run `npm install` and
`node screenshots.js` in `tools/screenshots`. It drives Chrome; set
`CLAIMSGEN_BROWSER=firefox` to use Firefox. Contributors should keep the living
docs in `docs/` current in the same pull request as a change: see "Living docs"
in `AGENTS.md`.

Pushing a version tag such as `v0.1.0` publishes a release. CI runs the checks,
builds every download with `tools/release/build.sh`, runs each one on the system
it is for, and checks that they all write the same files. A tag with a hyphen,
such as `v0.1.0-rc1`, publishes a trial release. A pull request does all of it
except publish.

## Licence and data source

claimsgen is under the [MIT licence](LICENSE).

The optional realism check compares a run with ranges derived from the Casualty
Actuarial Society's page
[Loss reserving data pulled from NAIC Schedule P](https://www.casact.org/publications-research/research/research-resources/loss-reserving-data-pulled-naic-schedule-p),
compiled for the CAS by S&P. Only the ranges are included here: the data itself
is not, and no company's figures are. See
[tools/reference-ranges](tools/reference-ranges/README.md) for how they were
worked out.
