// Package bdtest provides an in-memory bd.Client for command tests. It
// models the bd behaviors byob depends on: import upserts records and
// memories (and rejects type=byob until types.custom registers it), list
// fails for an unregistered type, close sets status, forget removes.
//
// Like bd.Exec, whose exec.CommandContext never starts bd on a done
// ctx, a write on a cancelled ctx fails with ctx.Err() and changes
// nothing. The fake also records it in LateWrites, so a test can assert
// that the command checked ctx before writing instead of leaning on the
// client to refuse.
package bdtest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"sort"
	"strings"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/beads"
)

// Fake is a bd.Client backed by maps. The zero value is a repo with no
// beads workspace; use NewWorkspace for an initialized one.
type Fake struct {
	BDVersion string
	Workspace bool
	Config    map[string]string
	Records   map[string]bd.Record
	Mems      map[string]string

	// Calls logs every mutating call, e.g. "import", "delete byob-x".
	Calls []string
	// Fail makes the named operation ("import", "delete", ...) return the error.
	Fail map[string]error

	// OnWrite, if set, runs after each successful write with its op name
	// ("init", "config set", "import", "close", "forget"). A test cancels
	// the command's ctx from it to interrupt a run between writes.
	OnWrite func(op string)
	// LateWrites logs each write attempted on a cancelled ctx.
	LateWrites []string

	// Exported is what Export returns: the test plants bd's JSONL.
	Exported []byte
}

// begin gates a write: on a done ctx it logs the attempt and refuses.
func (f *Fake) begin(ctx context.Context, op string) error {
	if err := ctx.Err(); err != nil {
		f.LateWrites = append(f.LateWrites, op)
		return err
	}
	return f.fail(op)
}

func (f *Fake) done(op string) {
	if f.OnWrite != nil {
		f.OnWrite(op)
	}
}

var _ bd.Client = (*Fake)(nil)

// NewWorkspace returns a Fake with an initialized workspace.
func NewWorkspace() *Fake {
	return &Fake{BDVersion: "v1.3.4", Workspace: true}
}

func (f *Fake) fail(op string) error { return f.Fail[op] }

func (f *Fake) log(format string, args ...any) {
	f.Calls = append(f.Calls, fmt.Sprintf(format, args...))
}

// Version returns the fake bd version.
func (f *Fake) Version(context.Context) (string, error) {
	if f.BDVersion == "" {
		return "v1.3.4", nil
	}
	return f.BDVersion, nil
}

// Path is what Where reports for an initialized workspace.
const Path = "/repo/.beads"

// Where returns the workspace path, or "" before Init.
func (f *Fake) Where(context.Context) (string, error) {
	if !f.Workspace {
		return "", f.fail("where")
	}
	return Path, f.fail("where")
}

// Init creates the workspace with prefix.
func (f *Fake) Init(ctx context.Context, prefix string) error {
	if err := f.begin(ctx, "init"); err != nil {
		return err
	}
	f.log("init %s", prefix)
	f.Workspace = true
	f.set("issue_prefix", prefix)
	f.done("init")
	return nil
}

func (f *Fake) set(k, v string) {
	if f.Config == nil {
		f.Config = map[string]string{}
	}
	f.Config[k] = v
}

// ConfigGet returns Config[key].
func (f *Fake) ConfigGet(_ context.Context, key string) (string, error) {
	if !f.Workspace {
		return "", fmt.Errorf("no beads database found")
	}
	return f.Config[key], f.fail("config get")
}

// ConfigSet sets Config[key].
func (f *Fake) ConfigSet(ctx context.Context, key, value string) error {
	if err := f.begin(ctx, "config set"); err != nil {
		return err
	}
	if key == bd.KeyTypesCustom {
		seen := map[string]bool{}
		for t := range strings.SplitSeq(value, ",") {
			if seen[t] {
				return fmt.Errorf("duplicate primary key given: [%s]", t)
			}
			seen[t] = true
		}
	}
	f.log("config set %s %s", key, value)
	f.set(key, value)
	f.done("config set")
	return nil
}

// ListByob returns the type=byob records.
func (f *Fake) ListByob(context.Context) ([]bd.Record, error) {
	if !bd.HasType(f.Config[bd.KeyTypesCustom], "byob") {
		return nil, fmt.Errorf(`invalid issue type "byob"`)
	}
	var out []bd.Record
	for _, r := range f.Records {
		if r.IssueType == "byob" {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, f.fail("list")
}

// ListAll returns every record, byob or not.
func (f *Fake) ListAll(context.Context) ([]bd.Record, error) {
	var out []bd.Record
	for _, r := range f.Records {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, f.fail("list all")
}

// Memories returns a copy of the memories.
func (f *Fake) Memories(context.Context) (map[string]string, error) {
	out := map[string]string{}
	maps.Copy(out, f.Mems)
	return out, f.fail("memories")
}

// Import loads the records and memories in the JSONL file at path.
func (f *Fake) Import(ctx context.Context, path string) error {
	if err := f.begin(ctx, "import"); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	recs := map[string]bd.Record{}
	mems := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var head struct {
			Type string `json:"_type"`
		}
		if err := json.Unmarshal(sc.Bytes(), &head); err != nil {
			return err
		}
		if head.Type == "memory" {
			var m beads.Memory
			if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
				return err
			}
			mems[m.Key] = m.Value
			continue
		}
		var b beads.Bead
		if err := json.Unmarshal(sc.Bytes(), &b); err != nil {
			return err
		}
		if b.IssueType == "byob" && !bd.HasType(f.Config[bd.KeyTypesCustom], "byob") {
			return fmt.Errorf("validation failed for issue %s: invalid issue type: byob", b.ID)
		}
		recs[b.ID] = FromBead(&b)
	}
	if err := sc.Err(); err != nil {
		return err
	}
	// bd validates the whole file before writing any of it.
	if f.Records == nil {
		f.Records = map[string]bd.Record{}
	}
	if f.Mems == nil {
		f.Mems = map[string]string{}
	}
	for id, r := range recs {
		if old, ok := f.Records[id]; ok {
			r.Labels = union(old.Labels, r.Labels) // bd merges labels additively
		}
		f.Records[id] = r
	}
	maps.Copy(f.Mems, mems)
	f.log("import")
	f.done("import")
	return nil
}

// Close closes ids.
func (f *Fake) Close(ctx context.Context, ids []string, reason string) error {
	if err := f.begin(ctx, "close"); err != nil {
		return err
	}
	for _, id := range ids {
		if _, ok := f.Records[id]; !ok {
			return fmt.Errorf("issue %s not found", id)
		}
	}
	// Like bd 1.3.4: ids close in order, and a parent with an open
	// child is refused (the ones before it stay closed).
	for _, id := range ids {
		for _, c := range f.Records {
			if c.Parent == id && c.Status != "closed" {
				return fmt.Errorf("cannot close %s: 1 open child issue(s)", id)
			}
		}
		r := f.Records[id]
		r.Status = "closed"
		f.Records[id] = r
		f.log("close %s: %s", id, reason)
	}
	f.done("close")
	return nil
}

// Forget removes the memory under key.
func (f *Fake) Forget(ctx context.Context, key string) error {
	if err := f.begin(ctx, "forget"); err != nil {
		return err
	}
	if _, ok := f.Mems[key]; !ok {
		return fmt.Errorf("no memory with key %q", key)
	}
	delete(f.Mems, key)
	f.log("forget %s", key)
	f.done("forget")
	return nil
}

// FromBead converts a JSONL bead to the shape `bd list --json` returns.
func FromBead(b *beads.Bead) bd.Record {
	return bd.Record{
		ID:          b.ID,
		Title:       b.Title,
		Description: b.Description,
		Design:      b.Design,
		Status:      b.Status,
		Priority:    b.Priority,
		IssueType:   b.IssueType,
		Labels:      append([]string(nil), b.Labels...),
		Parent:      b.ParentID(),
	}
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string(nil), a...), b...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// Export returns Exported.
func (f *Fake) Export(context.Context) ([]byte, error) {
	if err := f.fail("export"); err != nil {
		return nil, err
	}
	return f.Exported, nil
}
