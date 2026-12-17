---
id: byob-runtime-directories.6
title: The CLI owns its output directory through a manifest
type: byob
priority: 2
status: open
parent: byob-runtime-directories
labels:
  - input-validation
  - state
---

## Description

Problem: `mytool export --output DIR [--clean]` writes into a
directory the user names and deletes what's stale, and neither half
can guess what's safe: one wrong `--output` overwrites or deletes
the user's files.

Idea: write only into a directory the tool can prove it owns, and
delete only what it can prove it wrote. Writing never deletes; a
record of what was written scopes cleaning. The check is
`outdir.RefuseForeignDir`, in the leaf package `internal/outdir`
(byob-layout.1).

- **Resolve, then refuse catastrophic targets.** `filepath.Abs`,
  resolve symlinks on the longest existing prefix, then refuse the
  filesystem root and `$HOME`, with `$HOME` symlink-resolved too.
  Containment (byob-input-validation.1) is the wrong test: an output
  directory may live anywhere.
- **Ownership is a manifest, not a marker.** `.mytool-output` holds a
  versioned header, then the sorted, clean, relative, slash-separated
  path of every file written. Write only into a directory that's
  missing, empty, or has a *valid* manifest; refuse one with none or
  one that doesn't parse (unknown header, unsorted, `..` paths), with
  a recovery hint. Check in `Validate`, before any side effect
  (byob-input-validation.5). A non-directory is a refusal (exit 2),
  not a raw `ENOTDIR`; an unreadable directory is an I/O error (exit
  1), never "empty". Don't sniff for source files: the list is never
  complete.
- **Manifest first and last.** Before cleaning or writing, atomically
  write previous ∪ planned paths; after, rewrite as planned (plus
  surviving leftovers without `--clean`). A run stopped anywhere
  leaves a manifest covering everything on disk.
- **Never write over what nothing listed.** Refuse a planned path
  that would overwrite or pass through an unlisted file; recording it
  would license a later `--clean` to delete it.
- **`--clean` deletes only listed leftovers**: previous minus
  planned, through real directories only (`Lstat` each component,
  never follow a symlinked directory), then `rmdir` emptied
  directories deepest first, never `RemoveAll`. Remove leftovers
  before writing, or a file-to-directory change never converges.
  Without `--clean`, refuse a leftover in the way with a hint naming
  `--clean`. `--dry-run` (requires `--clean`) prints that list from
  the same function.
- **Recognize your own litter by exact name.** A crash strands the
  atomic-write temp file (byob-runtime-directories.3); give it a
  `.mytool-tmp-` prefix and match `.mytool-tmp-<digits>` exactly.
  Ignore such a regular file when judging emptiness and let
  `--clean` remove it; a directory or symlink so named is still
  foreign.

Tradeoffs: several hundred lines plus tests, and the manifest is a
versioned format (byob-runtime-directories.4). Publishing into a
checkout with other files (a Pages branch) means export fresh and
copy across. Pre-manifest outputs are refused once, with a message
to remove and re-export.

## Design

```go
// internal/outdir/outdir.go
const manifestName, manifestHeader = ".mytool-output", "mytool output manifest 1"

var ErrForeignDir = errors.New("output directory is not one mytool may write into")

func RefuseForeignDir(dir string) error {
    info, err := os.Stat(dir)
    if errors.Is(err, fs.ErrNotExist) {
        return nil
    }
    if err != nil {
        return fmt.Errorf("stat output dir: %w", err) // I/O: exit 1
    }
    if !info.IsDir() {
        return fmt.Errorf("%w: %q is not a directory", ErrForeignDir, dir) // exit 2
    }
    ents, err := os.ReadDir(dir)
    if err != nil {
        return fmt.Errorf("read output dir: %w", err) // I/O: exit 1, never "empty"
    }
    ents = slices.DeleteFunc(ents, func(e fs.DirEntry) bool {
        return e.Type().IsRegular() && atomicfile.IsTempName(e.Name())
    })
    if len(ents) == 0 {
        return nil
    }
    if _, err := readManifest(dir); err != nil {
        if errors.Is(err, errNoManifest) || errors.As(err, new(*invalidManifestError)) {
            return fmt.Errorf("%w: %q is not empty and has no valid %s; "+
                "export into a new directory, or remove it and export again", ErrForeignDir, dir, manifestName)
        }
        return err
    }
    return nil
}

func manifestEntry(rel string) bool {
    return rel != "" && rel != manifestName && !strings.ContainsAny(rel, "\\\x00\r\n") &&
        path.Clean(rel) == rel && filepath.IsLocal(filepath.FromSlash(rel))
}

// Write: manifest(prev ∪ planned) → [clean: remove prev − planned,
// rmdir emptied] → files → manifest(planned).
```

