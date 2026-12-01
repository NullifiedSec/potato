package main

import (
	"net"
	"github.com/NullifiedSec/potato/internal/admission"
	"sync"
)

// Bound accepted TCP sockets independently of HTTP handler concurrency.
// At capacity, leave new connections in the kernel backlog instead of
// creating additional Go connection goroutines. Closing wakes blocked Accept.
const maxConnections = admission.MaxConnections

type boundedListener struct {
	net.Listener
	gate     *admission.Gate
	once     sync.Once
	closeErr error
}

func limitListener(l net.Listener, n int) *boundedListener {
	return listenerWithGate(l, admission.NewGate(n))
}
func listenerWithGate(l net.Listener, gate *admission.Gate) *boundedListener {
	return &boundedListener{Listener: l, gate: gate}
}
func (l *boundedListener) Accept() (net.Conn, error) {
	if !l.gate.Acquire() {
		return nil, net.ErrClosed
	}
	c, err := l.Listener.Accept()
	if err != nil {
		l.gate.Release()
		return nil, err
	}
	return &boundedConn{Conn: c, release: l.gate.Release}, nil
}
func (l *boundedListener) Close() error {
	l.once.Do(func() { l.gate.Close(); l.closeErr = l.Listener.Close() })
	return l.closeErr
}

type boundedConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *boundedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}
