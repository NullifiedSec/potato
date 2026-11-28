package main

import (
	"strings"
	"testing"
)

func TestHistogram(t *testing.T) {
	var h [bins]uint64
	h[0] = 50
	h[19] = 45
	h[199] = 4
	h[bins-1] = 1
	for _, tc := range []struct {
		p    uint64
		want float64
	}{{50, .05}, {95, 1}, {99, 10}, {100, 1000.05}} {
		if got := percentile(&h, 100, tc.p); got != tc.want {
			t.Fatalf("p%d: got %v want %v", tc.p, got, tc.want)
		}
	}
	if percentile(&h, 0, 95) != 0 {
		t.Fatal("empty histogram")
	}
}

func TestWorkloads(t *testing.T) {
	if len(routes("mixed")) != 7 {
		t.Fatal("mixed workload changed")
	}
	seen := map[string]bool{}
	for _, r := range routes("articles") {
		if !strings.HasPrefix(r.path, "/strict/") || r.marker == "" || seen[r.path] {
			t.Fatalf("invalid route %+v", r)
		}
		seen[r.path] = true
	}
	if len(seen) != 1002 {
		t.Fatal("article working set changed", len(seen))
	}
}
