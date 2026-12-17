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

Problem: fat `main.go` files accrue flag parsing, business logic and
error handling. A single-package `cmd/` tree forces circular-import
gymnastics when commands share helpers.

Idea: three tiers.

- `cmd/<bin>/main.go`: ~20 lines. Build the factory and root ctx,
  then `os.Exit(cmdutil.Run(ctx, root, os.Args[1:]))`.
- `internal/<bin>cmd/cmd.go`: process-global wiring that outgrows
  `main` (factory construction, profile flag, build info). The
  exit-code mapping lives in `cmdutil.Run` (byob-errors.1), not here.
- `pkg/cmd/root/root.go`: the root cobra command and its groups.
- `pkg/cmd/<feature>/<feature>.go`: one `NewCmdXxx` per feature, each
  with its own `_test.go`. A new feature is a new package plus one
  import line in `root.go`.

Dependencies point down: `pkg/cmd/*` may import `internal/*`, never
the reverse. A domain package that imports `pkg/cmdutil` for one
small helper (an error hint, a layout path, a pluralizer, the
atomic-write helper) makes the domain depend on the CLI. Give each
such helper a leaf package under `internal/` (`internal/hint` for
byob-errors.2's `ErrHint`). Keep in `pkg/cmdutil` only the CLI's
own: the Factory, `Run`, `FlagError`, `ErrSilent`, `ErrCancel`,
`ErrNoResults`, `ExitCodeError`. `cmdutil` imports the packages whose
types the Factory holds (`pkg/iostreams`, `pkg/cmd/prompt`), so those
never import `cmdutil` back. `internal/<bin>cmd` builds the Factory,
so it alone may import `cmdutil`; leave it out of the check:

```
# lists domain packages that reach the CLI layer (diagnostic, not a gate)
for p in $(go list ./internal/... | grep -v '/<bin>cmd$'); do
  go list -deps -test "$p" | grep -qE '/pkg/(cmdutil|cmd/[^ ]+)( |$)' && echo "$p"
done
```

Tradeoffs: more directories than a flat layout, which dies around 5
commands; this scales to 50.

## Design

```
cmd/mytool/main.go               // os.Exit(cmdutil.Run(ctx, root, os.Args[1:]))
internal/mytoolcmd/cmd.go        // factory wiring, profile flag
pkg/cmd/root/root.go             // root cobra.Command + groups
pkg/cmdutil/factory.go           // Factory definition
pkg/cmdutil/errors.go            // Run, FlagError(f), Err* sentinels, ExitCodeError
internal/hint/hint.go            // ErrHint, hint.With — leaf, no CLI imports
internal/paths/paths.go          // more leaves: atomicfile, outdir, state
pkg/iostreams/iostreams.go       // IOStreams, Test(), ColorScheme
pkg/cmd/prompt/prompt.go         // Prompter, ErrInterrupted; no cmdutil import
pkg/cmd/create/create.go         // NewCmdCreate(f, runF)
pkg/cmd/create/create_test.go
pkg/cmd/list/list.go
pkg/cmd/list/list_test.go
```

