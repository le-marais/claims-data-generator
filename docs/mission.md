# Mission

## Pitch

An app that can easily be run on a local machine which generates realistic, fully synthetic insurance claims data for research, demonstrations and dummy placeholder data in models.

## The problem

Actuaries and researchers need individual claims data for research, demonstrations and as placeholder input to models. Real data is sensitive and hard to share, public datasets lack transaction-level detail, and ad-hoc scripts are not reusable. claimsgen produces realistic data on demand, and because nothing in it is real, there are no data governance concerns.

## Who it's for

Reserving actuaries and researchers in the wider actuarial community.

## What it does

One run simulates a class of business over a chosen period of months, January 2017 to December 2026 unless told otherwise, and writes five linked CSVs:

- `policies.csv` - the book of policies, with sum insured, excess, risk factor and premium
- `claims.csv` - claim events with occurrence, report and close dates and an initial case estimate
- `transactions.csv` - each claim's case estimate movements, payments and recoveries over its lifetime
- `triangles.csv` - monthly development triangles: paid, paid net of recoveries, incurred and reported claim counts
- `exposure.csv` - premium, exposure and policy count by origin month

Claim events are driven by exposure and policy details, report and settlement lags reflect the class of business, and the data carries the features of a real claims extract: nil claims, reopened claims, salvage and subrogation, and claims inflation across calendar years.

Every claim runs to closure, and a run can be cut at a valuation date to what an insurer would have known then, so reserves set on the extract can be tested against the true outcome. The same seed and parameters always produce byte-identical output.

Claim frequency by section and the number of policies written can be changed over time, such as a claims surge or a growing book. Claims changes are unpriced. The browser page then shows what paid and incurred chain ladder and Cape Cod would have reserved against what the claims went on to cost, beside the previous run, so a change can be tuned until it has the wanted effect.

The engine is parameterized per line of business. Personal motor and commercial motor ship as embedded presets, with a demo of an injury claims surge; a new class is a YAML file. The presets are illustrative whole books, not industry averages. Their liability sections are calibrated to develop like the matching CAS Schedule P auto line; their frequencies, severities and physical damage are judgement, and each preset says so.

It runs as a CLI (`claimsgen generate`) or as a local browser UI (`claimsgen ui`) that also describes each preset and shows summary stats, triangles, distributions and projected vs actual. An optional realism check compares a run's development and loss ratio with Schedule P companies, on the reference and sections the user chooses.

## Differentiators

- **Transaction-level realism** - full policy, claim and transaction detail resembling a claims system extract, not just triangles.
- **One parameterizable engine** - any short-tail class can be simulated with the same code by changing parameters.
- **Local and self-contained** - a single binary with the reference data embedded, no deployment or setup.

## Success

A user can generate a realistic personal or commercial motor dataset on their own machine and feed it into a reserving model, study or demonstration without manual fixes.

A first-time user can tell what each preset represents, which of its numbers are calibrated and which are judgement, and that the output is fully developed.

The third-party (liability) sections of each shipped preset stay inside the P5-P95 bands of the matching Schedule P companies, private passenger auto liability for personal motor and commercial auto liability for commercial motor. That is a test of the presets, not a requirement on a user's own configuration.

## Next

More lines of business, each a standard class with a CAS Schedule P line to calibrate its liability development against. Personal and commercial motor are the two auto lines; whether the engine extends to the long-tail lines is a later question. See `docs/roadmap.md` for status and sequencing.
