---
id: byob-user-docs.5
title: Troubleshooting page keyed by ErrHint anchors
type: byob
priority: 2
status: open
parent: byob-user-docs
labels:
  - user-docs
revisions:
  - version: v0.5.0
    kind: extension
    summary: Head each entry with the error text users see and search for, not a code no error prints; only an anchor a shipped hint prints is permanent
---

## Description

Problem: troubleshooting docs are either absent, so users file
issues for known failures, or unfindable from the error the user is
looking at.

Idea: one `docs/troubleshooting.md` with one stable anchor per named
failure mode, and an `ErrHint` (byob-errors.2) on each semantic error
pointing at its anchor:

    error: no credentials configured
    hint: run `mytool auth login` to store credentials (see: https://mytool.dev/troubleshooting#no-credentials-configured)

- **The heading is the error as the user sees it** ("Database is
  locked"), not a code no error prints. Its slug is the anchor the
  hint links to.
- **One flat heading per failure mode**, each with Symptom (enough
  of the error text to search for, and context; byob-user-docs.7),
  Cause (one paragraph), Recovery (the commands), and Prevention (if
  avoidable).
- **No "General troubleshooting" section.** A failure mode gets an
  entry or doesn't belong here.
- **An anchor a hint prints is permanent.** Once shipped in an
  `ErrHint`, it outlives its error type; renaming it 404s older
  binaries' links. If that error's text is later reworded, the
  heading stays and Symptom carries the new text. A heading no hint
  points at can be reworded.

Tradeoffs: one more page to maintain, paid back in support load.

## Design

```markdown
# Troubleshooting

<!-- A heading is the error text; its slug is the anchor. Do not
     reword a heading an ErrHint links to; older releases link to it. -->

## No credentials configured

**Symptom.** `error: no credentials configured`

**Cause.** `mytool` found no token in `$MYTOOL_TOKEN` or in the OS
keyring under the `mytool` service name (see byob-security.4).

**Recovery.**

    mytool auth login

**Prevention.** In CI, set `MYTOOL_TOKEN` via federated OIDC rather
than a long-lived secret.

## Workspace not found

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
const noCredsURL = "https://mytool.dev/troubleshooting#no-credentials-configured"

return hint.Withf(errors.New("no credentials configured"),
    "run `mytool auth login` to store credentials (see: %s)", noCredsURL)
```

The anchor string (`no-credentials-configured`) is what users link
to. Rewording that heading is a breaking change for every binary that
shipped the `ErrHint` pointing at it.

