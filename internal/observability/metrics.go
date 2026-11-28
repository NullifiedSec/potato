// Package observability collects bounded, process-local aggregate statistics.
// It never retains request URLs, headers, identities, or per-request records.
package observability

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

const Interval = time.Minute
const MinPublicSamples = 20

var bounds = [...]time.Duration{
	100 * time.Microsecond, 250 * time.Microsecond, 500 * time.Microsecond,
	time.Millisecond, 2 * time.Millisecond, 5 * time.Millisecond, 10 * time.Millisecond,
	25 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 250 * time.Millisecond, time.Second,
}

type window struct {
	count, failures, notModified uint64
	buckets                      [len(bounds) + 1]uint64
}

// Snapshot contains only deliberately public aggregates. Heap and RSS are
// different measurements; neither represents total host/container memory.
type Snapshot struct {
	Updated          time.Time
	Uptime           string
	Heap             string
	RSS              string
	CPU              string
	Artifact         string
	Window           string
	Samples          uint64
	Failures         uint64
	NotModified      uint64
	P95              string
	TrafficAvailable bool
}

type Collector struct {
	mu            sync.Mutex
	started, last time.Time
	current       window
	previousCPU   time.Duration
	cpuAvailable  bool
	artifact      string
	published     atomic.Pointer[Snapshot]
}

func New(now time.Time) *Collector {
	c := &Collector{started: now, last: now, artifact: "Unavailable"}
	if exe, err := os.Executable(); err == nil {
		if info, err := os.Stat(exe); err == nil {
			c.artifact = mib(uint64(info.Size()))
		}
	}
	c.previousCPU, c.cpuAvailable = processCPU()
	c.Sample(now)
	return c
}

func (c *Collector) Observe(status int, elapsed time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.current.count++
	if status >= 500 {
		c.current.failures++
	}
	if status == 304 {
		c.current.notModified++
	}
	i := 0
	for i < len(bounds) && elapsed > bounds[i] {
		i++
	}
	c.current.buckets[i]++
}

// Sample is called once at startup and then on a fixed timer, never on demand
// from a status request. Only a completed interval's aggregate is published.
func (c *Collector) Sample(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	duration := now.Sub(c.last)
	w := c.current
	c.current = window{}
	c.last = now
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	s := Snapshot{Updated: now.UTC(), Uptime: now.Sub(c.started).Truncate(time.Second).String(),
		Heap: mib(mem.HeapAlloc), RSS: "Unavailable", CPU: "Unavailable", Artifact: c.artifact,
		Window: duration.Truncate(time.Second).String()}
	if rss, ok := processRSS(); ok {
		s.RSS = mib(rss)
	}
	cpu, ok := processCPU()
	if ok && c.cpuAvailable && duration > 0 && cpu >= c.previousCPU {
		s.CPU = fmt.Sprintf("%.1f%% of one logical CPU", 100*float64(cpu-c.previousCPU)/float64(duration))
	}
	c.previousCPU, c.cpuAvailable = cpu, ok
	if duration >= Interval && w.count >= MinPublicSamples {
		s.TrafficAvailable = true
		s.Samples = w.count
		s.Failures = w.failures
		s.NotModified = w.notModified
		s.P95 = percentile95(w)
	}
	c.published.Store(&s)
}

func (c *Collector) Snapshot() Snapshot { return *c.published.Load() }

func (c *Collector) Run(ctx context.Context) {
	t := time.NewTicker(Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			c.Sample(now)
		}
	}
}

func percentile95(w window) string {
	if w.count == 0 {
		return "Unavailable"
	}
	rank := w.count - w.count/20 // ceil(0.95*n), without multiplication overflow
	var sum uint64
	for i, n := range w.buckets {
		sum += n
		if sum >= rank {
			if i == len(bounds) {
				return "> 1s"
			}
			return "≤ " + bounds[i].String()
		}
	}
	return "Unavailable"
}

func mib(n uint64) string { return fmt.Sprintf("%.2f MiB", float64(n)/(1024*1024)) }
