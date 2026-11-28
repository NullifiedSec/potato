package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIncrementalStage(t *testing.T) {
	p := filepath.Join(t.TempDir(), "out")
	state := make(generationState)
	calls := 0
	build := func() error { calls++; return os.WriteFile(p, []byte("expected"), 0600) }
	run := func(key string) {
		t.Helper()
		if err := runStage(state, "fixture", key, []string{p}, build); err != nil {
			t.Fatal(err)
		}
	}
	run("v1")
	run("v1")
	if calls != 1 {
		t.Fatal("unchanged stage rebuilt")
	}
	if err := os.WriteFile(p, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	run("v1")
	if calls != 2 {
		t.Fatal("corruption not detected")
	}
	run("v2")
	if calls != 3 {
		t.Fatal("tool/input change ignored")
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	run("v2")
	if calls != 4 {
		t.Fatal("missing output not detected")
	}
}

func TestGeneratedDirectoryRejectsStaleFiles(t *testing.T) {
	dir := t.TempDir()
	expected := filepath.Join(dir, "home-terminal.html")
	if err := os.WriteFile(expected, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateGeneratedDirectory(dir, []string{expected}); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "old-secret.html.br")
	if err := os.WriteFile(stale, []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateGeneratedDirectory(dir, []string{expected}); err == nil {
		t.Fatal("unexpected file accepted")
	}
	if _, err := os.Stat(stale); err != nil {
		t.Fatal("stale file was removed")
	}
}
