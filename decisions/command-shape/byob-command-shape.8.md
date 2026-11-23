---
id: byob-command-shape.8
title: A verify or doctor command reports honest verdicts
type: byob
priority: 2
status: open
parent: byob-command-shape
labels:
  - command-shape
  - errors
  - output
revisions:
  - version: v0.5.0
    kind: extension
    summary: Don't pin per-check verdicts over the committed corpus as a golden - CI runs verify --strict over the corpus; tests assert the verdict mechanism on planted subjects (the golden check lives in byob-testing.8)
---

## Description

Problem: a `mytool verify` (or `doctor`, or `check`) command is a gate.
Scripts and CI run it and trust its exit code. The easy version
reports every check as pass or fail, and that loses most of what a
reader needs. In the field, a downstream CLI's first verify was
rejected in review for two reasons:

- Several checks compared one function's sum of a slice with another
  function's sum of *the same slice*, because the loader built the
  checked graph from the facts it handed the checks. Perturbing a
  quarter of the amounts by large sums produced passes and exit 0.
- The checks saw only one partition of the data, so moving records
  into a neighbouring partition removed a large share of the
  published total while verify reported clean.

There's also a pull in the other direction. A gate that stays red
until someone finishes unrelated work gets commented out.

Idea: five statuses, decided in one place, and an exit code that
doesn't lie. The `vacuous` status is designed in from the start: a
check whose population is empty, because no record carries the field
yet, must not report pass. "It passed" and "there was nothing to
test" are different claims.

| Status    | Meaning |
|-----------|---------|
| `pass`    | ran over ≥ 1 subject; every one held |
| `fail`    | ran; something did not hold |
| `vacuous` | ran; had nothing to check (zero subjects) |
| `skipped` | did not run; its input was unavailable (e.g. needs `--full`) |
| `error`   | could not reach a verdict. A claim about the harness, not the data |

- **Checks observe; one function decides.** A check returns what it
  looked at: a subject count, the unit, the findings, and a summary
  for each outcome. A single `result()` picks the status. Findings are
  tested before the count, so findings over zero subjects is a *fail*
  (a bug in the check, and failing is the safe way to report it).
  Zero subjects is `vacuous`, never `pass`. An unknown status becomes
  `error`.
- **A check does no I/O.** Everything it reads is on a `Subject`
  loaded once, so each check is unit-testable with a fixture
  (byob-testing.7: prove each can fail).
- **Say what was examined.** Every result carries the subject count.
  A vacuous summary says what was absent ("no link carries a transfer
  ID"), not "0 subjects".
- **Vacuous is not green.** It's excluded from the pass count and
  fails the run under `--strict`. To make `--strict` usable today,
  allow *declared* exemptions. Each one names its reason and the work
  item whose landing retires it. A declaration whose check now reaches
  pass or fail is stale, and fails every run with or without
  `--strict`, so exemptions can't outlive their cause. `skipped` and
  `error` don't make a declaration stale. Neither does a check missing
  from a subset run.
- **Prefer independent witnesses.** A check that recomputes the
  producer's figure from the producer's own inputs catches drift, not
  wrong answers. Name such checks as ratchets. Where you can, check
  against something the producer didn't make, such as re-parsing the
  verbatim source token or confirming that a stored offset still
  points at it.
- **Exit codes are fixed.** 0 clean. A dedicated constant (say 4,
  clear of byob-errors.1's `ErrNoResults` 3) for "report not clean",
  meaning a fail, an error, a stale declaration, or vacuous under
  `--strict`. 1 when no report could be produced. 2 for bad flags
  (byob-errors.1). Never the failure count (see byob-errors.6).
- **The report is data.** `--json` emits the full report on Out
  (byob-output.2). The human summary goes to ErrOut.
- **The gate tests the corpus; tests test the gate.** CI runs
  `verify --strict` over the committed corpus, and that run is the
  only place real-data verdicts are asserted. Don't also pin them in
  `go test`. A downstream CLI kept a dozen tests that re-ran verify
  over its corpus and pinned the summaries; they were a second copy
  of the gate that every mapping change had to re-edit, and were
  deleted. Unit-test the mechanism instead, over planted subjects:
  each status is reachable, findings over zero subjects fail, a stale
  declaration fails every run, and the exit code follows the worst
  status (byob-testing.8).

Tradeoffs: five statuses and declarations are more machinery than
pass/fail, and contributors have to learn the vocabulary. It pays for
itself the first time a check silently stops having subjects. Without
the vacuous status, that looks identical to a check that holds.

## Design

```go
type Status string

const (
    StatusPass, StatusFail, StatusVacuous Status = "pass", "fail", "vacuous"
    StatusSkipped, StatusError            Status = "skipped", "error"
)

// conclusion is what a check observed; result decides the verdict,
// so no check can forget that "nothing to look at" is not a pass.
type conclusion struct {
    subjects int
    unit     string // "facts", "links"
    held     string // pass summary
    nothing  string // vacuous summary: what was absent
    findings []Finding
}

func (c conclusion) result() Result {
    switch {
    case len(c.findings) > 0: // before the count: findings over 0 subjects is a bug → fail
        return Result{Status: StatusFail, Subjects: c.subjects, Findings: c.findings,
            Summary: fmt.Sprintf("%d findings over %d %s", len(c.findings), c.subjects, c.unit)}
    case c.subjects == 0:
        return Result{Status: StatusVacuous, Summary: c.nothing}
    default:
        return Result{Status: StatusPass, Subjects: c.subjects, Summary: c.held}
    }
}

type vacancy struct{ reason, retiredBy string } // retiredBy: the work item, never empty

const exitReportNotClean = 4 // fixed: a count would wrap at 256; 3 is ErrNoResults

func (r *Report) Failed() bool {
    return r.Counts.Fail > 0 || r.Counts.Error > 0 ||
        len(r.StaleDeclarations()) > 0 ||
        (r.Strict && len(r.UndeclaredVacuous) > 0)
}
```

