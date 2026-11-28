//go:build linux

package admission

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Read only visible cgroup v2 hierarchy. Missing/unparseable resource signals
// conservatively select survival; no reliance on unrestricted host totals.
func systemSample() Sample { return sampleFrom("/proc", "/sys/fs/cgroup") }
func sampleFrom(proc, root string) Sample {
	fail := Sample{Headroom: -1}
	f, err := os.Open(filepath.Join(proc, "meminfo"))
	if err != nil {
		return fail
	}
	defer f.Close()
	headroom := int64(-1)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 3 && fields[0] == "MemAvailable:" && fields[2] == "kB" {
			n, e := strconv.ParseInt(fields[1], 10, 64)
			if e != nil || n < 0 || n > 1<<50 {
				return fail
			}
			headroom = n * 1024
			break
		}
	}
	if headroom < 0 {
		return fail
	}
	cg, err := os.ReadFile(filepath.Join(proc, "self/cgroup"))
	if err != nil {
		return fail
	}
	path := ""
	for _, line := range strings.Split(string(cg), "\n") {
		if strings.HasPrefix(line, "0::") {
			path = strings.TrimPrefix(line, "0::")
			break
		}
	}
	if path == "" || !strings.HasPrefix(path, "/") || filepath.Clean(path) != path {
		return fail
	}
	// A cgroup namespace normally exposes its own root at this mount. Require
	// actual v2 controllers; if unavailable, choose the smallest budget.
	if _, err = os.Stat(filepath.Join(root, "cgroup.controllers")); err != nil {
		return fail
	}
	cpu := float64(4)
	for dir := filepath.Join(root, path); ; dir = filepath.Dir(dir) {
		data, e := os.ReadFile(filepath.Join(dir, "memory.max"))
		if e != nil {
			if dir != root || !os.IsNotExist(e) {
				return fail
			}
		} else if strings.TrimSpace(string(data)) != "max" {
			cap, e := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
			if e != nil || cap < 0 {
				return fail
			}
			raw, e := os.ReadFile(filepath.Join(dir, "memory.current"))
			if e != nil {
				return fail
			}
			used, e := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
			if e != nil || used < 0 {
				return fail
			}
			headroom = min(headroom, max(0, cap-used))
		}
		data, e = os.ReadFile(filepath.Join(dir, "cpu.max"))
		if e != nil {
			if dir != root || !os.IsNotExist(e) {
				return fail
			}
		} else {
			fields := strings.Fields(string(data))
			if len(fields) != 2 {
				return fail
			}
			period, e := strconv.ParseInt(fields[1], 10, 64)
			if e != nil || period <= 0 {
				return fail
			}
			if fields[0] != "max" {
				quota, e := strconv.ParseInt(fields[0], 10, 64)
				if e != nil || quota <= 0 {
					return fail
				}
				cpu = min(cpu, float64(quota)/float64(period))
			}
		}
		if dir == root {
			break
		}
	}
	return Sample{headroom, cpu}
}
