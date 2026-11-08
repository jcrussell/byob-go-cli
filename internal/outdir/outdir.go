// Package outdir decides whether a command may write into, and delete
// from, a directory the user names (byob-runtime-directories.6). A
// command owns a directory only when the directory is missing, empty,
// or carries the command's ownership file; it deletes only what that
// ownership covers, never the directory itself.
//
// Two ownership files exist. A site build writes a manifest listing
// every file it wrote, and removes only listed files on the next run.
// The split trees (decisions/, memories/) are committed and edited by
// hand, so a file list would go stale on every hand-added decision;
// their marker instead says "split owns the *.md files here", and split
// leaves every other file alone.
package outdir

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// ErrRefused marks a directory the command will not write into. Callers
// map it to a usage refusal (exit 2); other errors are I/O failures.
var ErrRefused = errors.New("refusing to write here")

// ErrUnsafeTarget marks Guard's refusals: a directory no command may
// write into whatever it holds. They also match ErrRefused, but the fix
// differs: pick another directory, never remove this one.
var ErrUnsafeTarget = errors.New("not a dedicated output directory")

func unsafeTarget(dir, why string) error {
	return fmt.Errorf("%w: %w: %s is %s", ErrRefused, ErrUnsafeTarget, dir, why)
}

// tempPrefix starts the name of every temp file this package creates;
// os.CreateTemp replaces the * with digits.
const tempPrefix = ".byob-tmp-"

// IsTempName reports whether name is one of this package's temp files.
func IsTempName(name string) bool {
	rest, ok := strings.CutPrefix(name, tempPrefix)
	if !ok || rest == "" {
		return false
	}
	for _, r := range rest {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Guard refuses the targets no output directory may be: the filesystem
// root, $HOME, the working directory, and a directory holding .git (a
// repository root). Containment is the wrong test for a directory the
// user may place anywhere (byob-input-validation.1), so this checks
// identity after resolving symlinks.
func Guard(dir string) error {
	resolved, err := Resolve(dir)
	if err != nil {
		return err
	}
	if resolved == filepath.VolumeName(resolved)+string(filepath.Separator) {
		return unsafeTarget(dir, "the filesystem root")
	}
	if home, err := os.UserHomeDir(); err == nil {
		if h, err := Resolve(home); err == nil && h == resolved {
			return unsafeTarget(dir, "your home directory")
		}
	}
	if wd, err := os.Getwd(); err == nil {
		if w, err := Resolve(wd); err == nil && w == resolved {
			return unsafeTarget(dir, "the working directory")
		}
	}
	if _, err := os.Lstat(filepath.Join(resolved, ".git")); err == nil {
		return unsafeTarget(dir, "a repository root")
	}
	return nil
}

// Resolve makes dir absolute and resolves symlinks on its longest
// existing prefix; the rest may not exist yet.
func Resolve(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	var rest []string
	p := abs
	for {
		r, err := filepath.EvalSymlinks(p)
		if err == nil {
			return filepath.Join(append([]string{r}, rest...)...), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(p)
		if parent == p {
			return abs, nil
		}
		rest = append([]string{filepath.Base(p)}, rest...)
		p = parent
	}
}

// CheckOwned returns nil when the command may write into dir: dir is
// missing, empty (ignoring this package's temp files), or holds an
// ownership file named own whose content valid accepts. Anything else
// is an ErrRefused error, except I/O failures, which are returned as
// they are (exit 1, never "empty").
func CheckOwned(dir, own string, valid func([]byte) error) error {
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", ErrRefused, dir)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	foreign := 0
	for _, e := range ents {
		if !(e.Type().IsRegular() && IsTempName(e.Name())) {
			foreign++
		}
	}
	if foreign == 0 {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(dir, own))
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s is not empty and has no %s, so nothing marks it as this command's output", ErrRefused, dir, own)
	}
	if err != nil {
		return err
	}
	if err := valid(data); err != nil {
		return fmt.Errorf("%w: %s: %s: %v", ErrRefused, dir, own, err)
	}
	return nil
}

// WriteAtomic writes data to dir/name through a temp file in dir.
func WriteAtomic(dir, name string, data []byte) error {
	f, err := os.CreateTemp(dir, tempPrefix+"*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// WriteFile writes data to root/rel (rel slash-separated), creating
// directories as needed. It refuses to go through a symlink or replace
// anything but a regular file, so a planted link can't redirect a write
// outside root.
func WriteFile(root, rel string, data []byte) error {
	if !LocalPath(rel) {
		return fmt.Errorf("%w: %q is not a plain relative path", ErrRefused, rel)
	}
	parts := strings.Split(rel, "/")
	p := root
	for _, part := range parts[:len(parts)-1] {
		p = filepath.Join(p, part)
		info, err := os.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err := os.Mkdir(p, 0o755); err != nil {
				return err
			}
		case err != nil:
			return err
		case !info.IsDir():
			return fmt.Errorf("%w: %s is not a directory (a symlink or file is in the way)", ErrRefused, p)
		}
	}
	dst := filepath.Join(root, filepath.FromSlash(rel))
	if info, err := os.Lstat(dst); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s exists and is not a regular file", ErrRefused, dst)
	}
	return os.WriteFile(dst, data, 0o644)
}

// LocalPath reports whether rel is a clean, slash-separated path that
// stays under its root.
func LocalPath(rel string) bool {
	return rel != "" && !strings.ContainsAny(rel, "\\\x00\r\n") &&
		path.Clean(rel) == rel && filepath.IsLocal(filepath.FromSlash(rel))
}

// RemoveFiles removes each rel under root that is still a regular file
// reached through real directories, then removes the directories that
// left empty, deepest first. It never follows a symlink and never calls
// RemoveAll.
func RemoveFiles(root string, rels []string) error {
	dirs := map[string]bool{}
	for _, rel := range rels {
		if !LocalPath(rel) || !throughRealDirs(root, rel) {
			continue
		}
		p := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if err := os.Remove(p); err != nil {
			return err
		}
		for d := path.Dir(rel); d != "."; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	ordered := make([]string, 0, len(dirs))
	for d := range dirs {
		ordered = append(ordered, d)
	}
	// Deepest first: more separators, then reverse lexical.
	sort.Slice(ordered, func(i, j int) bool {
		ci, cj := strings.Count(ordered[i], "/"), strings.Count(ordered[j], "/")
		if ci != cj {
			return ci > cj
		}
		return ordered[i] > ordered[j]
	})
	for _, d := range ordered {
		p := filepath.Join(root, filepath.FromSlash(d))
		if ents, err := os.ReadDir(p); err == nil && len(ents) == 0 {
			if err := os.Remove(p); err != nil {
				return err
			}
		}
	}
	return nil
}

func throughRealDirs(root, rel string) bool {
	p := root
	for _, part := range strings.Split(path.Dir(rel), "/") {
		if part == "." {
			break
		}
		p = filepath.Join(p, part)
		info, err := os.Lstat(p)
		if err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

// RemoveTemps removes this package's stray temp files from dir.
func RemoveTemps(dir string) error {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if e.Type().IsRegular() && IsTempName(e.Name()) {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// Manifest is the ownership file of a directory whose every file the
// command wrote: a header line, then the sorted relative path of each
// file, one per line.
type Manifest struct {
	Name   string // file name inside the directory, e.g. ".byob-site"
	Header string // first line, with a format version
}

// Parse reads a manifest's content, rejecting an unknown header,
// unsorted or duplicate lines and paths that leave the directory.
func (m Manifest) Parse(data []byte) ([]string, error) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	if !sc.Scan() || sc.Text() != m.Header {
		return nil, fmt.Errorf("first line is not %q", m.Header)
	}
	var paths []string
	for sc.Scan() {
		p := sc.Text()
		if !LocalPath(p) || p == m.Name {
			return nil, fmt.Errorf("bad entry %q", p)
		}
		if n := len(paths); n > 0 && paths[n-1] >= p {
			return nil, fmt.Errorf("entries are not sorted and unique at %q", p)
		}
		paths = append(paths, p)
	}
	return paths, sc.Err()
}

// Valid is Parse for CheckOwned.
func (m Manifest) Valid(data []byte) error {
	_, err := m.Parse(data)
	return err
}

func (m Manifest) encode(paths []string) []byte {
	var b strings.Builder
	b.WriteString(m.Header + "\n")
	for _, p := range paths {
		b.WriteString(p + "\n")
	}
	return []byte(b.String())
}

// WriteTree makes dir hold exactly files (relative slash paths to
// content) plus the manifest, removing what the previous manifest
// listed and files no longer has. The order keeps a run stopped
// anywhere recoverable: the manifest first covers the previous and the
// planned files, leftovers go, the files are written, and the manifest
// is rewritten to list only them. It refuses to write over a file the
// previous manifest doesn't list.
func (m Manifest) WriteTree(dir string, files map[string][]byte) error {
	if err := Guard(dir); err != nil {
		return err
	}
	if err := CheckOwned(dir, m.Name, m.Valid); err != nil {
		return err
	}
	var prev []string
	if data, err := os.ReadFile(filepath.Join(dir, m.Name)); err == nil {
		if prev, err = m.Parse(data); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	listed := map[string]bool{}
	for _, p := range prev {
		listed[p] = true
	}
	planned := make([]string, 0, len(files))
	for p := range files {
		if !LocalPath(p) || p == m.Name {
			return fmt.Errorf("%w: %q is not a plain relative path", ErrRefused, p)
		}
		planned = append(planned, p)
	}
	sort.Strings(planned)
	for _, p := range planned {
		if listed[p] {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(p))); err == nil {
			return fmt.Errorf("%w: %s already exists in %s and %s does not list it", ErrRefused, p, dir, m.Name)
		}
		// Nor through one: a file or symlink where a directory goes.
		for d := path.Dir(p); d != "."; d = path.Dir(d) {
			info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(d)))
			if err == nil && !info.IsDir() {
				return fmt.Errorf("%w: %s in %s is in the way of %s and %s does not list it", ErrRefused, d, dir, p, m.Name)
			}
		}
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	all := append(append([]string(nil), prev...), planned...)
	sort.Strings(all)
	all = compact(all)
	if err := WriteAtomic(dir, m.Name, m.encode(all)); err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, p := range planned {
		keep[p] = true
	}
	var stale []string
	for _, p := range prev {
		if !keep[p] {
			stale = append(stale, p)
		}
	}
	if err := RemoveFiles(dir, stale); err != nil {
		return err
	}
	for _, p := range planned {
		if err := WriteFile(dir, p, files[p]); err != nil {
			return err
		}
	}
	if err := WriteAtomic(dir, m.Name, m.encode(planned)); err != nil {
		return err
	}
	return RemoveTemps(dir)
}

func compact(sorted []string) []string {
	out := sorted[:0]
	for i, s := range sorted {
		if i == 0 || s != sorted[i-1] {
			out = append(out, s)
		}
	}
	return out
}
