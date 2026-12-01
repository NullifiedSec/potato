//go:build !linux

package main

import (
	"context"
	"log/slog"
	"github.com/NullifiedSec/potato/internal/site"
)

// Configuration rejects liveReload on unsupported systems.
func startReload(context.Context, *slog.Logger, string, *site.Service) func() { return func() {} }
