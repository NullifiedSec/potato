package hotcache

import (
	"bytes"
	"context"
	"errors"
	"io"
	"github.com/NullifiedSec/potato/internal/admission"
	"github.com/NullifiedSec/potato/internal/content"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheLRU(t *testing.T) {
	c := New(4096)
	c.SetBudget(3 * (overhead + 4))
	read := func() io.Reader { return bytes.NewReader([]byte("test")) }
	get := func(i int64) {
		t.Helper()
		b, err := c.Get(context.Background(), content.Span{Offset: i, Size: 4}, read)
		if err != nil || string(b) != "test" {
			t.Fatal(b, err)
		}
	}
	get(1)
	get(2)
	get(3)
	get(1)
	get(4)
	s := c.Stats()
	if s.Entries != 3 || s.Charged != 3*(overhead+4) || s.Evictions != 1 || s.Hits != 1 {
		t.Fatal(s)
	}
	get(2)
	if c.Stats().Misses != 5 {
		t.Fatal("wrong eviction")
	}
	c.SetBudget(0)
	if s = c.Stats(); s.Entries != 0 || s.Charged != 0 {
		t.Fatal(s)
	}
	b, err := c.Get(context.Background(), content.Span{Size: 4}, func() io.Reader { t.Fatal("bypass read"); return nil })
	if b != nil || err != nil {
		t.Fatal(b, err)
	}
}
func TestFlightAndDownshift(t *testing.T) {
	c := New(MaxBudget)
	c.SetBudget(overhead + 4)
	span := content.Span{Offset: 1, Size: 4}
	entered, release := make(chan struct{}), make(chan struct{})
	var count atomic.Int32
	read := func() io.Reader {
		if count.Add(1) == 1 {
			close(entered)
			<-release
		}
		return bytes.NewReader([]byte("test"))
	}
	var wg sync.WaitGroup
	fetch := func() {
		defer wg.Done()
		b, err := c.Get(context.Background(), span, read)
		if err != nil || string(b) != "test" {
			t.Error(b, err)
		}
	}
	wg.Add(1)
	go fetch()
	<-entered
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go fetch()
	}
	deadline := time.Now().Add(time.Second)
	for c.Stats().Waits != 8 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if c.Stats().Waits != 8 {
		t.Error("followers not joined")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := c.Get(ctx, span, read); done <- err }()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if s := c.Stats(); s.Reserved != overhead+4 {
		t.Error(s)
	}
	c.SetBudget(0)
	close(release)
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal("duplicate reads", count.Load())
	}
	if s := c.Stats(); s.Reserved != 0 || s.Entries != 0 {
		t.Fatal(s)
	}
}
func TestErrorsAndBounds(t *testing.T) {
	c := New(MaxBudget)
	c.Adapt(admission.Sample{Headroom: 512 * admission.MiB, CPUs: 4})
	if c.Stats().Budget != 56*admission.MiB {
		t.Fatal(c.Stats())
	}
	span := content.Span{Size: 4}
	b, err := c.Get(context.Background(), span, func() io.Reader { return bytes.NewReader([]byte("x")) })
	if b != nil || err == nil || c.Stats().Reserved != 0 || c.Stats().Entries != 0 {
		t.Fatal(b, err, c.Stats())
	}
	for i := 0; i < MaxEntries+2; i++ {
		_, err = c.Get(context.Background(), content.Span{Offset: int64(i), Size: 1}, func() io.Reader { return bytes.NewReader([]byte("a")) })
		if err != nil {
			t.Fatal(err)
		}
	}
	if c.Stats().Entries != MaxEntries {
		t.Fatal(c.Stats())
	}
	c.Adapt(admission.Sample{Headroom: 16 * admission.MiB, CPUs: 1})
	if c.Stats().Budget != 0 || c.Stats().Entries != 0 {
		t.Fatal(c.Stats())
	}
	c.Close()
	c.SetBudget(MaxBudget)
	if c.Stats().Budget != 0 {
		t.Fatal("reopened")
	}
}
