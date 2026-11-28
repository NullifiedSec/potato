//go:build linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPackedCheckpointResume(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "blogs")
	dir := filepath.Join(root, "sample")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"metadata.json": `{"id":"sample","status":"published","locales":{"en":{"source":"en.md","title":"Sample"}}}`, "en.md": "A small checkpoint fixture."} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cp := filepath.Join(base, "checkpoints")
	first := filepath.Join(base, "first.pack")
	if err := packContent(root, first, cp, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatal("partial package published")
	}
	if err := packContent(root, first, cp, 0); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(base, "second.pack")
	if err := packContent(root, second, cp, 0); err != nil {
		t.Fatal(err)
	}
	a, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("checkpoint replay not deterministic")
	}
	if err := packContent(root, first, cp, 0); err == nil {
		t.Fatal("overwrote existing package")
	}
	if err := os.WriteFile(filepath.Join(dir, "en.md"), []byte("Changed checkpoint fixture."), 0600); err != nil {
		t.Fatal(err)
	}
	third := filepath.Join(base, "third.pack")
	if err := packContent(root, third, cp, 0); err != nil {
		t.Fatal(err)
	}
	c, err := os.ReadFile(third)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a, c) {
		t.Fatal("changed source reused stale checkpoint")
	}
}
