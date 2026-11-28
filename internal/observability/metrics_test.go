package observability

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestSnapshotPublication(t *testing.T) {
	start := time.Now()
	c := New(start)
	if c.Snapshot().TrafficAvailable {
		t.Fatal("startup exposed traffic")
	}
	for i := 0; i < MinPublicSamples-1; i++ {
		c.Observe(200, time.Millisecond)
	}
	if c.Snapshot().TrafficAvailable {
		t.Fatal("snapshot changed on demand")
	}
	c.Sample(start.Add(Interval))
	if s := c.Snapshot(); s.TrafficAvailable || s.Samples != 0 || s.P95 != "" {
		t.Fatal("low-volume traffic exposed")
	}
	for i := 0; i < 18; i++ {
		c.Observe(200, 100*time.Microsecond)
	}
	c.Observe(304, 2*time.Millisecond)
	c.Observe(503, 2*time.Second)
	if c.Snapshot().TrafficAvailable {
		t.Fatal("current window exposed early")
	}
	c.Sample(start.Add(2 * Interval))
	s := c.Snapshot()
	if !s.TrafficAvailable || s.Samples != 20 || s.Failures != 1 || s.NotModified != 1 || s.P95 != "≤ 2ms" || s.Window != "1m0s" {
		t.Fatalf("unexpected snapshot: %+v", s)
	}
	c.Sample(start.Add(3 * Interval))
	if c.Snapshot().TrafficAvailable {
		t.Fatal("stale traffic retained")
	}
}
func TestConcurrentObservation(t *testing.T) {
	now := time.Now()
	c := New(now)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				c.Observe(200, time.Millisecond)
				_ = c.Snapshot()
			}
		}()
	}
	wg.Wait()
	c.Sample(now.Add(Interval))
	if c.Snapshot().Samples != 800 {
		t.Fatal("lost observations")
	}
}
func TestOverflowBucket(t *testing.T) {
	now := time.Now()
	c := New(now)
	for i := 0; i < 20; i++ {
		c.Observe(200, 2*time.Second)
	}
	c.Sample(now.Add(Interval))
	if c.Snapshot().P95 != "> 1s" {
		t.Fatal("overflow bucket misrepresented")
	}
}
func TestSamplingCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() { New(time.Now()).Run(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("sampler failed to stop")
	}
}
