package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/content/compiler"
)

func TestArticleGraphMatchesCompiler(t *testing.T) {
	base := t.TempDir()
	root, dir, cache := filepath.Join(base, "source"), filepath.Join(base, "generated"), filepath.Join(base, "cache")
	for _, p := range []string{root, dir, cache} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"alpha", "bravo"} {
		p := filepath.Join(root, id)
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "metadata.json"), []byte(`{"id":"`+id+`","status":"published","locales":{"en":{"source":"en.md","title":"Example"}}}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "en.md"), []byte("shared "+id), 0600); err != nil {
			t.Fatal(err)
		}
	}
	math, err := compiler.MathFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	state := make(generationState)
	check := func(wantDirty []string) {
		t.Helper()
		nodes, err := buildGraph(root, dir, cache, "test-tool", math, application.Definition{})
		if err != nil {
			t.Fatal(err)
		}
		if err = executeGraph(nodes, state, true); err != nil {
			t.Fatal(err)
		}
		var dirty []string
		for _, n := range nodes {
			if !n.Reusable {
				dirty = append(dirty, n.ID)
			}
		}
		if wantDirty != nil {
			if len(dirty) != len(wantDirty) {
				t.Fatal(dirty, wantDirty)
			}
			for i, v := range dirty {
				if v != wantDirty[i] {
					t.Fatal(dirty, wantDirty)
				}
			}
		}
		if err = executeGraph(nodes, state, false); err != nil {
			t.Fatal(err)
		}
		compiled, err := compiler.Compile(root)
		if err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal(compiled)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, "content.json"))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal("merged bundle differs from full compiler", err)
		}
	}
	check(nil)
	check([]string{})
	if err = os.WriteFile(filepath.Join(root, "alpha", "en.md"), []byte("changed shared"), 0600); err != nil {
		t.Fatal(err)
	}
	check([]string{"article:alpha", "content"})
	if err = os.WriteFile(filepath.Join(cache, digestParts("bravo")+".json"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	check([]string{"article:bravo", "content"})
	// Move the test article out of the source tree. The cache is never an input
	// to article discovery, so removed content must not reappear.
	if err = os.Rename(filepath.Join(root, "alpha"), filepath.Join(base, "retired")); err != nil {
		t.Fatal(err)
	}
	check([]string{"content"})
}
