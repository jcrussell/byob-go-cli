---
id: byob-input-validation.2
title: Validate parsed config shape explicitly before trusting it
type: byob
priority: 2
status: open
parent: byob-input-validation
labels:
  - input-validation
revisions:
  - version: v0.4.0
    kind: correction
    summary: One yaml Decode silently ignores documents after a stray ---, and empty or null files yield zero config - refuse multi-doc and empty input
    check: grep for yaml.NewDecoder followed by one dec.Decode(&cfg) or yaml.Unmarshal in config loaders; add a second Decode that must return io.EOF and refuse empty, null (--- or ~) and multi-document input
  - version: v0.4.0
    kind: extension
    summary: Emitted JSON consumed by other tools should be validated against an embedded JSON Schema before writing, through one shared helper
  - version: v0.5.0
    kind: extension
    summary: Absent is not zero in data records too - a pointer or explicit state for absent, declared-blank and real zero, never one int spelling all three
---

## Description

Problem: `yaml.Unmarshal([]byte(data), &cfg)` succeeds with the zero
value for any missing field and silently ignores unknown fields by
default. Code downstream reaches into `cfg.HTTP.Timeout` expecting a
positive duration and gets 0, which HTTP clients interpret as "no
timeout." The bug surfaces hours later in production.

Idea: after parsing, every config struct has a `Validate() error`
method that runs before the Factory hands the config out. Two
discipline points make this work:

- **Reject unknown fields at decode time.** `yaml.NewDecoder(r).KnownFields(true)`
  or `json.NewDecoder(r).DisallowUnknownFields()` — typos in the
  config fail loudly instead of being silently ignored.
- **One document, and not zero.** A YAML decoder reads the first
  document and ignores the rest, so a stray `---` silently discards
  everything after it. Decode a second time and refuse unless it
  returns `io.EOF`. An empty file is a bare `io.EOF` from the first
  decode (and no error at all from `yaml.Unmarshal`, which leaves
  every field zero). A file holding only `---` or `~` is a null
  document and decodes with no error, too; decode into a pointer
  and treat a nil result as empty. Refuse both with their own
  error, so they read neither as "EOF" nor as "every field unset".
- **Zero is a valid "unset" only where intended.** Required fields
  use pointer types (`Timeout *time.Duration`) so a missing value is
  distinguishable from an explicit zero. `Validate()` dereferences
  and range-checks.
- **The same goes for the records the CLI produces.** A parsed
  source row, a fact or a metric that can be missing needs an
  absence the type can express. In the field, a downstream CLI
  stored a fund ID as `int`, so `0` meant both "this table has no
  fund axis" and "this row deliberately names no fund". Its amounts
  had the same flaw, with a printed dash read as a real `0`. A
  $13.2M total and a dashed row then landed on one key, which only
  the absent value could tell apart. Use a pointer (`Fund *int`, which becomes JSON `null`) when
  there are two states. When the source can also *print* a blank,
  which is a different claim from omitting the row, use an explicit
  state type, decide it in one predicate, and have every consumer
  ask that predicate. The same CLI had blank handling split across
  mapping, structure and checks, and spent about twenty fixes
  merging it into one place.

Prefer hand-rolled `Validate()` methods over struct-tag libraries
(`go-playground/validator`). The tags move validation out of Go and
into string literals; the methods keep logic co-located with the
struct, show up in godoc, and let you compose validation naturally
via substruct calls.

The same boundary applies on the way out. When the CLI emits JSON
that something else consumes (a site's config blob, an interchange
file), publish a JSON Schema for it, embed the schema, and check the
marshaled bytes against it before writing: marshal, unmarshal into
`any`, validate. That catches a missing or misspelled JSON tag that
no Go type check can see, and the error names the artifact and the
schema ("the page config this build produced does not match
page.schema.json"). Use one helper for every emitter so the check
can't be forgotten on the next one.

Tradeoffs: a few lines per config struct. Pays off the first time a
deployment fails cleanly at startup instead of producing corrupted
state in hour three.

When not to use: config structs with one scalar field. The ceremony
doesn't earn its keep until there are 3+ fields.

## Design

```go
// internal/config/http.go
type HTTP struct {
    Endpoint string         `yaml:"endpoint"`
    Timeout  *time.Duration `yaml:"timeout"`    // pointer: "unset" vs "0" distinguishable
    Retries  int            `yaml:"retries"`
}

func (h *HTTP) Validate() error {
    if h.Endpoint == "" {
        return errors.New("http.endpoint is required")
    }
    if _, err := url.Parse(h.Endpoint); err != nil {
        return fmt.Errorf("http.endpoint: %w", err)
    }
    if h.Timeout == nil {
        return errors.New("http.timeout is required")
    }
    if *h.Timeout <= 0 {
        return errors.New("http.timeout must be positive")
    }
    if h.Retries < 0 || h.Retries > 10 {
        return fmt.Errorf("http.retries out of range: %d (0-10)", h.Retries)
    }
    return nil
}

type Config struct {
    HTTP HTTP `yaml:"http"`
    // ...
}

func (c *Config) Validate() error {
    if err := c.HTTP.Validate(); err != nil {
        return fmt.Errorf("http: %w", err)
    }
    // ...
    return nil
}

// internal/config/load.go
var (
    ErrEmpty             = errors.New("file is empty")
    ErrMultipleDocuments = errors.New("file contains more than one YAML document")
)

// decodeStrict decodes exactly one document with no unknown keys.
func decodeStrict[T any](r io.Reader) (*T, error) {
    dec := yaml.NewDecoder(r)
    dec.KnownFields(true) // reject unknown keys
    var v *T              // stays nil for a null document ("---", "~")
    if err := dec.Decode(&v); err != nil {
        if errors.Is(err, io.EOF) {
            return nil, ErrEmpty
        }
        return nil, err
    }
    if v == nil {
        return nil, ErrEmpty
    }
    // A trailing empty document ("a: 1\n---\n") decodes as nil and
    // is not a second document; anything non-nil is.
    for {
        var extra any
        err := dec.Decode(&extra)
        if errors.Is(err, io.EOF) {
            return v, nil
        }
        if err != nil {
            return nil, err
        }
        if extra != nil {
            return nil, ErrMultipleDocuments
        }
    }
}

func Load(r io.Reader) (*Config, error) {
    c, err := decodeStrict[Config](r)
    if err != nil {
        return nil, fmt.Errorf("parsing config: %w", err)
    }
    if err := c.Validate(); err != nil {
        return nil, fmt.Errorf("config: %w", err)
    }
    return c, nil
}
```

```go
// internal/export/schema.go: nothing this build writes leaves unchecked.
// schema.Validate holds a decoded value to an embedded *.schema.json
// (a pure-Go validator such as github.com/google/jsonschema-go).
func schemaChecked(v any, schemaName, what string) ([]byte, error) {
    blob, err := json.Marshal(v)
    if err != nil {
        return nil, fmt.Errorf("encode %s: %w", what, err)
    }
    var back any
    if err := json.Unmarshal(blob, &back); err != nil {
        return nil, fmt.Errorf("re-read %s: %w", what, err)
    }
    if err := schema.Validate(schemaName, back); err != nil {
        return nil, fmt.Errorf("the %s this build produced does not match %s: %w", what, schemaName, err)
    }
    return blob, nil
}
```

