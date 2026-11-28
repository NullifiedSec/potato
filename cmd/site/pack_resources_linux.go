//go:build linux

package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Read effective headroom, including visible cgroup v2 ancestor limits.
// Unknown/malformed data falls back to one worker. This is not a reservation
// or a hard memory guarantee; competing processes can change the budget.
func memoryHeadroom() int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return -1
	}
	defer f.Close()
	available := int64(-1)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 3 && fields[0] == "MemAvailable:" && fields[2] == "kB" {
			v, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil || v < 0 || v > 1<<50 {
				return -1
			}
			available = v * 1024
			break
		}
	}
	if available < 0 {
		return -1
	}
	cg, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return -1
	}
	const root = "/sys/fs/cgroup"
	path := ""
	for _, line := range strings.Split(string(cg), "\n") {
		if strings.HasPrefix(line, "0::") {
			path = strings.TrimPrefix(line, "0::")
			break
		}
	}
	if path == "" || !strings.HasPrefix(path, "/") || filepath.Clean(path) != path {
		return -1
	}
	// On an ordinary v2 mount, this resolves the process's visible cgroup.
	dir := filepath.Join(root, path)
	for {
		limit, err := os.ReadFile(filepath.Join(dir, "memory.max"))
		if err != nil {
			if dir == root && os.IsNotExist(err) {
				break
			}
			return -1
		}
		s := strings.TrimSpace(string(limit))
		if s != "max" {
			cap, err := strconv.ParseInt(s, 10, 64)
			if err != nil || cap < 0 {
				return -1
			}
			data, err := os.ReadFile(filepath.Join(dir, "memory.current"))
			if err != nil {
				return -1
			}
			used, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
			if err != nil || used < 0 {
				return -1
			}
			available = min(available, max(0, cap-used))
		}
		if dir == root {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return -1
		}
		dir = parent
	}
	return available
}
