---
id: byob-release.6
title: 'Reproducibility flags: -trimpath always, -s -w on release only'
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - release
revisions:
  - version: v0.4.0
    kind: extension
    summary: For byte-identical rebuilds pin Date to the commit timestamp via git show --date=format-local rather than the wall clock or GNU date -d
  - version: v0.5.0
    kind: extension
    summary: For byte-identical goreleaser builds stamp Date from CommitDate and set mod_timestamp to CommitTimestamp
---

## Description

Problem: `-s -w` strips the symbol table and DWARF info. That suits
a release download and breaks `delve`, `pprof` and stack traces in
a dev build.

Idea: split the flag sets, with `CGO_ENABLED=0` on both
(byob-release.8).

- **Dev builds** (`make`, `make install`):
  `-trimpath` only, full symbols.
- **Release builds** (goreleaser): `-trimpath -ldflags "-s -w"`.
- **`-trimpath` always.** It only removes local paths, with no
  debugging cost.
- **Byte-identical rebuilds need `Date` pinned to the commit
  timestamp**, not the wall clock. With `-trimpath` and the same
  pinned toolchain, that alone suffices for a pure-Go binary. Let
  git format it, since GNU `date -d "@epoch"` doesn't exist on
  macOS/BSD:

  ```sh
  iso=$(TZ=UTC0 git show -s --format=%cd --date=format-local:'%Y-%m-%dT%H:%M:%SZ' HEAD)
  make build DATE="$iso"
  ```

  In goreleaser, stamp `{{ .CommitDate }}` and set `mod_timestamp`.

Tradeoffs: the default flags aren't byte-reproducible, since the
wall-clock `Date` defeats it. Pin the date only when a distributor or
audit needs identical rebuilds.

## Design

The dev build is byob-release.3's Makefile: `GO_BUILD_FLAGS :=
-trimpath`, and no `-s -w` in `LDFLAGS`.

```yaml
# .goreleaser.yml — release strips symbols:
builds:
  - env: [CGO_ENABLED=0]
    flags: [-trimpath]
    ldflags:
      - -s -w
      - -X github.com/acme/mytool/internal/mytoolcmd/build.Version={{.Version}}
      # ...Commit as in byob-release.4
      # Only for byte-identical rebuilds; the default is {{.Date}}.
      - -X github.com/acme/mytool/internal/mytoolcmd/build.Date={{.CommitDate}}
    mod_timestamp: "{{ .CommitTimestamp }}"
```

