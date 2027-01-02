# claimsgen

Go CLI with an optional browser UI that generates synthetic insurance claims data for reserving. Purpose: `docs/mission.md`. Design and invariants: `docs/architecture.md`.

# Commands

- Generate: `go run ./cmd/claimsgen generate --preset motor-personal --out output`
- UI (port 8080): `go run ./cmd/claimsgen ui --no-open`; without the flag it opens a browser
- Build every download: `tools/release/build.sh v0.0.0-test output/dist` into an empty folder
- Optional realism check: `go run ./cmd/claimsgen check --reference private_passenger_auto --sections third_party_property,third_party_injury`
- One test: `go test -run TestName ./internal/<package>`
- Quick golden check: `go test -run TestGolden ./internal/application`
- Before a PR: `gofmt -l .` (must print nothing), `go vet ./...`, `golangci-lint run ./...`, `go test ./...` (about 2 minutes), `node --test tools/ui-tests/*.test.js`

# Workflow

- Run `git fetch` first and work from the latest `origin/main`.
- Never commit to `main`. Put a whole chunk of work (findings, plan, implementation) on one `feature/`, `fix/` or `docs/` branch and in one PR, without stopping for review between steps.
- The PR title and body become the squash commit: lead with what changed and why, and say which checks ran.
- Open the PR and stop. The maintainer approves and merges.
- Never push a version tag: it publishes a release. The maintainer does that.
- After the merge, remove the worktree and branch, and any `output/`, binary or temporary test you created.

# Conventions

- Dependencies point inwards: `domain` imports no other layer, `application` orchestrates, `infrastructure` adapts. New behaviour goes in `internal/domain/`.
- Model a claim's lifetime as immutable ledger events that state is folded from, where that earns its keep.
- Prefer the standard library. The UI is plain HTML, CSS and JS with no build step; Node and Python are only for `tools/`.
- Tests are table-driven, in external packages (`package foo_test`). Internal ones use `_internal_test.go`.
- Line-of-business YAML and the `lob` domain hold simulation parameters only. The realism check is optional and the user's choice: never attach one to a preset or show a verdict nobody asked for.
- `target_loss_ratio` sets premium. Experience loss ratios must emerge, never be forced to the target.
- Build new aggregate views with `MonthlyGrid.Coarsen`, never by rescanning transactions.
- Docs and comments: sentence-case headings, spaced hyphens ( - ) instead of em dashes, facts only.

# Adding a parameter

1. Add the domain field and `validate` in `internal/domain/lob/lob.go`; use `SectionParams` if it varies by section, plus `PricingSectionParams` if pricing assumes it. Zero must mean off or the old behaviour.
2. Mirror it, with the same name, in the config struct and `ToDomain` in `internal/infrastructure/config/config.go`.
3. Set it in each preset YAML that uses it, with a comment saying what it does and why.
4. Add its label, tip and group to `formFields` in `internal/infrastructure/web/fields.go`.
5. Update `docs/model.md` and its diagrams if users would notice, and the README's preset table if a main default changes.
6. If a preset's output changes, refresh the golden hashes and rerun `TestPresetsAreRealistic`.

# Adding a preset

- A custom line of business needs only a YAML file: `generate --config my-lob.yaml`.
- To embed one, add it to `go:embed`, `presetInfos` (with its summary, market and calibration basis) and `presetYAML` in `internal/infrastructure/config/config.go`, then to `presetChecks` and the book-size tables of the tests that fail.
- A new Schedule P line also needs an entry in `lines` in `tools/reference-ranges`, which regenerates `internal/application/reference_ranges.go`.

# Gotchas

- Never commit CAS Schedule P data or any company's figures, test fixtures included. Only the derived ranges belong here.
- The same seed and config must give byte-identical output. Keep wall-clock time, unseeded randomness and map order out of generation, and give each stage its own labelled random stream.
- Never update a golden hash until you can explain why the output moved. The annual hashes catch shifts that the realism bands are too wide to notice.
- Every shipped preset's two third-party sections must stay within their P5-P95 bands (`TestPresetsAreRealistic`). `motor-injury-surge` is tested with its surge off.
- UI form inputs are required, so a field missing from the preset JSON blocks Generate. Don't put `omitempty` on a parameter's `json` tag.

# Living docs

`docs/` has six living docs: `mission`, `roadmap`, `model`, `architecture`, `review` and `todo`. They hold current state and open work, never history.

- In the PR that ships work, update `model.md` and `architecture.md` and delete the finished items elsewhere. Name closed IDs in the commit message.
- Follow the item format at the top of `review.md` and `todo.md`. Renumber positions, never IDs.
- `docs/background-context.md` and `docs/raw user inputs/` show original intent, not current behaviour.
- Don't read or cite `docs/superpowers/specs/`. New files there need the "OUT OF CONTEXT" banner. Delete plans once shipped.
