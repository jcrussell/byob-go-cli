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

Problem: `mytool export --output DIR [--clean]` writes a tree of files
into a directory the user names, and `--clean` removes what's stale.
Neither half can be trusted to guess what's safe. In the field, two
downstream CLIs went through four failures between them:

- `export -o site` was pointed at a source directory. It replaced an
  uncommitted edit with the embedded copy and exited 0.
- A source-file sniffing guard (refuse if it holds `.go`/`.mod`) was
  added. `export -o data --clean` then saw the tool's marker file,
  took it at its word and called `RemoveAll` on `data/`, deleting the
  large committed inputs with it. Sniffing lists are never complete.
- An earlier `--clean` removed the whole previous site *before*
  writing. A run interrupted partway left neither the old site nor a
  whole new one (and, under an exit policy since fixed, exited 0).
- The marker was written through the atomic-write helper. A crash
  stranded its temp file, which made the directory non-empty without
  a marker, so every later export refused it.

Idea: the tool may write only into a directory it can prove it owns,
and may delete only what it can prove it wrote. Hugo's rule applies:
writing never deletes, and cleaning is scoped by a record of what was
written.

- **Resolve, then refuse the catastrophic targets.** Use `filepath.Abs`
  and resolve symlinks on the longest existing prefix (the leaf may
  not exist yet). Then refuse the filesystem root and `$HOME`, and
  symlink-resolve `$HOME` too, or the guard is disarmed wherever home
  sits behind a symlink. Containment (byob-input-validation.1) is the
  wrong test here, because an output directory may legitimately live
  anywhere.
- **Ownership is a manifest, not a marker.** `.mytool-output` holds a
  header line with a format version, then the sorted, clean, relative,
  slash-separated path of every file the export wrote. Write only into
  a directory that's missing, empty, or carries a *valid* manifest.
  Refuse a non-empty directory with no manifest, or with one that
  doesn't parse (an unknown header, unsorted lines, or `..` paths).
  The error says how to recover. Make the check in `Validate`, before
  any side effect (byob-input-validation.5). `Stat` first: a path
  that exists and isn't a directory is a refusal too (exit 2), not a
  raw `ENOTDIR` from `ReadDir`. An unreadable directory is an I/O
  error and exits 1. Never treat it as empty.
- **Manifest first and last.** Before cleaning or writing, atomically
  write a manifest listing the previous paths ∪ the planned paths.
  After writing, rewrite it as the planned paths (plus surviving
  leftovers without `--clean`). A run stopped anywhere leaves a
  manifest that covers everything on disk.
- **Never write over what nothing listed.** If a planned path would
  overwrite, or pass through, a file the previous manifest doesn't
  list, refuse. Recording it would license a later `--clean` to delete
  it.
- **`--clean` deletes only listed leftovers.** It removes what the
  previous manifest lists and this plan doesn't write, reached through
  real directories only (`Lstat` each component and never follow a
  symlinked directory). Then it removes the directories that left
  empty, deepest first, with `rmdir` rather than `RemoveAll`. Remove
  leftovers before writing, or a path that turns from file to
  directory never converges; without `--clean`, refuse a leftover in
  a planned path's way with a hint naming `--clean`. `--dry-run`
  (which requires `--clean`) prints exactly that list from the same
  function and changes nothing.
- **Recognize your own litter by exact name.** Give the atomic-write
  helper (byob-runtime-directories.3) a tool-specific temp prefix,
  `.mytool-tmp-` followed by digits, and match that exact shape.
  Ignore a regular file named that way when judging emptiness, and let
  `--clean` remove it. A directory or symlink with that name still
  counts as foreign.

Tradeoffs: this is real code (the field version runs to several
hundred lines plus tests), and the manifest becomes a format with a
version (byob-runtime-directories.4). Users who want to publish into
a checkout that holds other files, such as a Pages branch, must export
to a fresh directory and copy across. Outputs written before the
manifest existed are refused once, with a message saying to remove
the directory and export again.

## Design

```go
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

