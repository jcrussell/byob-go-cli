package upgrade

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/bd/bdtest"
	"github.com/jcrussell/byob-go-cli/internal/cmdtest"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/upgrade"
	"github.com/jcrussell/byob-go-cli/pkg/cmd/prompt"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

const fix = "revisions:\n  - version: v0.4.0\n    kind: correction\n    summary: was wrong\n    check: grep for foo\n"

// seeded returns a fake holding the "old" release and the "new" corpus
// to upgrade it to.
func seeded(t *testing.T) (*bdtest.Fake, *corpus.Corpus) {
	t.Helper()
	old := cmdtest.Corpus(t,
		map[string]string{
			"x/byob-x.md":   cmdtest.Decision("byob-x", "", "root", ""),
			"x/byob-x.1.md": cmdtest.Decision("byob-x.1", "byob-x", "old advice", ""),
			"x/byob-x.2.md": cmdtest.Decision("byob-x.2", "byob-x", "retired", ""),
		},
		map[string]string{"tip.md": cmdtest.Memory("tip", "A tip."), "old-tip.md": cmdtest.Memory("old-tip", "Old.")})
	fake := bdtest.NewWorkspace()
	fake.Config = map[string]string{bd.KeyTypesCustom: "byob", bd.KeyVersion: "v0.3.1"}
	if err := upgrade.ImportCorpus(context.Background(), fake, old); err != nil {
		t.Fatal(err)
	}
	fake.Mems["own-memory"] = "the target's own"
	fake.Calls = nil

	next := cmdtest.Corpus(t,
		map[string]string{
			"x/byob-x.md":   cmdtest.Decision("byob-x", "", "root", ""),
			"x/byob-x.1.md": cmdtest.Decision("byob-x.1", "byob-x", "new advice", fix),
			"x/byob-x.3.md": cmdtest.Decision("byob-x.3", "byob-x", "brand new", ""),
		},
		map[string]string{"tip.md": cmdtest.Memory("tip", "A tip."), corpus.RetiredFile: "old-tip v0.4.0 " + corpus.ValueHash("Old.") + " gone\n"})
	return fake, next
}

// opts returns Options for fake and the stderr the text report and
// status lines go to.
func opts(fake *bdtest.Fake, c *corpus.Corpus, p prompt.Prompter) (*Options, *strings.Builder) {
	ios, _, _, _ := iostreams.Test()
	errOut := &strings.Builder{}
	ios.ErrOut = errOut
	return &Options{
		IO: ios, BD: cmdtest.BD(fake), Prompter: p, BuildVersion: "v0.4.0", Dir: ".",
		Corpus: func() (*corpus.Corpus, error) { return c, nil },
	}, errOut
}

func TestUpgrade_appliesAfterYes(t *testing.T) {
	fake, next := seeded(t)
	stub := &prompt.Stub{Answer: true}
	o, out := opts(fake, next, stub)
	if err := upgradeRun(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CHECK: grep for foo", "byob-x.3", "byob-x.2", "old-tip"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, out.String())
		}
	}
	if len(stub.Asked) != 1 {
		t.Errorf("prompted %d times", len(stub.Asked))
	}
	if r, ok := fake.Records["byob-x.2"]; !ok || r.Status != "closed" {
		t.Errorf("retired decision should be closed, not deleted: %+v (present=%v)", r, ok)
	}
	if _, ok := fake.Mems["old-tip"]; ok {
		t.Error("retired memory not forgotten")
	}
	if fake.Mems["own-memory"] == "" {
		t.Error("target's own memory was forgotten")
	}
	if fake.Config[bd.KeyVersion] != "v0.4.0" {
		t.Errorf("version = %q", fake.Config[bd.KeyVersion])
	}

	// A second run has nothing to apply: no prompt, no writes.
	fake.Calls = nil
	stub.Asked = nil
	o, out = opts(fake, next, stub)
	if err := upgradeRun(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Nothing to change") || len(stub.Asked) != 0 || len(fake.Calls) != 0 {
		t.Errorf("second run: out=%q asked=%v calls=%v", out.String(), stub.Asked, fake.Calls)
	}
}

func TestUpgrade_noWritesWithoutConsent(t *testing.T) {
	cases := []struct {
		name     string
		prompter *prompt.Stub
		dryRun   bool
		wantErr  func(error) bool
	}{
		{"declined", &prompt.Stub{Answer: false}, false, func(err error) bool { return err == nil }},
		{"not a TTY", &prompt.Stub{Err: prompt.ErrNotTTY}, false, func(err error) bool {
			return errors.As(err, new(*cmdutil.FlagError))
		}},
		{"interrupted at prompt", &prompt.Stub{Err: context.Canceled}, false, func(err error) bool {
			return errors.Is(err, context.Canceled)
		}},
		{"dry run", &prompt.Stub{}, true, func(err error) bool { return err == nil }},
	}
	for _, tc := range cases {
		fake, next := seeded(t)
		o, _ := opts(fake, next, tc.prompter)
		o.DryRun = tc.dryRun
		err := upgradeRun(context.Background(), o)
		if !tc.wantErr(err) {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		if len(fake.Calls) != 0 {
			t.Errorf("%s: bd writes without consent: %v", tc.name, fake.Calls)
		}
		if tc.dryRun && len(tc.prompter.Asked) != 0 {
			t.Errorf("dry run prompted")
		}
	}
}

func TestUpgrade_yesSkipsPrompt(t *testing.T) {
	fake, next := seeded(t)
	stub := &prompt.Stub{Err: prompt.ErrNotTTY}
	o, _ := opts(fake, next, stub)
	o.Yes = true
	if err := upgradeRun(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if len(stub.Asked) != 0 || fake.Config[bd.KeyVersion] != "v0.4.0" {
		t.Errorf("asked=%v version=%q", stub.Asked, fake.Config[bd.KeyVersion])
	}
}

func TestUpgrade_needsSinceWithoutRecordedVersion(t *testing.T) {
	fake, next := seeded(t)
	delete(fake.Config, bd.KeyVersion)
	o, _ := opts(fake, next, &prompt.Stub{Answer: true})
	err := upgradeRun(context.Background(), o)
	if !errors.As(err, new(*cmdutil.FlagError)) {
		t.Fatalf("err = %v, want FlagError asking for --since", err)
	}
	o.Since = "v0.3.1"
	if err := upgradeRun(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if fake.Config[bd.KeyVersion] != "v0.4.0" {
		t.Errorf("version = %q", fake.Config[bd.KeyVersion])
	}
}

// Refusals about the target's state exit 2, like install's (see
// byobcmd.Run): the user fixes them with --since, install, or a newer
// byob.
func TestUpgrade_targetStateRefusalsAreUsageErrors(t *testing.T) {
	unseeded, _ := opts(bdtest.NewWorkspace(), &corpus.Corpus{}, &prompt.Stub{})
	if err := upgradeRun(context.Background(), unseeded); !errors.As(err, new(*cmdutil.FlagError)) || !strings.Contains(err.Error(), "no byob records") {
		t.Errorf("not seeded: err = %v", err)
	}
	for _, recorded := range []string{"v0.4.0-rc.1", "v0.9.0"} {
		fake, next := seeded(t)
		fake.Config[bd.KeyVersion] = recorded
		o, _ := opts(fake, next, &prompt.Stub{Answer: true})
		if err := upgradeRun(context.Background(), o); !errors.As(err, new(*cmdutil.FlagError)) {
			t.Errorf("recorded %s: err = %v, want FlagError", recorded, err)
		}
	}
	// Control: bd itself failing is the environment's problem, exit 1.
	fake, next := seeded(t)
	fake.Fail = map[string]error{"list all": errors.New("bd exploded")}
	o, _ := opts(fake, next, &prompt.Stub{Answer: true})
	if err := upgradeRun(context.Background(), o); err == nil || errors.As(err, new(*cmdutil.FlagError)) {
		t.Errorf("bd failure: err = %v, want a plain error", err)
	}
}

func TestValidate_dir(t *testing.T) {
	o := &Options{BuildVersion: "v0.4.0", Dir: "/nonexistent/byob-test"}
	if err := o.Validate(); !errors.As(err, new(*cmdutil.FlagError)) || !strings.Contains(err.Error(), "no such directory") {
		t.Errorf("err = %v, want a FlagError naming the missing directory", err)
	}
}

// An interrupt between apply's writes must stop it before the next one.
// The fake refuses writes on a done ctx (as bd.Exec does) and logs the
// attempt, so this fails if apply drops its ctx.Err() checks.
func TestUpgrade_stopsBetweenWritesOnCancel(t *testing.T) {
	for _, after := range []string{"import", "close", "forget"} {
		fake, next := seeded(t)
		ctx, cancel := context.WithCancel(context.Background())
		fake.OnWrite = func(op string) {
			if op == after {
				cancel()
			}
		}
		o, _ := opts(fake, next, &prompt.Stub{Answer: true})
		o.Yes = true
		err := upgradeRun(ctx, o)
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Errorf("cancel after %s: err = %v, want context.Canceled", after, err)
		}
		if len(fake.LateWrites) != 0 {
			t.Errorf("cancel after %s: wrote after cancellation: %v", after, fake.LateWrites)
		}
		if fake.Config[bd.KeyVersion] != "v0.3.1" {
			t.Errorf("cancel after %s: version recorded as %q", after, fake.Config[bd.KeyVersion])
		}
		if len(fake.Calls) == 0 {
			t.Errorf("cancel after %s: control: nothing was written before the cancel", after)
		}
	}
}

func TestUpgrade_jsonOnStdoutReportOnStderr(t *testing.T) {
	fake, next := seeded(t)
	ios, _, out, errOut := iostreams.Test()
	o := &Options{IO: ios, BD: cmdtest.BD(fake), Prompter: &prompt.Stub{}, BuildVersion: "v0.4.0", Dir: ".",
		Corpus: func() (*corpus.Corpus, error) { return next, nil }, DryRun: true}
	if err := upgradeRun(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 || !strings.Contains(errOut.String(), "byob-x.3") {
		t.Errorf("text report: stdout %q, stderr %q", out.String(), errOut.String())
	}
	out.Reset()
	o.JSON = true
	if err := upgradeRun(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "{") || !strings.Contains(out.String(), `"byob-x.3"`) {
		t.Errorf("--json: stdout %q", out.String())
	}
}

func TestValidate_devBuild(t *testing.T) {
	o := &Options{BuildVersion: "(devel)", Dir: t.TempDir()}
	if err := o.Validate(); !errors.As(err, new(*cmdutil.FlagError)) {
		t.Errorf("devel apply: err = %v, want FlagError", err)
	}
	o.DryRun = true
	if err := o.Validate(); err != nil {
		t.Errorf("devel dry run should be allowed: %v", err)
	}
}

// --since must not bypass the downgrade guard: a v0.5.0 repo planned
// against v0.4.0 would close v0.5.0's decisions and record a downgrade.
func TestUpgrade_refusesDowngradeEvenWithSince(t *testing.T) {
	for _, since := range []string{"", "v0.3.1"} {
		fake, next := seeded(t)
		fake.Config[bd.KeyVersion] = "v0.5.0"
		o, _ := opts(fake, next, &prompt.Stub{Answer: true})
		o.Since = since
		err := upgradeRun(context.Background(), o)
		if err == nil || !strings.Contains(err.Error(), "newer than this binary") {
			t.Errorf("since=%q: err = %v, want downgrade refusal", since, err)
		}
		if len(fake.Calls) != 0 {
			t.Errorf("since=%q: wrote %v", since, fake.Calls)
		}
	}
}

func TestUpgrade_refusesSinceNewerThanRelease(t *testing.T) {
	fake, next := seeded(t)
	o, _ := opts(fake, next, &prompt.Stub{Answer: true})
	o.Since = "v0.9.0"
	if err := upgradeRun(context.Background(), o); err == nil || len(fake.Calls) != 0 {
		t.Errorf("err = %v, calls = %v", err, fake.Calls)
	}
}

// bd refuses to close a parent while a child is open, so a retired
// category must close its children first.
func TestUpgrade_retiresWholeCategory(t *testing.T) {
	fake, next := seeded(t)
	for _, r := range []bd.Record{
		{ID: "byob-gone", Title: "Gone", IssueType: "byob", Status: "open"},
		{ID: "byob-gone.1", Title: "Gone child", IssueType: "byob", Status: "open", Parent: "byob-gone"},
	} {
		fake.Records[r.ID] = r
	}
	o, _ := opts(fake, next, &prompt.Stub{Answer: true})
	if err := upgradeRun(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"byob-gone", "byob-gone.1", "byob-x.2"} {
		if fake.Records[id].Status != "closed" {
			t.Errorf("%s status = %q, want closed", id, fake.Records[id].Status)
		}
	}
	if fake.Config[bd.KeyVersion] != "v0.4.0" {
		t.Errorf("version = %q", fake.Config[bd.KeyVersion])
	}
}

func TestCloseRetired_refusesNonByobIDs(t *testing.T) {
	fake := bdtest.NewWorkspace()
	fake.Records = map[string]bd.Record{"t-1": {ID: "t-1", IssueType: "byob"}}
	err := closeRetired(context.Background(), fake, []upgrade.Item{{ID: "t-1"}}, "r")
	if err == nil || len(fake.Calls) != 0 || fake.Records["t-1"].Status == "closed" {
		t.Errorf("err = %v, calls = %v", err, fake.Calls)
	}
}

func TestUpgrade_reopensClosedLiveDecision(t *testing.T) {
	fake, next := seeded(t)
	o, _ := opts(fake, next, &prompt.Stub{Answer: true})
	if err := upgradeRun(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	r := fake.Records["byob-x.1"]
	r.Status = "closed"
	fake.Records["byob-x.1"] = r
	o, out := opts(fake, next, &prompt.Stub{Answer: true})
	if err := upgradeRun(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "will be reopened") || fake.Records["byob-x.1"].Status != "open" {
		t.Errorf("status = %q, report:\n%s", fake.Records["byob-x.1"].Status, out.String())
	}
}

// A dev build doesn't know its release; a dry run must still refuse a
// repo newer than any version its corpus names.
func TestUpgrade_devDryRunRefusesNewerRepo(t *testing.T) {
	fake, next := seeded(t)
	fake.Config[bd.KeyVersion] = "v0.5.0" // corpus names v0.4.0 at most
	o, out := opts(fake, next, &prompt.Stub{})
	o.BuildVersion, o.DryRun = "(devel)", true
	err := upgradeRun(context.Background(), o)
	if err == nil || !strings.Contains(err.Error(), "newer than") || strings.Contains(out.String(), "Retired") {
		t.Errorf("err = %v, out = %q", err, out.String())
	}
}
