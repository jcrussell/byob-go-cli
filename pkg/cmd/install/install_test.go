package install

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/bd/bdtest"
	"github.com/jcrussell/byob-go-cli/internal/cmdtest"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

func testOpts(t *testing.T, fake *bdtest.Fake) (*Options, *strings.Builder) {
	t.Helper()
	c := cmdtest.Corpus(t,
		map[string]string{"x/byob-x.md": cmdtest.Decision("byob-x", "", "root", ""), "x/byob-x.1.md": cmdtest.Decision("byob-x.1", "byob-x", "one", "")},
		map[string]string{"tip.md": cmdtest.Memory("tip", "A tip.")})
	ios, _, _, _ := iostreams.Test()
	sb := &strings.Builder{}
	ios.Out = sb
	return &Options{
		IO: ios, BD: cmdtest.BD(fake), BuildVersion: "v0.4.0", Dir: ".",
		Corpus: func() (*corpus.Corpus, error) { return c, nil },
	}, sb
}

func TestInstall_freshRepo(t *testing.T) {
	fake := &bdtest.Fake{}
	opts, out := testOpts(t, fake)
	opts.Init, opts.Prefix = true, "t"
	if err := installRun(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if len(fake.Records) != 2 || fake.Mems["tip"] != "A tip." {
		t.Errorf("records=%d mems=%v", len(fake.Records), fake.Mems)
	}
	if fake.Config[bd.KeyVersion] != "v0.4.0" || fake.Config[bd.KeyTypesCustom] != "byob" {
		t.Errorf("config = %v", fake.Config)
	}
	if !strings.Contains(out.String(), "Installed byob v0.4.0") {
		t.Errorf("out = %q", out.String())
	}
}

func TestInstall_preservesExistingCustomTypes(t *testing.T) {
	fake := bdtest.NewWorkspace()
	fake.Config = map[string]string{bd.KeyTypesCustom: "spike"}
	opts, _ := testOpts(t, fake)
	if err := installRun(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if got := fake.Config[bd.KeyTypesCustom]; got != "spike,byob" {
		t.Errorf("types.custom = %q", got)
	}
}

func TestInstall_refusals(t *testing.T) {
	t.Run("no workspace, no --init", func(t *testing.T) {
		fake := &bdtest.Fake{}
		opts, _ := testOpts(t, fake)
		err := installRun(context.Background(), opts)
		if !errors.As(err, new(*cmdutil.FlagError)) || len(fake.Calls) != 0 {
			t.Errorf("err=%v calls=%v; want FlagError and no writes", err, fake.Calls)
		}
	})
	t.Run("already seeded", func(t *testing.T) {
		fake := bdtest.NewWorkspace()
		opts, _ := testOpts(t, fake)
		if err := installRun(context.Background(), opts); err != nil {
			t.Fatal(err)
		}
		fake.Calls = nil
		err := installRun(context.Background(), opts)
		if !errors.As(err, new(*cmdutil.FlagError)) || !strings.Contains(err.Error(), "already has 2 byob records") {
			t.Errorf("err = %v", err)
		}
		if len(fake.Calls) != 0 {
			t.Errorf("refusal wrote to bd: %v", fake.Calls)
		}
	})
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name string
		o    Options
		ok   bool
	}{
		{"release build", Options{BuildVersion: "v0.4.0"}, true},
		{"devel refused", Options{BuildVersion: "(devel)"}, false},
		{"pseudo-version refused", Options{BuildVersion: "v0.4.1-0.20261107000000-abcdef123456"}, false},
		{"devel with override", Options{BuildVersion: "(devel)", AsVersion: "v0.4.0"}, true},
		{"bad override", Options{BuildVersion: "(devel)", AsVersion: "0.4"}, false},
		{"reserved prefix", Options{BuildVersion: "v0.4.0", Init: true, Prefix: "byob"}, false},
		{"init with prefix", Options{BuildVersion: "v0.4.0", Init: true, Prefix: "mytool"}, true},
		{"prefix without init", Options{BuildVersion: "v0.4.0", Prefix: "mytool"}, false},
		{"init without prefix", Options{BuildVersion: "v0.4.0", Init: true}, false},
	}
	for _, tc := range cases {
		err := tc.o.Validate()
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		if err != nil && !errors.As(err, new(*cmdutil.FlagError)) {
			t.Errorf("%s: %v is not a FlagError", tc.name, err)
		}
	}
}

func TestInstall_memoryCollision(t *testing.T) {
	fake := bdtest.NewWorkspace()
	fake.Mems = map[string]string{"tip": "the target's own tip"}
	opts, out := testOpts(t, fake)
	err := installRun(context.Background(), opts)
	if !errors.As(err, new(*cmdutil.FlagError)) || !strings.Contains(err.Error(), "tip") {
		t.Fatalf("err = %v, want FlagError naming tip", err)
	}
	// Refusals come before any write, types.custom included.
	if len(fake.Calls) != 0 {
		t.Fatalf("wrote to bd despite the collision: %v", fake.Calls)
	}
	opts.Yes = true
	if err := installRun(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if fake.Mems["tip"] != "A tip." || !strings.Contains(out.String(), "Overwrote 1 existing memories") {
		t.Errorf("mem=%q out=%q", fake.Mems["tip"], out.String())
	}
}
