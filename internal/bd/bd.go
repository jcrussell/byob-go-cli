// Package bd is the only way byob touches a target repo's beads
// database: a narrow Client interface over the bd CLI, with an exec
// implementation here and an in-memory fake in bdtest.
package bd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/jcrussell/byob-go-cli/internal/semver"
)

// Record is the subset of `bd list --json` byob reads.
type Record struct {
	ID           string       `json:"id"`
	Title        string       `json:"title"`
	Description  string       `json:"description"`
	Design       string       `json:"design"`
	Notes        string       `json:"notes"`
	Status       string       `json:"status"`
	Priority     int          `json:"priority"`
	IssueType    string       `json:"issue_type"`
	Labels       []string     `json:"labels"`
	Parent       string       `json:"parent"`
	Dependencies []Dependency `json:"dependencies"`
}

// Dependency is one edge from a record to the issue it depends on.
type Dependency struct {
	DependsOnID string `json:"depends_on_id"`
	Type        string `json:"type"`
}

// Client is every bd operation byob and byob-dev need.
type Client interface {
	// Version returns bd's version as vN.N.N.
	Version(ctx context.Context) (string, error)
	// Where returns the .beads directory bd resolves from the working
	// directory (bd walks up, like git), or "" when there is none.
	Where(ctx context.Context) (string, error)
	// Init creates a workspace with prefix (a no-op if one exists).
	Init(ctx context.Context, prefix string) error
	// ConfigGet returns a config value, "" when unset.
	ConfigGet(ctx context.Context, key string) (string, error)
	ConfigSet(ctx context.Context, key, value string) error
	// ListByob returns every type=byob record in any status. It fails
	// if "byob" is not a registered custom type.
	ListByob(ctx context.Context) ([]Record, error)
	// ListAll returns every record of every type in any status.
	ListAll(ctx context.Context) ([]Record, error)
	// Memories returns every memory, key to value.
	Memories(ctx context.Context) (map[string]string, error)
	Import(ctx context.Context, path string) error
	// Close closes ids with reason. byob never deletes: bd delete strips
	// other beads' dependency links and rewrites their text mentions.
	Close(ctx context.Context, ids []string, reason string) error
	Forget(ctx context.Context, key string) error
	// Export returns `bd export --include-memories`: every record and
	// memory as JSONL.
	Export(ctx context.Context) ([]byte, error)
}

// MinVersion is the oldest bd byob supports (`bd init --init-if-missing`).
const MinVersion = "v1.1.0"

// Keys byob reads and writes in bd config.
const (
	KeyTypesCustom = "types.custom"
	// KeyVersion records the byob release a target was seeded or last
	// upgraded from. bd 1.3.4 accepts any key but warns outside the
	// custom.* namespace, which is the one it reserves for callers.
	KeyVersion = "custom.byob.version"
)

// Exec runs the bd binary at Bin with working directory Dir. bd's own
// progress output from write commands goes to Progress (nil discards).
type Exec struct {
	Bin      string
	Dir      string
	Progress io.Writer
}

var _ Client = (*Exec)(nil)

// Error is a failed bd invocation.
type Error struct {
	Args   []string
	Stderr string
	Err    error
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		msg = e.Err.Error()
	}
	return fmt.Sprintf("bd %s: %s", strings.Join(e.Args, " "), msg)
}

func (e *Error) Unwrap() error { return e.Err }

func (b *Exec) run(ctx context.Context, progress bool, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, b.Bin, args...)
	cmd.Dir = b.Dir
	cmd.Env = append(os.Environ(), "BD_NON_INTERACTIVE=1")
	// On cancel, ask bd to stop (it may be mid-write) before killing it.
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 10 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if progress && b.Progress != nil {
		cmd.Stdout = io.MultiWriter(&stdout, b.Progress)
		cmd.Stderr = io.MultiWriter(&stderr, b.Progress)
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return stdout.Bytes(), &Error{Args: args, Stderr: stderr.String(), Err: err}
	}
	return stdout.Bytes(), nil
}

var versionRE = regexp.MustCompile(`\b(\d+)\.(\d+)\.(\d+)\b`)

// Version runs `bd version` and returns its vMAJOR.MINOR.PATCH.
func (b *Exec) Version(ctx context.Context) (string, error) {
	out, err := b.run(ctx, false, "version")
	if err != nil {
		return "", err
	}
	m := versionRE.FindStringSubmatch(string(out))
	if m == nil {
		return "", fmt.Errorf("bd version: unrecognized output %q", strings.TrimSpace(string(out)))
	}
	return "v" + m[1] + "." + m[2] + "." + m[3], nil
}

// Where runs `bd where` and returns the workspace path, or "" when
// there is none.
func (b *Exec) Where(ctx context.Context) (string, error) {
	out, err := b.run(ctx, false, "where", "--json")
	return ParseWhere(out, err)
}

// ParseWhere interprets `bd where --json` output and its run error.
func ParseWhere(out []byte, runErr error) (string, error) {
	var res struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	jerr := json.Unmarshal(out, &res)
	if runErr != nil {
		if jerr == nil && res.Error == "no_beads_directory" {
			return "", nil
		}
		return "", runErr
	}
	if jerr != nil {
		return "", fmt.Errorf("bd where: %w", jerr)
	}
	if res.Path == "" {
		return "", fmt.Errorf("bd where: no path in output")
	}
	return res.Path, nil
}

// Init runs `bd init` with prefix.
func (b *Exec) Init(ctx context.Context, prefix string) error {
	_, err := b.run(ctx, true, "init", "--init-if-missing", "--prefix", prefix)
	return err
}

// ConfigGet runs `bd config get`; an unset key is "".
func (b *Exec) ConfigGet(ctx context.Context, key string) (string, error) {
	out, err := b.run(ctx, false, "config", "get", key, "--json")
	if err != nil {
		return "", err
	}
	return ParseConfigGet(out)
}

// ParseConfigGet reads `bd config get --json`; an unset key is "".
func ParseConfigGet(out []byte) (string, error) {
	var res struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return "", fmt.Errorf("bd config get: %w", err)
	}
	return res.Value, nil
}

// ConfigSet runs `bd config set`.
func (b *Exec) ConfigSet(ctx context.Context, key, value string) error {
	_, err := b.run(ctx, false, "config", "set", key, value)
	return err
}

// ListByob runs `bd list --type=byob --all`.
func (b *Exec) ListByob(ctx context.Context) ([]Record, error) {
	out, err := b.run(ctx, false, "list", "--type=byob", "--all", "--limit", "0", "--json")
	if err != nil {
		return nil, err
	}
	return ParseList(out)
}

// ListAll runs `bd list --all`.
func (b *Exec) ListAll(ctx context.Context) ([]Record, error) {
	out, err := b.run(ctx, false, "list", "--all", "--limit", "0", "--json")
	if err != nil {
		return nil, err
	}
	return ParseList(out)
}

// ParseList reads `bd list --json`.
func ParseList(out []byte) ([]Record, error) {
	var recs []Record
	if err := json.Unmarshal(out, &recs); err != nil {
		return nil, fmt.Errorf("bd list: %w", err)
	}
	return recs, nil
}

// Memories runs `bd memories` and returns the memories by key.
func (b *Exec) Memories(ctx context.Context) (map[string]string, error) {
	out, err := b.run(ctx, false, "memories", "--json")
	if err != nil {
		return nil, err
	}
	return ParseMemories(out)
}

// ParseMemories reads `bd memories --json`.
func ParseMemories(out []byte) (map[string]string, error) {
	// bd 1.3.4 emits {"<key>": "<value>", ..., "schema_version": 1}.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("bd memories: %w", err)
	}
	mems := make(map[string]string, len(raw))
	for k, v := range raw {
		var s string
		if json.Unmarshal(v, &s) != nil {
			continue // schema_version and any other non-memory field
		}
		mems[k] = s
	}
	return mems, nil
}

// Import is quiet on success: bd lists every record it touched, which for
// byob is all of them on every run (the artifact carries no timestamps),
// and the caller prints its own summary. On failure bd's stderr is in the
// returned *Error.
func (b *Exec) Import(ctx context.Context, path string) error {
	_, err := b.run(ctx, false, "import", path)
	return err
}

// Close runs `bd close` on ids with reason.
func (b *Exec) Close(ctx context.Context, ids []string, reason string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := b.run(ctx, true, append(append([]string{"close"}, ids...), "--reason", reason)...)
	return err
}

// Forget runs `bd forget` on key.
func (b *Exec) Forget(ctx context.Context, key string) error {
	_, err := b.run(ctx, true, "forget", key)
	return err
}

// Export runs `bd export --include-memories`.
func (b *Exec) Export(ctx context.Context) ([]byte, error) {
	return b.run(ctx, false, "export", "--include-memories")
}

// CheckVersion fails when v (as Version returns it) is older than MinVersion.
func CheckVersion(v string) error {
	got, err := semver.Parse(v)
	if err != nil {
		return err
	}
	min, _ := semver.Parse(MinVersion)
	if semver.Compare(got, min) < 0 {
		return fmt.Errorf("bd %s is too old; byob needs bd >= %s", v, MinVersion)
	}
	return nil
}

// HasType reports whether a comma-separated types.custom value lists t.
func HasType(custom, t string) bool {
	for s := range strings.SplitSeq(custom, ",") {
		if strings.TrimSpace(s) == t {
			return true
		}
	}
	return false
}

// AddType appends t to a types.custom value unless it is already there.
// bd rejects a list that names a type twice.
func AddType(custom, t string) string {
	if HasType(custom, t) {
		return custom
	}
	if strings.TrimSpace(custom) == "" {
		return t
	}
	return custom + "," + t
}
