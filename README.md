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

You need [Go](https://go.dev/dl/) 1.26 or later. There are no prebuilt binaries
yet.

```
git clone https://github.com/le-marais/claims-data-generator.git
cd claims-data-generator
go build ./cmd/claimsgen
./claimsgen ui
```

Open `http://127.0.0.1:8080`, choose a preset and hit Generate. On Windows the
program is `claimsgen.exe`.

To write the files from the command line instead:

```
./claimsgen generate
```

That writes the default personal motor book, 10 years from 1998 starting at
20,000 policies, into `./output/` (about 28 MB).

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

**The injury surge demo** raises third-party injury frequency from x1.0 on 1
January 2006 to x2.5 on 31 December 2006, and holds it there. Keep those years in
the run. Claims inflation, pricing inflation and the summer holiday are off,
weather falls all year, and own damage, property damage and weather settle more
slowly than in `motor-personal`, so that peril alone drives development.

## Output files

| File | One row per | Holds |
| --- | --- | --- |
| `policies.csv` | policy | fleet, cover dates, sum insured, excess, risk factor, premium. Includes a warm-up year before the window, whose policies are in force when it opens |
| `claims.csv` | claim | policy, occurrence, report and final close dates, initial case estimate |
| `transactions.csv` | transaction | claim, date, type (`ESTIMATE`, `PAYMENT`, `SALVAGE`, `SUBROGATION`) and amount. Rows are grouped by claim, not in date order |
| `triangles.csv` | origin month and development month | **incremental** paid, paid net of recoveries, incurred, and reported claim count |
| `exposure.csv` | origin month | premium, exposure in policy-years, policy count |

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
./claimsgen generate --seed 42 --valuation-date 2007-12-31 --out ./known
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

In the browser, choose a year end beside Download CSVs. Books with binders, such
as `data/property.yaml`, do not support a valuation date yet.

## Command line options

```
./claimsgen generate --preset motor-commercial --seed 42 --years 10 --out ./output
```

| Flag | Meaning | Default |
| --- | --- | --- |
| `--preset` | a preset from the table above | `motor-personal` |
| `--config` | your own line of business YAML, instead of a preset | |
| `--seed` | master random seed | 1 |
| `--out` | output directory | `./output` |
| `--start-year` | first calendar year | 1998 |
| `--years` | number of calendar years | 10 |
| `--initial-book-size` | policies written in the first year, or fleets on a fleet book | 20000 |
| `--origin-basis` | what the monthly triangles and exposure are keyed on: `accident`, `underwriting`, or `binder` for a configuration with annual binders | `accident` |
| `--valuation-date` | write only what was known at this month end, as `YYYY-MM-DD` | fully developed |
| `--section-detail`, `--episodes` | also write the optional files above | off |

## Browser page

`./claimsgen ui` serves a page on your machine only (`--port` changes the port).
It describes each preset, lets you edit every parameter, and shows per-year
results, development triangles and distributions. Download CSVs saves the same
five files the command line writes, fully developed or as at a year end.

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
covers. [docs/model.md](docs/model.md#the-realism-check) explains the method and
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
```

CI runs these, gofmt and `govulncheck` on every pull request. To regenerate the
screenshots, start the page on port 8093, then run `npm install` and
`node screenshots.js` in `tools/screenshots`. Contributors should keep the living
docs in `docs/` current in the same pull request as a change: see "Living docs"
in `AGENTS.md`.

## Licence and data source

claimsgen is under the [MIT licence](LICENSE).

The optional realism check compares a run with ranges derived from the Casualty
Actuarial Society's page
[Loss reserving data pulled from NAIC Schedule P](https://www.casact.org/publications-research/research/research-resources/loss-reserving-data-pulled-naic-schedule-p),
compiled for the CAS by S&P. Only the ranges are included here: the data itself
is not, and no company's figures are. See
[tools/reference-ranges](tools/reference-ranges/README.md) for how they were
worked out.
