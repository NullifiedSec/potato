// Package hotcache retains only immutable, already-authorized artifact bytes.
// The owner binds one cache to one verified package; no request identifiers.
package hotcache

import (
	"container/list"
	"context"
	"io"
	"sync"

	"github.com/NullifiedSec/potato/internal/content"
)

const MaxItemBytes = 64 << 10
const MaxEntries = 4096
const MaxBudget int64 = 64 << 20

// Charge a conservative fixed bookkeeping allowance per entry. This is a
// logical budget, not a Go heap/RSS measurement.
const overhead int64 = 256

type Stats struct {
	Budget, Charged, Reserved                int64
	Entries                                  int
	Hits, Misses, Waits, Bypasses, Evictions uint64
}
type entry struct {
	key  content.Span
	data []byte
}
type flight struct {
	done   chan struct{}
	data   []byte
	err    error
	charge int64
}
type Cache struct {
	mu                                       sync.Mutex
	max, budget, charged, reserved           int64
	items                                    map[content.Span]*list.Element
	order                                    list.List
	pending                                  map[content.Span]*flight
	hits, misses, waits, bypasses, evictions uint64
	closed                                   bool
}

func New(maximum int64) *Cache {
	if maximum < 1 || maximum > MaxBudget {
		panic("invalid hot cache ceiling")
	}
	return &Cache{max: maximum}
}
func (c *Cache) Stats() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Stats{c.budget, c.charged, c.reserved, len(c.items), c.hits, c.misses, c.waits, c.bypasses, c.evictions}
}
func (c *Cache) evict() {
	e := c.order.Back()
	if e == nil {
		return
	}
	item := e.Value.(entry)
	delete(c.items, item.key)
	c.order.Remove(e)
	c.charged -= int64(len(item.data)) + overhead
	c.evictions++
}
func (c *Cache) trim() {
	for c.order.Len() > 0 && c.charged+c.reserved > c.budget {
		c.evict()
	}
	if c.budget == 0 {
		c.items = nil
	}
}
func (c *Cache) SetBudget(n int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.budget = min(c.max, max(0, n))
	c.trim()
}
func (c *Cache) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.budget = 0
	c.trim()
}

// Get returns (nil,nil) for streaming bypass. Returned bytes are read-only.
// One flight per span; reserve its full charge before allocation. Followers
// can cancel independently. A downshift evicts retained data immediately;
// already admitted loads and response references drain normally.
func (c *Cache) Get(ctx context.Context, key content.Span, read func() io.Reader) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	charge := key.Size + overhead
	if c.closed || key.Size <= 0 || key.Size > MaxItemBytes || charge > c.budget {
		c.bypasses++
		c.mu.Unlock()
		return nil, nil
	}
	if e := c.items[key]; e != nil {
		c.order.MoveToFront(e)
		c.hits++
		data := e.Value.(entry).data
		c.mu.Unlock()
		return data, nil
	}
	if f := c.pending[key]; f != nil {
		c.waits++
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-f.done:
			return f.data, f.err
		}
	}
	c.misses++
	for c.order.Len() > 0 && (c.charged+c.reserved+charge > c.budget || len(c.items)+len(c.pending) >= MaxEntries) {
		c.evict()
	}
	if c.charged+c.reserved+charge > c.budget || len(c.items)+len(c.pending) >= MaxEntries {
		c.bypasses++
		c.mu.Unlock()
		return nil, nil
	}
	if c.pending == nil {
		c.pending = make(map[content.Span]*flight)
	}
	f := &flight{done: make(chan struct{}), charge: charge}
	c.pending[key] = f
	c.reserved += charge
	c.mu.Unlock()
	data := make([]byte, int(key.Size))
	_, err := io.ReadFull(read(), data)
	if err != nil {
		data = nil
	}
	c.mu.Lock()
	delete(c.pending, key)
	c.reserved -= f.charge
	if err == nil && !c.closed && c.charged+c.reserved+charge <= c.budget {
		if c.items == nil {
			c.items = make(map[content.Span]*list.Element)
		}
		c.items[key] = c.order.PushFront(entry{key, data})
		c.charged += charge
	}
	f.data, f.err = data, err
	close(f.done)
	if len(c.pending) == 0 {
		c.pending = nil
	}
	c.mu.Unlock()
	return data, err
}
