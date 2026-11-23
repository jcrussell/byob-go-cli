---
id: byob-http-client.5
title: 'User-Agent: <tool>/<version> (<os>; <arch>)'
type: byob
priority: 2
status: open
parent: byob-http-client
labels:
  - http
  - release
---

## Description

Problem: servers key rate limits, deprecation warnings and logs on
User-Agent, and the default `Go-http-client/1.1` tells them nothing.
Setting it per call site repeats and drifts.

Idea: the `userAgentRT` middleware (byob-http-client.1) sets it on
every request, computed once at client construction from
`build.Info()` (byob-release.1), which already falls back to
`debug.ReadBuildInfo()`. No other VCS lookup belongs here.

```
<tool>/<version> (<goos>; <goarch>) [commit=<short>]
```

Tradeoffs: it couples the HTTP client to the build package. Passing
the UA into the Factory constructor instead is more flexible, but
every caller duplicates the formatting.

## Design

```go
import (
    "runtime"
    "myproject/internal/mytoolcmd/build"
)

// Sentinel values for unknown build metadata. Exported by the build
// package so every consumer tests against the same string.
// build.VersionDev = "dev"; build.CommitNone = "none".

func userAgent() string {
    info := build.Info()
    ua := fmt.Sprintf("mytool/%s (%s; %s)", info.Version, runtime.GOOS, runtime.GOARCH)
    if info.Commit != "" && info.Commit != build.CommitNone {
        n := 7
        if len(info.Commit) < n { n = len(info.Commit) }
        ua += " commit=" + info.Commit[:n]
    }
    return ua
}
```

