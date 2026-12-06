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
    summary: Don't pin per-check verdicts over the committed corpus as a golden - CI runs verify --strict over the corpus; tests assert the verdict mechanism on planted subjects (byob-testing.8's correction carries the check for an existing golden)
---

## Description

Problem: scripts and CI trust a verify (or doctor, or check)
command's exit code, and plain pass/fail hides what a reader needs.
Downstream, a first verify passed with a quarter of the amounts
perturbed, because several checks compared two sums of the same
slice, and its checks never saw records moved into a neighbouring
partition, which cut the published total while verify reported
clean. A gate that stays red until unrelated work lands gets
commented out.

Idea: five statuses, decided in one place, and an exit code that
doesn't lie. "It passed" and "there was nothing to test" are
different claims.

| Status    | Meaning |
|-----------|---------|
| `pass`    | ran over ≥ 1 subject; every one held |
| `fail`    | ran; something did not hold |
| `vacuous` | ran; had nothing to check (zero subjects) |
| `skipped` | did not run; its input was unavailable (e.g. needs `--full`) |
| `error`   | could not reach a verdict. A claim about the harness, not the data |

- **Checks observe; one function decides.** A check returns its
  subject count, unit, findings and a summary for each outcome; a
  single `result()` picks the status. Findings are tested before
  the count, so findings over zero subjects fail (a bug in the
  check). Zero subjects is `vacuous`, never `pass`. An unknown
  status becomes `error`.
- **A check does no I/O.** It reads a `Subject` loaded once, so each
  check is unit-testable with a fixture (byob-testing.7: prove each
  can fail).
- **Say what was examined.** Every result carries the subject count.
  A vacuous summary names what was absent ("no link carries a
  transfer ID"), not "0 subjects".
- **Vacuous is not green.** It's excluded from the pass count and
  fails the run under `--strict`. Allow declared exemptions, each
  naming its reason and the work item that retires it. A
  declaration whose check now reaches pass or fail is stale and
  fails every run, strict or not. `skipped`, `error` and a check
  missing from a subset run don't make one stale.
- **Prefer independent witnesses.** Recomputing the producer's
  figure from its own inputs catches drift, not wrong answers; name
  such checks as ratchets. Where you can, check against something
  the producer didn't make, such as re-parsing the verbatim source
  token or confirming a stored offset still points at it.
- **Exit codes are fixed.** 0 clean. A dedicated constant (say 4,
  clear of byob-errors.1's `ErrNoResults` 3) for "report not
  clean": a fail, an error, a stale declaration, or vacuous under
  `--strict`. 1 when no report could be produced. 2 for bad flags.
  Never the failure count (byob-errors.6).
- **The report is data.** `--json` emits the full report on Out
  (byob-output.2); the human summary goes to ErrOut.
- **The gate tests the corpus; tests test the gate.** CI runs
  `verify --strict` over the committed corpus, the only place
  real-data verdicts are asserted; don't pin them again in `go
  test`. Unit-test the mechanism over planted subjects: each status
  is reachable, findings over zero subjects fail, a stale
  declaration fails every run, and the exit code follows the worst
  status (byob-testing.8).

Tradeoffs: five statuses and declarations are more machinery and
vocabulary than pass/fail. Without `vacuous`, a check that silently
lost its subjects looks identical to one that holds.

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

