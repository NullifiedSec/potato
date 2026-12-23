package potato

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/NullifiedSec/potato/internal/admission"
	"github.com/NullifiedSec/potato/internal/application"
)

const (
	startupTimeout  = 10 * time.Second
	shutdownTimeout = 10 * time.Second
)

// Server owns a bound listener, process hooks and graceful shutdown.
type Server struct {
	app      *App
	http     *http.Server
	mu       sync.Mutex
	listener net.Listener
	life     *application.Lifecycle
	cancel   context.CancelFunc
	once     sync.Once
}

// NewServer freezes the application and prepares a Server. Call ListenAndServe
// or Serve to bind. Handler construction does not start process hooks.
func (a *App) NewServer() (*Server, error) {
	h, err := a.Handler()
	if err != nil {
		return nil, err
	}
	return &Server{
		app: a,
		http: &http.Server{
			Handler:           h,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       15 * time.Second,
			WriteTimeout:      15 * time.Second,
			IdleTimeout:       60 * time.Second,
			MaxHeaderBytes:    32 << 10,
		},
	}, nil
}

// Handler returns the frozen application handler.
func (s *Server) Handler() http.Handler { return s.http.Handler }

// Addr reports the bound listener address after Serve has started.
func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener == nil {
		return nil
	}
	return s.listener.Addr()
}

// ListenAndServe binds Config.Listen, starts hooks, then serves until
// Shutdown or a fatal serve error.
func (s *Server) ListenAndServe() error {
	ln, err := net.Listen("tcp", s.app.cfg.Listen)
	if err != nil {
		return err
	}
	return s.Serve(ln)
}

// Serve starts hooks, then serves on ln until Shutdown.
func (s *Server) Serve(ln net.Listener) error {
	if ln == nil {
		return fmt.Errorf("nil listener")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.listener = ln
	s.cancel = cancel
	s.mu.Unlock()
	startup, stop := context.WithTimeout(ctx, startupTimeout)
	life, err := application.Start(startup, s.app.lifecycleHooks())
	stop()
	if err != nil {
		cancel()
		_ = ln.Close()
		return err
	}
	s.mu.Lock()
	s.life = life
	s.mu.Unlock()
	s.app.logger.Info("listening", "address", ln.Addr().String())
	err = s.http.Serve(limitListener(ln, admission.MaxConnections))
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown drains in-flight requests, then runs hook cleanups in reverse.
func (s *Server) Shutdown(ctx context.Context) error {
	var err error
	s.once.Do(func() {
		s.mu.Lock()
		cancel := s.cancel
		life := s.life
		s.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if s.http != nil {
			if shutErr := s.http.Shutdown(ctx); shutErr != nil {
				_ = s.http.Close()
				err = shutErr
			}
		}
		if life != nil {
			err = errors.Join(err, life.Stop(ctx))
		}
	})
	return err
}

// ListenAndServe is a convenience that constructs a Server, serves until
// ctx is canceled, then shuts down.
func (a *App) ListenAndServe(ctx context.Context) error {
	srv, err := a.NewServer()
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		shutdown, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		return errors.Join(err, srv.Shutdown(shutdown))
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			return err
		}
		err := <-done
		return err
	}
}

type boundedListener struct {
	net.Listener
	gate     *admission.Gate
	once     sync.Once
	closeErr error
}

func limitListener(l net.Listener, n int) *boundedListener {
	return &boundedListener{Listener: l, gate: admission.NewGate(n)}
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
