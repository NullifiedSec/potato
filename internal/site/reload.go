package site

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/NullifiedSec/potato/internal/admission"
	"github.com/NullifiedSec/potato/internal/config"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/hotcache"
	"github.com/NullifiedSec/potato/internal/routing"
)

// A generation owns its immutable bundle, route closures, file descriptor
// and cache. One lease spans the entire accepted request, including writes.
type generation struct {
	serial  uint64
	handler http.Handler
	routes  []routing.Contract
	packed  *content.Packed
	cache   *hotcache.Cache
	refs    int
	retired bool
}

func (g *generation) close() error {
	if g.cache != nil {
		g.cache.Close()
	}
	if g.packed != nil {
		return g.packed.Close()
	}
	return nil
}

type snapshots struct {
	mu                sync.Mutex
	reloadMu          sync.Mutex
	current, retiring *generation
	closed            bool
	cfg               config.Config // serialized by reloadMu; only path and digest may change
	now               func() time.Time
	logger            *slog.Logger
}

func (s *snapshots) acquire() *generation {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	g := s.current
	g.refs++
	return g
}
func (s *snapshots) release(g *generation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g.refs--
	if g.retired && g.refs == 0 {
		if err := g.close(); err != nil {
			s.logger.Error("retired package close failed")
		}
		if s.retiring == g {
			s.retiring = nil
		}
	}
}
func (s *snapshots) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g := s.acquire()
	if g == nil {
		policyError(w, r, "Server unavailable", http.StatusServiceUnavailable)
		return
	}
	defer s.release(g)
	g.handler.ServeHTTP(w, r)
}
func (s *snapshots) adapt(sample admission.Sample) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.current.cache == nil {
		return
	}
	c := s.current.cache
	before := c.Stats()
	c.Adapt(sample)
	after := c.Stats()
	if before.Budget != after.Budget {
		s.logger.Info("packed cache budget changed", "budget_bytes", after.Budget, "charged_bytes", after.Charged, "reserved_bytes", after.Reserved, "hits", after.Hits, "misses", after.Misses, "waits", after.Waits, "evictions", after.Evictions)
	}
}
func (s *snapshots) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	g := s.current
	s.current = nil
	g.retired = true
	if g.cache != nil {
		g.cache.Close()
	}
	if g.refs == 0 {
		return g.close()
	}
	return nil // outstanding requests own final close
}

// Reload is an operator-only action, never a public HTTP endpoint. Resource
// headroom is advisory; the existing package must remain readable while
// the candidate is verified. No concurrent reloads or third live generation.
func (s *Service) Reload(ctx context.Context, cfg config.Config) error {
	return s.reload(ctx, cfg, admission.ResourceSample)
}
func (s *Service) reload(ctx context.Context, cfg config.Config, resources func() admission.Sample) error {
	v := s.versions
	if !v.reloadMu.TryLock() {
		return fmt.Errorf("content reload already running")
	}
	defer v.reloadMu.Unlock()
	if !v.cfg.LiveReload {
		return fmt.Errorf("live content reload is disabled")
	}
	if err := config.ValidatePackage(cfg); err != nil {
		return err
	}
	comparable := cfg
	comparable.ContentPackage = v.cfg.ContentPackage
	comparable.ContentSHA256 = v.cfg.ContentSHA256
	if comparable != v.cfg {
		return fmt.Errorf("reload may change only contentPackage and contentSHA256")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	v.mu.Lock()
	closed, busy := v.closed, v.retiring != nil
	v.mu.Unlock()
	if closed || busy {
		return fmt.Errorf("service closed or prior generation draining")
	}
	if cfg.ContentPackage == v.cfg.ContentPackage && cfg.ContentSHA256 == v.cfg.ContentSHA256 {
		return nil
	}
	// Packed metadata validation temporarily holds both directories and decoder
	// allocations. Refuse under limited/unknown headroom rather than gamble.
	if resources().Headroom < 128*admission.MiB {
		return fmt.Errorf("reload requires at least 128 MiB available headroom; retry or restart offline")
	}
	p, err := content.LoadPacked(cfg.ContentPackage, cfg.ContentSHA256)
	if err != nil {
		return fmt.Errorf("candidate package rejected: %w", err)
	}
	g := &generation{packed: p}
	if cfg.PackedCacheMiB > 0 {
		g.cache = hotcache.New(int64(cfg.PackedCacheMiB) * admission.MiB)
	}
	committed := false
	defer func() {
		if !committed {
			_ = g.close()
		}
	}()
	g.handler, g.routes = s.buildGeneration(v.logger, v.now, cfg.PublicOrigin, p.Bundle, cfg.APIEnabled, nil, p, g.cache)
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if v.closed || v.retiring != nil {
		return errors.New("service closed or prior generation draining")
	}
	old := v.current
	g.serial = old.serial + 1
	// Disable old cache admissions immediately. Existing byte references and
	// already admitted reads remain valid; the new cache starts cold.
	if old.cache != nil {
		old.cache.Close()
	}
	v.current = g
	v.cfg = cfg
	committed = true
	old.retired = true
	if old.refs == 0 {
		if err := old.close(); err != nil {
			v.logger.Error("retired package close failed")
		}
	} else {
		v.retiring = old
	}
	v.logger.Info("content generation activated", "sha256", cfg.ContentSHA256)
	return nil
}
