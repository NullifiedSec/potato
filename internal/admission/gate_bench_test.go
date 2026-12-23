package admission

import (
	"sync/atomic"
	"testing"
)

var benchGateOK bool

func BenchmarkGateTryAcquire(b *testing.B) {
	g := NewGate(MaxRequests)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !g.TryAcquire() {
			b.Fatal("acquire")
		}
		g.Release()
		benchGateOK = true
	}
}

func BenchmarkGateTryAcquireParallel(b *testing.B) {
	g := NewGate(MaxRequests)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if !g.TryAcquire() {
				b.Error("unexpected rejection under default limit")
				return
			}
			g.Release()
		}
	})
}

func BenchmarkGateTryAcquireSaturated(b *testing.B) {
	g := NewGate(1)
	if !g.TryAcquire() {
		b.Fatal("hold")
	}
	defer g.Release()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchGateOK = g.TryAcquire()
		if benchGateOK {
			g.Release()
			b.Fatal("saturated gate admitted work")
		}
	}
}

func BenchmarkGateTryAcquireSaturatedParallel(b *testing.B) {
	const limit = 8
	g := NewGate(limit)
	held := 0
	for held < limit {
		if !g.TryAcquire() {
			b.Fatal("hold")
		}
		held++
	}
	defer func() {
		for i := 0; i < held; i++ {
			g.Release()
		}
	}()
	var rejected atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if g.TryAcquire() {
				g.Release()
				b.Error("saturated gate admitted work")
				return
			}
			rejected.Add(1)
		}
	})
	if rejected.Load() == 0 {
		b.Fatal("no rejections recorded")
	}
}

func BenchmarkGateAcquireReleaseParallel(b *testing.B) {
	g := NewGate(MaxRequests)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if !g.Acquire() {
				b.Error("closed")
				return
			}
			g.Release()
		}
	})
}

func BenchmarkGateContendedHandoff(b *testing.B) {
	g := NewGate(1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		done := make(chan struct{}, 2)
		for w := 0; w < 2; w++ {
			go func() {
				if !g.Acquire() {
					b.Error("closed")
					done <- struct{}{}
					return
				}
				g.Release()
				done <- struct{}{}
			}()
		}
		<-done
		<-done
	}
}
