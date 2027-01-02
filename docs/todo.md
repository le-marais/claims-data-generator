# Todo

Smaller or administrative items still to be done. This file lists open items
only: when an item is done, delete it and renumber the positions so the list
stays dense. The finding ID after each position is stable, so older references
still resolve against git history. Model and code review findings live in
`docs/review.md`; direction and sequencing live in `docs/roadmap.md`.

ID prefixes: **SL** simulation logic, **MF** mission fit, **R** robustness,
**RF** refactoring, **D** documentation, **L** low-severity security, **UX**
and **CI** merged items. Severity: **high** undermines the mission, **medium**
worth addressing soon, **low** fix when touching the area.

## 1. RF-15 (low) - sub-cent case releases on nil claims

- Where: `internal/domain/transaction/runoff.go`.
- The nil-claim runoff floors its case release at one cent to guarantee a
  close-date transaction.
- Action: if very small initial estimates ever become common, revisit the
  runoff's sub-cent behavior more broadly.

## 2. D-4 (medium) - no confirmed permission to redistribute the CAS data

- Where: `data/reference/schedule p/`, and the two auto files embedded in the
  binary by `data/reference/refdata.go`.
- The CAS page the files come from states no licence. It asks for
  acknowledgement only. The CAS website's general terms
  (https://www.casact.org/terms-use) allow viewing, printing and temporary
  storage for personal, noncommercial research, and require written permission
  for other use. They do not mention these data sets, so whether they apply is
  unclear. The repository is public and redistributes all six files.
- Action: ask the CAS. If permission is not given, have the user download the
  files and ship only the derived bands.

## Exposure milestone (conditional)

The security review's low rating depends on the tool staying loopback-only and
single-user. The server writes no files - a run comes back as JSON or as a zip
download - so nothing a request sends reaches the file system. What is
acceptable only on loopback: raw error strings in responses, serving without
read or write timeouts, and no bound on how many runs execute at once.

If the UI is ever bound beyond 127.0.0.1 or shared, all of that inverts at once.
Before any non-loopback deployment: add authentication; stop treating an absent
`Origin` header as trusted for state-changing requests; use an `http.Server`
with timeouts; return generic error messages while logging detail server-side;
and bound concurrent runs, since every generate and download request is a full
run. The UI's run-size caps are sized for a mistyped form, not for an
attacker: revisit them here rather than assuming they carry over.
