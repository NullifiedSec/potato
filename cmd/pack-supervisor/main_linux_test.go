//go:build linux

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, body string) options {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(dir, "worker")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return options{tool: tool, root: root, output: filepath.Join(dir, "out.pack"), checkpoints: filepath.Join(dir, "cp"), workers: 4, step: 16, retries: 1}
}
func TestNonRetryable(t *testing.T) {
	o := fixture(t, "exit 1")
	var stdout, stderr bytes.Buffer
	if err := run(context.Background(), o, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "not retryable") {
		t.Fatal(err)
	}
	if strings.Count(stdout.String(), "Supervisor cycle=") != 1 {
		t.Fatal(stdout.String())
	}
}
func TestInterruptedRetryExhausted(t *testing.T) {
	o := fixture(t, "kill -KILL $$")
	o.retries = 0
	var stdout, stderr bytes.Buffer
	if err := run(context.Background(), o, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "retry budget exhausted") {
		t.Fatal(err)
	}
	if strings.Count(stdout.String(), "Supervisor cycle=") != 1 {
		t.Fatal(stdout.String())
	}
}
func TestCancelAndNoOverwrite(t *testing.T) {
	o := fixture(t, "sleep 30")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	var stdout, stderr bytes.Buffer
	if err := run(ctx, o, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "deadline exceeded") {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.output, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), o, &stdout, &stderr); err == nil {
		t.Fatal("existing output accepted")
	}
	got, err := os.ReadFile(o.output)
	if err != nil || string(got) != "keep" {
		t.Fatal(got, err)
	}
}
func TestNoLockInsideSource(t *testing.T) {
	o := fixture(t, "exit 1")
	o.output = filepath.Join(o.root, "out.pack")
	if err := run(context.Background(), o, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("unsafe output allowed")
	}
	files, err := os.ReadDir(o.root)
	if err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}
