package hotcache

import (
	"bytes"
	"context"
	"io"
	"github.com/NullifiedSec/potato/internal/content"
	"os"
	"path/filepath"
	"testing"
)

// This measures only the immutable representation read path, not HTTP,
// kernel/network throughput, cold disks, or concurrent request contention.
func BenchmarkRepresentation(b *testing.B) {
	data := bytes.Repeat([]byte("potato!"), 1024)
	path := filepath.Join(b.TempDir(), "payload")
	if err := os.WriteFile(path, data, 0600); err != nil {
		b.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		b.Fatal(err)
	}
	defer f.Close()
	key := content.Span{Size: int64(len(data))}
	read := func() io.Reader { return io.NewSectionReader(f, 0, key.Size) }
	c := New(1 << 20)
	c.SetBudget(1 << 20)
	if _, err = c.Get(context.Background(), key, read); err != nil {
		b.Fatal(err)
	}
	b.Run("stream", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var buf [8192]byte
			if _, err := io.ReadFull(read(), buf[:len(data)]); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("cache-hit", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			v, err := c.Get(context.Background(), key, read)
			if err != nil || len(v) != len(data) {
				b.Fatal(err)
			}
		}
	})
}
