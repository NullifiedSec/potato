//go:build linux

package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/NullifiedSec/potato/internal/config"
	"github.com/NullifiedSec/potato/internal/site"
)

// Only the operator with OS signal/file permissions can request activation.
// One buffered signal coalesces bursts; reloads are serialized.
func startReload(ctx context.Context, logger *slog.Logger, path string, service *site.Service) func() {
	ctx, cancel := context.WithCancel(ctx)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-signals:
				if ctx.Err() != nil {
					return
				}
				cfg, err := config.Load(path)
				if err == nil {
					err = service.Reload(ctx, cfg)
				}
				if err != nil {
					logger.Warn("content reload rejected", "error", err)
				}
			}
		}
	}()
	return func() { signal.Stop(signals); cancel(); <-done }
}
