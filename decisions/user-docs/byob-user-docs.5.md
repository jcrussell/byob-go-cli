---
id: byob-user-docs.5
title: Troubleshooting page keyed by ErrHint anchors
type: byob
priority: 2
status: open
parent: byob-user-docs
labels:
  - user-docs
---

## Description

Problem: troubleshooting docs are either absent, so users file
issues for known failures, or unfindable from the error the user is
looking at.

Idea: one `docs/troubleshooting.md` with one stable anchor per named
failure mode, and an `ErrHint` (byob-errors.2) on each semantic error
pointing at its anchor:

    error: no credentials configured
    hint: run `mytool auth login` to store credentials (see: https://mytool.dev/troubleshooting#no-credentials)

- **One flat heading per failure mode**, each with Symptom (enough
  of the error text to search for, and context; byob-user-docs.7),
  Cause (one paragraph), Recovery (the commands), and Prevention (if
  avoidable).
- **No "General troubleshooting" section.** A failure mode gets an
  entry or doesn't belong here.
- **Anchors are permanent.** Once shipped in an `ErrHint`, an anchor
  outlives its error type; renaming it 404s older binaries' links.

Tradeoffs: one more page to maintain, paid back in support load.

## Design

```markdown
# Troubleshooting

<!-- Each anchor below is referenced from an ErrHint in the source.
     Do not rename anchors; users on older releases link to them. -->

## no-credentials

**Symptom.** `error: no credentials configured`

**Cause.** `mytool` found no token in `$MYTOOL_TOKEN` or in the OS
keyring under the `mytool` service name (see byob-security.4).

**Recovery.**

    mytool auth login

**Prevention.** In CI, set `MYTOOL_TOKEN` via federated OIDC rather
than a long-lived secret.

## workspace-not-found

**Symptom.** `error: workspace "foo" not found`

**Cause.** The workspace name passed to `--workspace` (or set via
`MYTOOL_WORKSPACE`) does not resolve against the current account.

**Recovery.**

    mytool workspaces list

**Prevention.** Use tab completion — `mytool --workspace <TAB>`
enumerates valid names (byob-command-shape.4).
```

Paired with the source-side `ErrHint`:

```go
const noCredsURL = "https://mytool.dev/troubleshooting#no-credentials"

return hint.Withf(errors.New("no credentials configured"),
    "run `mytool auth login` to store credentials (see: %s)", noCredsURL)
```

The anchor string (`no-credentials`) is what users link to. Renaming
the heading in markdown is a breaking change for every binary that
shipped the `ErrHint` pointing at it.

