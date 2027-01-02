# Reference ranges

This tool derives the ranges the optional realism check compares a run with.
They are hard-coded in `internal/application/reference_ranges.go`.

The ranges come from the Casualty Actuarial Society's loss reserving data:
Schedule P, accident years 1998-2007 with ten development lags. **This
repository does not hold or redistribute that data.** It holds only the P5-P95
range of each metric across 45 private passenger auto and 41 commercial auto
companies, and the code that works them out. You do not need the data to build,
run or test claimsgen.

## Regenerate the ranges

Do this only to change which companies are selected, add a metric or a line, or
take up a new release of the data.

1. Download the files from the CAS page,
   https://www.casact.org/publications-research/research/research-resources/loss-reserving-data-pulled-naic-schedule-p,
   under its terms, into a directory outside this repository. The current ranges
   come from the December 2025 update, downloaded on 2026-10-02:

   | File | Schedule P line | SHA-256 |
   | --- | --- | --- |
   | `ppauto_pos98-07.csv` | private passenger auto liability/medical (Part 1B) | `6e838f1e44c67218133ef1c8e28ca2b34b9f21ba4ee94de408c412638f798d96` |
   | `comauto_pos_98-07.csv` | commercial auto/truck liability/medical (Part 1C) | `5012bd4c9048e300669e2f4fc915850449099e159481b4c3349b574f6f00afe1` |

2. Run:

   ```
   go run ./tools/reference-ranges -dir ~/cas -out internal/application/reference_ranges.go
   ```

3. Run `go test ./...`. `TestPresetsAreRealistic` fails if a shipped preset no
   longer sits inside the ranges.

Never commit the CAS files. `.gitignore` leaves out their names as a safeguard.

## How the ranges are worked out

Each file has one row per company, accident year and development lag, in
thousands of dollars. Losses are net of reinsurance and include defence and cost
containment. Incurred is read as `IncurredLosses` less `BulkLoss` (Part 2 less
Part 4), the reported incurred Meyers uses (CAS Monograph 1, 2015, section 2), so
the ranges hold no bulk or IBNR reserves. Lags after the 2007 valuation come from
later annual statements, so every accident year is known to lag 10.

`lines` in `main.go` holds each line's selection rules, and `docs/model.md`
explains them. The 5th and 95th percentiles are taken across the selected
companies and rounded outward to four decimals.

## Acknowledgement

The CAS asks researchers who use the data to acknowledge in resulting
publications that they accessed the files from its page. The data was compiled
for the CAS by S&P Global Market Intelligence.
