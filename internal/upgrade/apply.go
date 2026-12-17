package upgrade

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/semver"
)

// ImportCorpus writes c's JSONL to a temp file and `bd import`s it.
func ImportCorpus(ctx context.Context, client bd.Client, c *corpus.Corpus) (err error) {
	f, err := os.CreateTemp("", "byob-*.jsonl")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.Remove(f.Name())) }()
	if err = c.WriteJSONL(f); err != nil {
		return errors.Join(fmt.Errorf("write %s: %w", f.Name(), err), f.Close())
	}
	if err = f.Close(); err != nil {
		return err
	}
	return client.Import(ctx, f.Name())
}

// ReleaseVersion picks the version to record in a target: override when
// set, else the binary's own build version when it is a release. ok is
// false for a development build without an override.
func ReleaseVersion(build, override string) (v string, ok bool, err error) {
	if override != "" {
		if _, err := semver.Parse(override); err != nil {
			return "", false, err
		}
		return override, true, nil
	}
	if semver.IsRelease(build) {
		return build, true, nil
	}
	return "", false, nil
}
