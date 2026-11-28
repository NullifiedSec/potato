// Package admission bounds accepted sockets and concurrent application work.
package admission

import "sync"

// Gate never revokes existing leases on a downshift. New work is rejected
// (TryAcquire) or waits in the kernel-backlog accept path (Acquire).
type Gate struct {
	mu          sync.Mutex
	changed     *sync.Cond
	limit, used int
	closed      bool
}

func NewGate(limit int) *Gate {
	if limit < 1 {
		panic("invalid admission limit")
	}
	g := &Gate{limit: limit}
	g.changed = sync.NewCond(&g.mu)
	return g
}
func (g *Gate) TryAcquire() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.used >= g.limit {
		return false
	}
	g.used++
	return true
}
func (g *Gate) Acquire() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for !g.closed && g.used >= g.limit {
		g.changed.Wait()
	}
	if g.closed {
		return false
	}
	g.used++
	return true
}
func (g *Gate) Release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.used == 0 {
		panic("unbalanced admission lease")
	}
	g.used--
	if g.used < g.limit {
		g.changed.Signal()
	}
}
func (g *Gate) SetLimit(limit int) {
	if limit < 1 {
		panic("invalid admission limit")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	old := g.limit
	g.limit = limit
	if limit > old {
		g.changed.Broadcast()
	}
}
func (g *Gate) Close() { g.mu.Lock(); defer g.mu.Unlock(); g.closed = true; g.changed.Broadcast() }

// Snapshot returns a momentary view of the admission gate, including leases
// draining after a downshift.
func (g *Gate) Snapshot() (limit, used int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.limit, g.used
}
