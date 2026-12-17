package outdir

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

var m = Manifest{Name: ".t-out", Header: "t manifest 1"}

func TestIsTempName(t *testing.T) {
	for name, want := range map[string]bool{
		".byob-tmp-123": true, ".byob-tmp-": false, ".byob-tmp-12a": false, "byob-tmp-1": false,
	} {
		if got := IsTempName(name); got != want {
			t.Errorf("IsTempName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestManifestParse(t *testing.T) {
	if got, err := m.Parse([]byte("t manifest 1\na.html\nb/c.html\n")); err != nil || len(got) != 2 {
		t.Fatalf("control: got %v, %v", got, err)
	}
	for _, bad := range []string{
		"", "other 1\n", "t manifest 1\na.html", "t manifest 1\nb\na\n", "t manifest 1\na\na\n",
		"t manifest 1\n../x\n", "t manifest 1\n/abs\n", "t manifest 1\n.t-out\n", "t manifest 1\na//b\n",
	} {
		if _, err := m.Parse([]byte(bad)); err == nil {
			t.Errorf("Parse(%q) accepted", bad)
		}
	}
}

func TestCheckOwned(t *testing.T) {
	dir := t.TempDir()
	if err := CheckOwned(filepath.Join(dir, "missing"), m.Name, m.Valid); err != nil {
		t.Errorf("missing dir: %v", err)
	}
	// Our own temp litter doesn't make a directory foreign.
	if err := os.WriteFile(filepath.Join(dir, ".byob-tmp-42"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckOwned(dir, m.Name, m.Valid); err != nil {
		t.Errorf("dir holding only temp litter: %v", err)
	}
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckOwned(dir, m.Name, m.Valid); !errors.Is(err, ErrRefused) {
		t.Errorf("foreign file: err = %v", err)
	}
	if err := CheckOwned(file, m.Name, m.Valid); !errors.Is(err, ErrRefused) {
		t.Errorf("not a directory: err = %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, m.Name), []byte("garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckOwned(dir, m.Name, m.Valid); !errors.Is(err, ErrRefused) {
		t.Errorf("invalid manifest: err = %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, m.Name), []byte(m.Header+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckOwned(dir, m.Name, m.Valid); err != nil {
		t.Errorf("valid manifest: %v", err)
	}
}

func TestWriteFileRefusesSymlinks(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(root, "link")); err != nil {
		t.Skip(err)
	}
	if err := WriteFile(root, "link/x", []byte("x")); !errors.Is(err, ErrRefused) {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(elsewhere, "x")); err == nil {
		t.Error("wrote through the symlink")
	}
	if err := WriteFile(root, "real/x", []byte("x")); err != nil {
		t.Errorf("control: %v", err)
	}
}

func mkfile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
}

// A listed path under a symlinked directory must not reach outside
// root, and a listed path that is now a symlink or directory is left
// alone: RemoveFiles deletes only regular files through real dirs.
func TestRemoveFiles_staysInside(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	victim := filepath.Join(elsewhere, "x")
	mkfile(t, victim, "not yours")
	symlink(t, elsewhere, filepath.Join(root, "link"))
	symlink(t, victim, filepath.Join(root, "file-link"))
	mkfile(t, filepath.Join(root, "real", "f"), "yours")

	if err := RemoveFiles(root, []string{"file-link", "link/x", "real/f"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(victim); err != nil {
		t.Errorf("removed a file outside root: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "file-link")); err != nil {
		t.Errorf("removed a symlink it never wrote: %v", err)
	}
	// Control: the real listed file goes, and its emptied dir with it.
	if _, err := os.Lstat(filepath.Join(root, "real")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("real/f or its dir survived: %v", err)
	}
}

// WriteFile refuses to replace a symlink at the leaf, which would
// otherwise write through it.
func TestWriteFile_refusesLeafSymlink(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	victim := filepath.Join(elsewhere, "target")
	mkfile(t, victim, "not yours")
	symlink(t, victim, filepath.Join(root, "page.html"))
	if err := WriteFile(root, "page.html", []byte("x")); !errors.Is(err, ErrRefused) {
		t.Errorf("err = %v, want refusal", err)
	}
	if got, _ := os.ReadFile(victim); string(got) != "not yours" {
		t.Errorf("wrote through the symlink: %q", got)
	}
}

func TestGuard(t *testing.T) {
	repo := t.TempDir()
	if err := Guard(filepath.Join(repo, "out")); err != nil {
		t.Fatalf("control: %v", err)
	}
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := Guard(repo)
	if !errors.Is(err, ErrUnsafeTarget) || !errors.Is(err, ErrRefused) {
		t.Errorf("repository root: err = %v", err)
	}
	if err := Guard(filepath.Join(repo, "out")); err != nil {
		t.Errorf("a subdirectory of a repository: %v", err)
	}
}

// A run that fails partway must leave a manifest covering what it
// wrote, so the next run can take over instead of refusing the files.
func TestWriteTree_interruptedRunRecovers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	if err := m.WriteTree(dir, map[string][]byte{"x.html": []byte("x")}, nil); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores the read-only directory that stops the run")
	}
	// A read-only directory makes the write of a/b.html fail after
	// 0.html is written (paths are written in sorted order).
	ro := filepath.Join(dir, "a")
	if err := os.Mkdir(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(ro, 0o755); err != nil {
			t.Error(err)
		}
	})
	files := map[string][]byte{"0.html": []byte("0"), "a/b.html": []byte("b"), "x.html": []byte("x")}
	if err := m.WriteTree(dir, files, nil); err == nil {
		t.Fatal("control: the write into the read-only directory should fail")
	}
	if _, err := os.Stat(filepath.Join(dir, "0.html")); err != nil {
		t.Fatalf("control: the first file should be written before the failure: %v", err)
	}
	if err := os.Chmod(ro, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m.WriteTree(dir, files, nil); err != nil {
		t.Errorf("rerun after the interruption: %v", err)
	}
}

// A planned path that passes through a file nothing listed is refused
// before anything is written.
func TestWriteTree_refusesUnlistedFileInTheWay(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	if err := m.WriteTree(dir, map[string][]byte{"x.html": []byte("x")}, nil); err != nil {
		t.Fatal(err)
	}
	mkfile(t, filepath.Join(dir, "a"), "in the way")
	err := m.WriteTree(dir, map[string][]byte{"0.html": []byte("0"), "a/b.html": []byte("b")}, nil)
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v, want refusal", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "0.html")); err == nil {
		t.Error("wrote before refusing")
	}
}
