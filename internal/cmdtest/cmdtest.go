// Package cmdtest builds small corpora and factories for command tests.
package cmdtest

import (
	"testing"
	"testing/fstest"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/bd/bdtest"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
)

// Decision returns markdown for a byob decision.
func Decision(id, parent, body, revs string) string {
	s := "---\nid: " + id + "\ntitle: T " + id + "\ntype: byob\npriority: 2\nstatus: open\n"
	if parent != "" {
		s += "parent: " + parent + "\n"
	}
	return s + "labels:\n  - x\n" + revs + "---\n\n## Description\n\n" + body + "\n"
}

// Memory returns markdown for a memory.
func Memory(key, body string) string { return "---\nkey: " + key + "\n---\n\n" + body + "\n" }

// Corpus loads a corpus from path→text maps.
func Corpus(t *testing.T, decisions, memories map[string]string) *corpus.Corpus {
	t.Helper()
	d, m := fstest.MapFS{}, fstest.MapFS{}
	for p, s := range decisions {
		d[p] = &fstest.MapFile{Data: []byte(s)}
	}
	for p, s := range memories {
		m[p] = &fstest.MapFile{Data: []byte(s)}
	}
	c, err := corpus.Load(d, m)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// BD returns a Factory-shaped BD closure serving f.
func BD(f *bdtest.Fake) func(string) (bd.Client, error) {
	return func(string) (bd.Client, error) { return f, nil }
}
