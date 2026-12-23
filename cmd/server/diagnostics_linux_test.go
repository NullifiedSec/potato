//go:build linux

package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullifiedSec/potato/internal/app"
	"github.com/NullifiedSec/potato/internal/site"
)

func TestDiagnosticHistory(t *testing.T) {
	h := &diagnosticHistory{}
	for i := 0; i < 75; i++ {
		h.add(diagnosticSample{At: time.Unix(int64(i), 0)})
	}
	rows := h.snapshot()
	if len(rows) != 60 || rows[0].At.Unix() != 15 || rows[59].At.Unix() != 74 {
		t.Fatal("bad retention")
	}
	rows[0].At = time.Time{}
	if h.snapshot()[0].At.Unix() != 15 {
		t.Fatal("mutable history")
	}
}
func TestDiagnosticsSocket(t *testing.T) {
	s := site.NewService(slog.New(slog.NewTextHandler(io.Discard, nil)), app.Definition())
	defer s.Close()
	dir := filepath.Join(t.TempDir(), "diag")
	stop, err := startDiagnostics(context.Background(), dir, s)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if stop != nil {
			if err := stop(); err != nil {
				t.Error(err)
			}
		}
	}()
	if _, err := startDiagnostics(context.Background(), dir, s); err == nil {
		t.Fatal("reused existing directory")
	}
	for path, mode := range map[string]os.FileMode{dir: 0700, filepath.Join(dir, "diagnostics.sock"): 0600} {
		info, err := os.Lstat(path)
		if err != nil || info.Mode().Perm() != mode {
			t.Fatal(path, err)
		}
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(dir, "diagnostics.sock"))
	}}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	get := func(method, path string, want int) []byte {
		t.Helper()
		req, err := http.NewRequest(method, "http://diagnostics"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		r, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		body, err := io.ReadAll(r.Body)
		if err != nil || r.StatusCode != want || r.Header.Get("Cache-Control") != "no-store" {
			t.Fatal(path, r.StatusCode, err)
		}
		return body
	}
	var row diagnosticSample
	if err := json.Unmarshal(get("GET", "/metrics", 200), &row); err != nil || row.Runtime.Generation != 1 || !row.Runtime.Ready || row.Runtime.PackedCache != nil {
		t.Fatal(row, err)
	}
	var rows []diagnosticSample
	if err := json.Unmarshal(get("GET", "/history", 200), &rows); err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}

	get("GET", "/profile/cpu?seconds=99", 400)
	get("GET", "/debug/pprof/", 404)
	get("POST", "/profile/heap", 400)
	if err = stop(); err != nil {
		t.Fatal(err)
	}
	stop = nil
	if _, err = os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatal("diagnostics directory retained")
	}
}
func TestBoundedProfile(t *testing.T) {
	var b boundedProfile
	if _, err := b.Write(make([]byte, profileCap)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Write([]byte{1}); err == nil || !b.overflow || b.Len() != profileCap {
		t.Fatal("profile limit")
	}
}
