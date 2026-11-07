---
id: byob-layout.1
title: 'Three-tier layout: cmd/<bin> -> internal/<bin>cmd -> pkg/cmd/<feature>'
type: byob
priority: 2
status: open
parent: byob-layout
labels:
  - layout
revisions:
  - version: v0.4.0
    kind: correction
    summary: Dependencies point down - internal/ domain packages must not import pkg/cmdutil or pkg/cmd helpers; shared helpers get leaf internal/ packages
    check: for each package in go list ./internal/... except internal/<bin>cmd, run go list -deps -test and grep for /pkg/cmdutil or /pkg/cmd/; a hit (often the atomic-write helper or ErrHint) needs a leaf package under internal/
---

## Description

Problem: fat `main.go` files accrue flag parsing, business logic, and error
handling. Single-package `cmd/` trees force circular-import gymnastics when
commands want to share helpers.

Idea: a conventional three-tier layout.
- `cmd/<bin>/main.go` — ~20 lines. Build the factory and root ctx,
  then `os.Exit(cmdutil.Run(ctx, root, os.Args[1:]))`.
- `internal/<bin>cmd/cmd.go` — process-global wiring that outgrows
  `main` (factory construction, profile flag, build info).
  Error-type → exit-code mapping lives in `cmdutil.Run`
  (byob-errors.1), not here.
- `pkg/cmd/root/root.go` — root cobra command, groups, aggregates features.
- `pkg/cmd/<feature>/<feature>.go` — one NewCmdXxx per feature, each with
  its own `_test.go`.

Adding a new feature is a self-contained PR: new package under `pkg/cmd/`,
one import line in `root.go`.

Dependencies point down: `pkg/cmd/*` may import `internal/*`, never the
reverse. A domain package under `internal/` that imports `pkg/cmdutil`
to reach one small helper (an error hint, a repo-layout path, a
pluralizer, the atomic-write helper) has made the domain depend on the
CLI. Give each such helper its own leaf package under `internal/`
(`internal/hint` for byob-errors.2's `ErrHint`), and keep in
`pkg/cmdutil` only what is the CLI's: the Factory, `Run`,
`FlagError`, `ErrSilent`, `ErrCancel`, `ErrNoResults`,
`ExitCodeError`. The atomic-write helper is the usual straggler:
domain writers need it, so if it stays in `cmdutil` the first
package that writes a file drags the dependency back.
`internal/<bin>cmd` is the one `internal/` package that legitimately
imports `cmdutil` (it builds the Factory that `main` hands to the
root command), so leave it out of the check:

```
# lists domain packages that reach pkg/cmdutil (diagnostic, not a gate)
for p in $(go list ./internal/... | grep -v '/<bin>cmd$'); do
  go list -deps -test "$p" | grep -qE '/pkg/cmdutil( |$)' && echo "$p"
done
```

Tradeoffs: more directories than a flat layout. The flat layout dies around
5 commands; this scales to 50.

## Design

```
cmd/mytool/main.go               // os.Exit(cmdutil.Run(ctx, root, os.Args[1:]))
internal/mytoolcmd/cmd.go        // factory wiring, profile flag
pkg/cmd/root/root.go             // root cobra.Command + groups
pkg/cmdutil/factory.go           // Factory definition
pkg/cmdutil/errors.go            // Run, FlagError(f), Err* sentinels, ExitCodeError
internal/hint/hint.go            // ErrHint, hint.With — leaf, no CLI imports
pkg/iostreams/iostreams.go       // IOStreams, Test(), ColorScheme
pkg/cmd/create/create.go         // NewCmdCreate(f, runF)
pkg/cmd/create/create_test.go
pkg/cmd/list/list.go
pkg/cmd/list/list_test.go
```

