package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/NullifiedSec/potato/internal/app"
	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/config"
	"github.com/NullifiedSec/potato/internal/site"
)

func main() {
	configPath := flag.String("config", "", "path to server JSON config (default embedded)")
	routes := flag.Bool("routes", false, "print configured route contracts as JSON without opening listener")
	flag.Parse()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := runMode(logger, *configPath, *routes); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger, path string) error { return runMode(logger, path, false) }
func runMode(logger *slog.Logger, path string, routes bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runApplication(ctx, logger, path, routes, app.Definition())
}
func runApplication(ctx context.Context, logger *slog.Logger, path string, routes bool, definition application.Definition) (result error) {
	definition, err := definition.Freeze()
	if err != nil {
		return err
	}
	ctx, cancelRuntime := context.WithCancel(ctx)
	defer cancelRuntime()
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	service, err := site.NewConfiguredApplicationService(logger, cfg, definition)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, service.Close()) }()
	if routes {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(service.RouteContracts())
	}
	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	startup, cancelStartup := context.WithTimeout(ctx, 10*time.Second)
	lifecycle, err := application.Start(startup, definition.Hooks)
	cancelStartup()
	if err != nil {
		return err
	}
	defer func() {
		cancelRuntime()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		result = errors.Join(result, lifecycle.Stop(shutdown))
	}()
	server := &http.Server{
		Handler:           service,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	if cfg.LiveReload {
		defer startReload(ctx, logger, path, service)()
	}
	if cfg.DiagnosticsDir != "" {
		closeDiagnostics, err := startDiagnostics(ctx, cfg.DiagnosticsDir, service)
		if err != nil {
			return err
		}
		defer func() { result = errors.Join(result, closeDiagnostics()) }()
	}
	go service.Metrics.Run(ctx)
	go service.RunResources(ctx, logger)
	done := make(chan error, 1)
	go func() { done <- server.Serve(listenerWithGate(listener, service.Admission.Connections)) }()
	logger.Info("listening", "address", listener.Addr().String())
	select {
	case err := <-done:
		service.StopAccepting()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if drainErr := server.Shutdown(shutdown); drainErr != nil {
			_ = server.Close()
			err = errors.Join(err, drainErr)
			return err
		}
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		service.StopAccepting()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		err := <-done
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
