package hotcache

import (
	"bytes"
	"context"
	"io"
	"sync"
	"testing"

	"github.com/NullifiedSec/potato/internal/content"
)

var benchCacheBytes []byte

func cachePayload() []byte {
	// Representative packed HTML fragment: a few KiB, under MaxItemBytes.
	return bytes.Repeat([]byte("potato-hotcache-payload-"), 320) // 7680 bytes
}

func payloadReader(data []byte) func() io.Reader {
	return func() io.Reader { return bytes.NewReader(data) }
}

func warmedCache(b *testing.B, data []byte) (*Cache, content.Span, func() io.Reader) {
	b.Helper()
	c := New(1 << 20)
	c.SetBudget(1 << 20)
	key := content.Span{Offset: 0, Size: int64(len(data))}
	read := payloadReader(data)
	got, err := c.Get(context.Background(), key, read)
	if err != nil || len(got) != len(data) {
		b.Fatalf("warmup: %v len=%d", err, len(got))
	}
	return c, key, read
}

func BenchmarkGetHit(b *testing.B) {
	data := cachePayload()
	c, key, read := warmedCache(b, data)
	defer c.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, err := c.Get(context.Background(), key, read)
		if err != nil || len(v) != len(data) {
			b.Fatal(err, len(v))
		}
		benchCacheBytes = v
	}
}

func BenchmarkGetHitParallel(b *testing.B) {
	data := cachePayload()
	c, key, read := warmedCache(b, data)
	defer c.Close()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			v, err := c.Get(context.Background(), key, read)
			if err != nil || len(v) != len(data) {
				b.Error(err, len(v))
				return
			}
		}
	})
}

func BenchmarkGetMiss(b *testing.B) {
	data := cachePayload()
	c := New(1 << 20)
	// Budget holds a single item so alternating keys force a miss and reload.
	c.SetBudget(int64(len(data)) + overhead)
	defer c.Close()
	keys := [2]content.Span{
		{Offset: 1, Size: int64(len(data))},
		{Offset: 2, Size: int64(len(data))},
	}
	read := payloadReader(data)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, err := c.Get(context.Background(), keys[i%2], read)
		if err != nil || len(v) != len(data) {
			b.Fatal(err, len(v))
		}
		benchCacheBytes = v
	}
}

func BenchmarkGetBypass(b *testing.B) {
	data := cachePayload()
	c := New(1 << 20)
	c.SetBudget(0)
	defer c.Close()
	key := content.Span{Size: int64(len(data))}
	read := payloadReader(data)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, err := c.Get(context.Background(), key, read)
		if err != nil || v != nil {
			b.Fatal(err, v)
		}
		benchCacheBytes = v
	}
}

// BenchmarkGetSingleFlight measures concurrent waiters on one in-flight load.
// Cache construction is excluded from the timer; the timed work is the
// contended Get of a previously unseen key.
func BenchmarkGetSingleFlight(b *testing.B) {
	data := cachePayload()
	key := content.Span{Size: int64(len(data))}
	read := payloadReader(data)
	const workers = 16
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		c := New(1 << 20)
		c.SetBudget(1 << 20)
		b.StartTimer()
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				v, err := c.Get(context.Background(), key, read)
				if err != nil || len(v) != len(data) {
					b.Error(err, len(v))
				}
			}()
		}
		wg.Wait()
		b.StopTimer()
		stats := c.Stats()
		if stats.Misses != 1 || stats.Hits+stats.Waits != uint64(workers-1) {
			b.Fatalf("single-flight stats: %+v", stats)
		}
		c.Close()
		b.StartTimer()
	}
}
