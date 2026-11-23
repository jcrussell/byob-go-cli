---
key: quote-strings-in-errors
---

Format user-supplied strings in errors and logs with `%q`, not `%s`:
`fmt.Errorf("unknown subcommand %q", name)`. `%q` quotes and escapes,
so an empty string shows as `""` instead of vanishing, a trailing
newline shows as `\n`, and `"--help"` doesn't merge into the
surrounding text.
