---
key: atomic-rename-samedir
---

For atomic file writes, the temp file MUST live in the same directory
as the target — `rename(2)` is atomic only within one filesystem, and
`os.Rename` across filesystems fails with `EXDEV`. Use
`os.CreateTemp(filepath.Dir(target), ".<tool>-tmp-*")`, write,
sync, rename, via the project's one atomic-write helper; create it
only if none exists.
