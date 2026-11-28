//go:build linux

package admission

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVisibleAncestorLimits(t *testing.T) {
	dir := t.TempDir()
	proc := filepath.Join(dir, "proc")
	cg := filepath.Join(dir, "cgroup")
	files := map[string]string{
		filepath.Join(proc, "meminfo"):               "MemAvailable: 1048576 kB\n",
		filepath.Join(proc, "self/cgroup"):           "0::/parent/child\n",
		filepath.Join(cg, "cgroup.controllers"):      "cpu memory\n",
		filepath.Join(cg, "parent/memory.max"):       "67108864\n",
		filepath.Join(cg, "parent/memory.current"):   "50331648\n",
		filepath.Join(cg, "parent/cpu.max"):          "25000 100000\n",
		filepath.Join(cg, "parent/child/memory.max"): "max\n",
		filepath.Join(cg, "parent/child/cpu.max"):    "max 100000\n",
	}
	for path, data := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got := sampleFrom(proc, cg); got != (Sample{16 * MiB, .25}) {
		t.Fatal(got)
	}
	if err := os.Remove(filepath.Join(cg, "parent/cpu.max")); err != nil {
		t.Fatal(err)
	}
	if got := sampleFrom(proc, cg); got.Headroom != -1 {
		t.Fatal("unknown quota not conservative", got)
	}
}
