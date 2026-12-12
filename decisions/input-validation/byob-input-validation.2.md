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

Problem: `yaml.Unmarshal` fills missing fields with zero values and
ignores unknown ones. Downstream code reads `cfg.HTTP.Timeout` as 0,
which HTTP clients take as "no timeout", and the bug surfaces hours
later.

Idea: every config struct has a `Validate() error` that runs before
the Factory hands the config out.

- **Reject unknown fields at decode time** (`KnownFields(true)`,
  `DisallowUnknownFields()`), so typos fail loudly.
- **Exactly one document.** A YAML decoder reads the first document
  and ignores the rest, so a stray `---` discards everything after
  it: decode again until `io.EOF` and refuse a second document.
  Refuse empty input too, with its own error: an empty file is a bare
  `io.EOF` from the first decode (`yaml.Unmarshal` returns no error
  and leaves every field zero), and a file of only `---` or `~`
  decodes cleanly as null, so decode into a pointer and treat nil as
  empty.
- **Required fields are pointers** (`Timeout *time.Duration`), so
  missing differs from an explicit zero. `Validate()` dereferences
  and range-checks.
- **Absent is not zero in produced records either.** A row, fact or
  metric that can be missing gets a type that can say so: a pointer
  (`Fund *int`, JSON `null`), or, when the source can also *print* a
  blank (a different claim from omitting the row), an explicit state
  type decided in one predicate that every consumer asks. Downstream,
  one `int` fund ID meant both "no fund axis" and "names no fund", so
  a $13.2M total and a dashed row landed on one key.
- **Hand-rolled `Validate()` methods, not struct tags**
  (`go-playground/validator`). The logic stays in Go beside the
  struct, shows in godoc, and composes through substruct calls.
- **Validate emitted JSON too.** For JSON another tool consumes,
  embed a JSON Schema and check the marshaled bytes before writing
  (marshal, unmarshal into `any`, validate), through one helper for
  every emitter. It catches a missing or misspelled JSON tag no type
  check sees; the error names the artifact and the schema.

Tradeoffs: a few lines per config struct.

When not to use: config structs with one scalar field; it earns its
keep at three or more.

## Design

```go
// internal/config/http.go
type HTTP struct {
    Endpoint string         `yaml:"endpoint"`
    Timeout  *time.Duration `yaml:"timeout"` // pointer: unset differs from 0
    Retries  int            `yaml:"retries"`
}

func (h *HTTP) Validate() error {
    if h.Endpoint == "" {
        return errors.New("endpoint is required")
    }
    if h.Timeout == nil {
        return errors.New("timeout is required")
    }
    if *h.Timeout <= 0 {
        return errors.New("timeout must be positive")
    }
    if h.Retries < 0 || h.Retries > 10 {
        return fmt.Errorf("retries out of range: %d (0-10)", h.Retries)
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

