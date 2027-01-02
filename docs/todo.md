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

## 2. R-15 (low) - an uncomputed loss ratio drift passes the realism check

- Where: `internal/domain/triangle/compare.go`, `Compare`
  (`Within: !ok || ...`).
- A loss ratio drift that cannot be computed counts as inside its range and
  shows as 0. A policies change of x 0 makes this easy to reach.
- Action: leave the metric out of the report when it cannot be computed.

## 3. R-16 (low) - the browser's run-size cap counts policies, not claims

- Where: `internal/infrastructure/web/server.go`, `checkRunSize` and
  `maxChangeFactor`.
- Own damage claims x 100 from the first month on the default book was
  accepted, took 66 s and left the server holding 3.9 GB.
- Action: cap the projected claims, or set a lower limit for claims factors.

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
and bound concurrent runs, since every generate, projection, check and download
request is a full run. The UI's run-size caps are sized for a mistyped form, not for an
attacker: revisit them here rather than assuming they carry over.
