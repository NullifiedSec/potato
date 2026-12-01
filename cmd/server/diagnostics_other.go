//go:build !linux

package main

import (
	"context"
	"fmt"
	"github.com/NullifiedSec/potato/internal/site"
)

func startDiagnostics(_ context.Context, _ string, _ *site.Service) (func() error, error) {
	return nil, fmt.Errorf("diagnostics requires Linux")
}
