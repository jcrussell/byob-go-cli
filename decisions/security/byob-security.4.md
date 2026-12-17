---
id: byob-security.4
title: Secrets from env, a file or the OS keyring; never as flag values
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

Precedence: `--token-file`, then the environment, then the keyring.
Config files store references (`token_keyring_key: mytool-token`),
never values. With no token, fail fast with an `ErrHint`
(byob-errors.2) pointing at `<tool> auth login`; only `auth login`
prompts for one (`Prompter.Password`, byob-prompter.1), never a
command that merely needs it.

Tradeoffs: one more abstraction, ~200 lines with go-keyring.

## Design

```go
// internal/auth/token.go
type TokenSource struct {
    KeyringService string // e.g. "mytool"
    EnvVar         string // e.g. "MYTOOL_TOKEN"
    File           string // --token-file; empty when not passed
}

var ErrNoToken = errors.New("no credentials configured")

// Load tries the file, then the environment, then the keyring.
func (s *TokenSource) Load() (string, error) {
    if s.File != "" {
        b, err := os.ReadFile(s.File)
        if err != nil {
            return "", fmt.Errorf("reading token file: %w", err)
        }
        return strings.TrimSpace(string(b)), nil
    }
    if v := os.Getenv(s.EnvVar); v != "" {
        return v, nil
    }
    v, err := keyring.Get(s.KeyringService, "default")
    if err == nil && v != "" {
        return v, nil
    }
    // Not found, or no keyring at all (a headless box): the user's
    // next step is the same, so the hint is too.
    if err != nil && !errors.Is(err, keyring.ErrNotFound) {
        err = fmt.Errorf("%w: reading keyring: %w", ErrNoToken, err)
    } else {
        err = ErrNoToken
    }
    return "", hint.With(err,
        "run `mytool auth login`, or set MYTOOL_TOKEN where there is no keyring")
}

// pkg/cmd/foo/foo.go — flag registration explicitly lacks a --token flag:
cmd.Flags().StringVar(&opts.TokenFile, "token-file", "",
    "path to a file containing the token (alternative to keyring/env)")
// no: cmd.Flags().StringVar(&opts.Token, "token", "", ...)
```

