---
id: byob-security.4
title: Secrets from env or OS keyring only; never as flag values
type: byob
priority: 2
status: open
parent: byob-security
labels:
  - security
---

## Description

Problem: `mytool --token=abc123` leaks the secret into shell
history, `ps` and `/proc/<pid>/cmdline`, and CI logs. A token in a
committed config file (`.env`, `config.yaml`) leaks into git
history.

Idea: never accept a secret as a flag value. Secrets come from:

- **The OS keyring** via `zalando/go-keyring` (macOS Keychain,
  Windows Credential Manager, Linux libsecret), written by `<tool>
  auth login`.
- **A documented environment variable** (`MYTOOL_TOKEN`), for CI
  and servers without a keyring.
- **`--token-file=<path>`**: a path, not content. The CLI reads the
  file itself so the secret never passes through the shell.

Config files store references (`token_keyring_key: mytool-token`),
never values. With no token, fail fast with an `ErrHint`
(byob-errors.2) pointing at `<tool> auth login`; never fall back to
reading the token from a TTY prompt.

Tradeoffs: one more abstraction, ~200 lines with go-keyring.

## Design

```go
// internal/auth/token.go
type TokenSource struct {
    KeyringService string // e.g. "mytool"
    EnvVar         string // e.g. "MYTOOL_TOKEN"
}

var ErrNoToken = errors.New("no credentials configured")

func (s *TokenSource) Load(ctx context.Context) (string, error) {
    if v := os.Getenv(s.EnvVar); v != "" {
        return v, nil
    }
    v, err := keyring.Get(s.KeyringService, "default")
    if err == nil && v != "" {
        return v, nil
    }
    if errors.Is(err, keyring.ErrNotFound) || err == nil {
        return "", hint.With(ErrNoToken,
            "run `mytool auth login` to store credentials")
    }
    return "", fmt.Errorf("reading keyring: %w", err)
}

// pkg/cmd/foo/foo.go — flag registration explicitly lacks a --token flag:
cmd.Flags().StringVar(&opts.TokenFile, "token-file", "",
    "path to a file containing the token (alternative to keyring/env)")
// no: cmd.Flags().StringVar(&opts.Token, "token", "", ...)
```

