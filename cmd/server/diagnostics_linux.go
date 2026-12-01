//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/pprof"
	"sync"
	"time"

	"github.com/NullifiedSec/potato/internal/admission"
	"github.com/NullifiedSec/potato/internal/observability"
	"github.com/NullifiedSec/potato/internal/site"
)

const historyCapacity = 60
const profileCap = 4 << 20
const profileDuration = 2 * time.Second

type diagnosticSample struct {
	At      time.Time              `json:"at"`
	Traffic observability.Snapshot `json:"traffic"`
	Runtime site.DiagnosticStats   `json:"runtime"`
}
type diagnosticHistory struct {
	mu          sync.Mutex
	rows        [historyCapacity]diagnosticSample
	next, count int
}

func (h *diagnosticHistory) add(s diagnosticSample) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.rows[h.next] = s
	h.next = (h.next + 1) % historyCapacity
	h.count = min(h.count+1, historyCapacity)
}
func (h *diagnosticHistory) snapshot() []diagnosticSample {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]diagnosticSample, 0, h.count)
	for i := 0; i < h.count; i++ {
		out = append(out, h.rows[(h.next-h.count+historyCapacity+i)%historyCapacity])
	}
	return out
}

type boundedProfile struct {
	bytes.Buffer
	overflow bool
}

func (b *boundedProfile) Write(p []byte) (int, error) {
	if len(p) > profileCap-b.Len() {
		b.overflow = true
		return 0, fmt.Errorf("profile exceeds limit")
	}
	return b.Buffer.Write(p)
}
func diagnosticHandler(ctx context.Context, s *site.Service, h *diagnosticHistory) http.Handler {
	busy := make(chan struct{}, 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Robots-Tag", "noindex")
		if len(r.RequestURI) > 1024 || r.Method != "GET" || r.ContentLength != 0 || len(r.TransferEncoding) != 0 || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery || r.RequestURI != r.URL.Path {
			http.Error(w, "Invalid diagnostic request", 400)
			return
		}
		// Unix permissions are the authorization boundary. Never register this
		// handler with the public server or the default HTTP mux.
		switch r.URL.Path {
		case "/metrics":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(diagnosticSample{time.Now().UTC(), s.Metrics.Snapshot(), s.DiagnosticStats()})
		case "/history":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(h.snapshot())
		case "/profile/heap", "/profile/cpu":
			select {
			case busy <- struct{}{}:
			default:
				http.Error(w, "Profile busy", 503)
				return
			}
			defer func() { <-busy }()
			if admission.ResourceSample().Headroom < 128*admission.MiB {
				http.Error(w, "Insufficient profiling headroom", 503)
				return
			}
			var body boundedProfile
			var err error
			if r.URL.Path == "/profile/heap" {
				err = pprof.Lookup("heap").WriteTo(&body, 0)
			} else {
				if err = pprof.StartCPUProfile(&body); err == nil {
					timer := time.NewTimer(profileDuration)
					select {
					case <-timer.C:
					case <-ctx.Done():
					case <-r.Context().Done():
					}
					timer.Stop()
					pprof.StopCPUProfile()
				}
			}
			if err != nil || body.overflow {
				http.Error(w, "Profile unavailable", 503)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(body.Bytes())
		default:
			http.NotFound(w, r)
		}
	})
}

// startDiagnostics creates a new private directory, never reuses or removes
// an existing socket, and exposes no TCP listener. Parent must be trusted.
func startDiagnostics(ctx context.Context, dir string, s *site.Service) (func() error, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return nil, fmt.Errorf("diagnosticsDir must be a clean absolute path")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "diagnostics.sock")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		_ = os.Remove(dir)
		return nil, err
	}
	if err = os.Chmod(path, 0600); err != nil {
		l.Close()
		_ = os.Remove(dir)
		return nil, err
	}
	child, cancel := context.WithCancel(ctx)
	h := &diagnosticHistory{}
	sample := func() { h.add(diagnosticSample{time.Now().UTC(), s.Metrics.Snapshot(), s.DiagnosticStats()}) }
	sample()
	sampled := make(chan struct{})
	go func() {
		defer close(sampled)
		t := time.NewTicker(observability.Interval)
		defer t.Stop()
		for {
			select {
			case <-child.Done():
				return
			case <-t.C:
				sample()
			}
		}
	}()
	srv := &http.Server{Handler: diagnosticHandler(child, s, h), ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 8 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(limitListener(l, 4)) }()
	return func() error {
		cancel()
		shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		err := srv.Shutdown(shutdown)
		if err != nil {
			_ = srv.Close()
		}
		serveErr := <-done
		if errors.Is(serveErr, http.ErrServerClosed) {
			serveErr = nil
		}
		<-sampled
		return errors.Join(err, serveErr, os.Remove(dir))
	}, nil
}
