//go:build !linux

package main

import (
	"fmt"
	"github.com/NullifiedSec/potato/internal/content"
	"os"
	"strings"
)

func startsOutside(rel string) bool { return strings.HasPrefix(rel, ".."+string(os.PathSeparator)) }
func lockCheckpoints(string) (*os.File, error) {
	return nil, fmt.Errorf("resumable packing currently requires Linux")
}
func loadOrCompileCheckpoint(string, string, string, string, string, string) (*content.Bundle, bool, error) {
	return nil, false, fmt.Errorf("unsupported")
}
