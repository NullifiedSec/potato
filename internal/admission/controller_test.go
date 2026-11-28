package admission

import (
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

func TestTargets(t *testing.T) {
	for _, tc := range []struct {
		s    Sample
		want Limits
	}{
		{Sample{-1, 4}, Limits{1, 8}},
		{Sample{8 * MiB, 4}, Limits{1, 8}},
		{Sample{24 * MiB, 4}, Limits{4, 8}},
		{Sample{48 * MiB, .25}, Limits{8, 16}},
		{Sample{96 * MiB, 1}, Limits{16, 32}},
		{Sample{200 * MiB, 4}, Limits{32, 64}},
		{Sample{512 * MiB, 4}, Limits{64, 128}},
		{Sample{512 * MiB, .1}, Limits{8, 16}},
		{Sample{512 * MiB, 0}, Limits{1, 8}},
	} {
		if got := Target(tc.s); got != tc.want {
			t.Fatalf("%+v: got %+v want %+v", tc.s, got, tc.want)
		}
	}
}
func TestRecovery(t *testing.T) {
	c := New(false, true)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	high := Sample{512 * MiB, 4}
	low := Sample{8 * MiB, 4}
	for i := 0; i < 2; i++ {
		c.update(high, logger)
	}
	if c.current.Requests != 1 {
		t.Fatal("premature recovery")
	}
	c.update(low, logger)
	c.update(high, logger)
	c.update(high, logger)
	if c.current.Requests != 1 {
		t.Fatal("unstable recovery")
	}
	c.update(high, logger)
	if c.current != (Limits{64, 128}) {
		t.Fatal("no recovery")
	}
	for i := 0; i < 5; i++ {
		if !c.Requests.TryAcquire() {
			t.Fatal("turbo denied")
		}
	}
	c.update(low, logger)
	if c.current != (Limits{1, 8}) || c.Requests.TryAcquire() {
		t.Fatal("did not downshift immediately")
	}
	if !c.Probes.TryAcquire() {
		t.Fatal("probe blocked")
	}
	c.Probes.Release()
	for i := 0; i < 5; i++ {
		c.Requests.Release()
	}
	if !c.Requests.TryAcquire() || c.Requests.TryAcquire() {
		t.Fatal("survival limit wrong")
	}
	c.Requests.Release()
}
func TestGateConcurrent(t *testing.T) {
	g := NewGate(8)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Go(func() {
			for j := 0; j < 1000; j++ {
				if g.TryAcquire() {
					g.Release()
				}
			}
		})
	}
	for i := 0; i < 100; i++ {
		g.SetLimit(1)
		g.SetLimit(8)
	}
	wg.Wait()
	for i := 0; i < 8; i++ {
		if !g.TryAcquire() {
			t.Fatal("lease leak")
		}
	}
	if g.TryAcquire() {
		t.Fatal("oversubscribed")
	}
	g.SetLimit(1)
	result := make(chan bool, 1)
	go func() { result <- g.Acquire() }()
	for i := 0; i < 7; i++ {
		g.Release()
	}
	select {
	case <-result:
		t.Fatal("downshift admitted work")
	case <-time.After(20 * time.Millisecond):
	}
	g.SetLimit(2)
	select {
	case ok := <-result:
		if !ok {
			t.Fatal("closed")
		}
	case <-time.After(time.Second):
		t.Fatal("upgrade did not wake accept")
	}
	g.Release()
	g.Release()
	g.SetLimit(1)
	if !g.Acquire() {
		t.Fatal("unexpected close")
	}
	go func() { result <- g.Acquire() }()
	g.Close()
	select {
	case ok := <-result:
		if ok {
			t.Fatal("accepted after close")
		}
	case <-time.After(time.Second):
		t.Fatal("close blocked")
	}
	g.Release()
}
