//go:build linux

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAutoWorkerBudget(t *testing.T) {
	for _, tc := range []struct {
		cpu            int
		headroom, soft int64
		want           int
	}{
		{12, -1, 1 << 62, 1}, {1, 8 << 30, 1 << 62, 1}, {12, 8 << 30, 1 << 62, 8},
		{12, 1024 * mib, 1 << 62, 3}, {12, 8 << 30, 32 * mib, 1}, {12, 8 << 30, 320 * mib, 2},
		{4, 8 << 30, 1 << 62, 4}, {12, 128 * mib, 1 << 62, 1},
	} {
		if got := autoWorkerBudget(tc.cpu, tc.headroom, tc.soft); got != tc.want {
			t.Fatalf("%+v: got %d", tc, got)
		}
	}
}

func TestParallelPackBudgetAndDeterminism(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "blogs")
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("post-%d", i)
		dir := filepath.Join(root, id)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		meta := fmt.Sprintf(`{"id":%q,"status":"published","dialect":"rich","locales":{"en":{"source":"en.md","title":"Example"}}}`, id)
		if err := os.WriteFile(filepath.Join(dir, "metadata.json"), []byte(meta), 0600); err != nil {
			t.Fatal(err)
		}
		source := "# Article " + id + "\n\nShared search terms.\n\n```go\npackage main\nfunc main() {}\n```\n"
		if err := os.WriteFile(filepath.Join(dir, "en.md"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	serial := filepath.Join(base, "serial.pack")
	parallel := filepath.Join(base, "parallel.pack")
	cp := filepath.Join(base, "parallel-cp")
	if err := packContentWorkers(root, serial, filepath.Join(base, "serial-cp"), 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := packContentWorkers(root, parallel, cp, 2, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(parallel); !os.IsNotExist(err) {
		t.Fatal("published incomplete package")
	}
	files, err := filepath.Glob(filepath.Join(cp, "*.json"))
	if err != nil || len(files) != 2 {
		t.Fatal("step exceeded budget", len(files), err)
	}
	if err := packContentWorkers(root, parallel, cp, 0, 4); err != nil {
		t.Fatal(err)
	}
	a, err := os.ReadFile(serial)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(parallel)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("parallel output differs")
	}
}
