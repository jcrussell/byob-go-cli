---
id: byob-testing.10
title: Test each dependency the way it runs in production
type: byob
priority: 2
status: open
parent: byob-testing
labels:
  - http
  - storage
  - testing
---

## Description

Problem: without one rule per kind of dependency, each test picks
its own: a mocked `sql.DB` here, a live API call there, a suite
switched on by whatever env var its author chose. The default run
stops being offline, and the gated suites rot unbuilt.

Idea: ask of each dependency who runs it and whether a test can run
the real thing on any machine.

| Dependency | Test with | Gate |
|---|---|---|
| Your own logic behind an interface | a func-field fake through the Factory (byob-testing.1, byob-testing.5) | none |
| Real and in-process: SQLite, the filesystem, `git`, your own handler | the real thing under `t.TempDir()`, never a mock | none |
| A server you deploy but can't embed: Postgres, Redis, MinIO | testcontainers, one container per package from `TestMain` | `docker` |
| A service someone else runs | `httptest.NewServer` replaying responses captured in `testdata/` (byob-http-client.4) | none |
| The same service, live | a few requests that check shape, never values | `network` |

- **Use testcontainers only when the behavior depends on the
  server**: dialect, locking, upsert semantics, `jsonb`. Not for
  SQLite, which is already the real thing; not for someone else's
  API, which you can't containerize; not for business logic. A
  store with two backends runs one shared suite on both
  (byob-storage.6).
- **The `network` suite only asks whether the upstream still
  matches what you captured.** It decodes the response and checks
  the fields you read. When it fails:
  1. capture a fresh response into `testdata/`, byte for byte, with
     its source and date in a README beside it;
  2. the default suite now fails at the code the change breaks;
  3. fix that code.
  Note in the test's doc comment that a 429 or 504 means "re-run
  before investigating".
- **`testdata/` holds inputs**: captured responses and sample files
  too big or too real to type, with any attribution or license note
  the data needs. Plant small, shape-specific inputs in code, where
  the test says why each exists. `testdata/` never holds an expected
  output (byob-testing.8).

**Tags name what a suite needs; folders name its scope; they never
share a word.** `integration/` is a scope (byob-testing.9) and runs
by default. A suite that needs something only some machines have
gets a build tag named for that thing: `network`, `docker`, `node`
(needs `node_modules`), `release` (needs a release build), plus one
per project-specific resource, such as a large local database.

- Line 1 is `//go:build <tag>`, then a blank line; the file is
  `*_<tag>_test.go`; its tests are `Test<Tag>_…`.
- An env var may say *where* a resource is (a database path).
  When it is unset `TestMain` fails with a message naming it: the
  tag already said the suite was wanted. It never switches a suite
  on.
- CI runs `go vet -tags <every tag> ./...` and golangci's
  `run.build-tags` lists every tag, so tagged files keep compiling
  and stay linted. Otherwise golangci builds only untagged files and
  nothing checks the tagged suites.
- **Every tagged or skip-unless-X test runs in some CI job that has
  X.** The job builds with the tag, and any `-run` filter selects
  the test. A check that skips without `node_modules`, in a suite
  whose one job that installs them filters it out, never runs. Only
  `network` and a project's own tags for resources that live on one
  machine may stay manual, and the release checklist names them.
- `-short` keeps the meaning `go help testflag` gives it: shorten a
  slow test that stays in the default suite. It is not a gate.

Tradeoffs: a captured response goes stale silently between `network`
runs, so the release checklist runs them. testcontainers needs
Docker on every machine that runs `-tags docker`. A tagged suite that
nobody runs is dead code with a build tag; vet keeps it compiling,
nothing keeps it true.

## Design

```go
//go:build docker

// internal/store/postgres/main_docker_test.go
package postgres_test

var dsn string

func TestMain(m *testing.M) {
    ctx := context.Background()
    pg, err := tcpostgres.Run(ctx, "postgres:17-alpine",
        tcpostgres.WithDatabase("test"),
        tcpostgres.BasicWaitStrategies())
    if err == nil {
        dsn, err = pg.ConnectionString(ctx, "sslmode=disable")
    }
    code := 1
    if err != nil {
        fmt.Fprintln(os.Stderr, "start postgres:", err)
    } else {
        code = m.Run()
    }
    // Run can fail and still return a container: always terminate.
    if err := testcontainers.TerminateContainer(pg); err != nil {
        fmt.Fprintln(os.Stderr, "terminate postgres:", err)
    }
    os.Exit(code)
}

// TestDocker_Store runs byob-storage.6's shared suite against dsn.
```

```go
//go:build network

// internal/ingest/upstream_network_test.go: run by hand and by the
// release checklist. A 429 or 504 means re-run before investigating.
package ingest

func TestNetwork_OverpassShape(t *testing.T) {
    client := &http.Client{Timeout: 30 * time.Second} // a stall fails, not hangs
    body, err := fetchBBox(t.Context(), client, DefaultOverpassURL, smallBBox)
    if err != nil {
        t.Fatal(err)
    }
    // Shape, not values: the fields the decoder reads are present.
    var resp overpassResponse
    if err := json.Unmarshal(body, &resp); err != nil {
        t.Fatalf("response no longer decodes; re-capture testdata/overpass.json: %v", err)
    }
    if len(resp.Elements) == 0 || resp.Elements[0].Tags == nil {
        t.Errorf("response has no tagged elements; re-capture testdata/overpass.json")
    }
}
```

```yaml
# .golangci.yml: lint and format-check every tagged file.
run:
  build-tags: [network, docker, node, release]
```

