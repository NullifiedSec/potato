package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/NullifiedSec/potato/internal/app"
	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/delivery"
)

func fixtureConfig(t *testing.T) (string, string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	path := filepath.Join(t.TempDir(), "config.json")
	if err = os.WriteFile(path, []byte(fmt.Sprintf("{\"listen\":%q}", addr)), 0600); err != nil {
		t.Fatal(err)
	}
	return path, addr
}
func TestApplicationLifecycleServer(t *testing.T) {
	path, addr := fixtureConfig(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	definition := app.Definition()
	entered, allowStart, rendering, allowRender, cleaned := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	var starts atomic.Int32
	definition.Hooks = []application.Hook{{ID: "fixture", Start: func(c context.Context) (application.Cleanup, error) {
		starts.Add(1)
		close(entered)
		select {
		case <-allowStart:
		case <-c.Done():
			return nil, c.Err()
		}
		return func(context.Context) error { close(cleaned); return nil }, nil
	}}}
	definition.Pages = append(definition.Pages, application.Page{ID: "fixture", Pattern: "GET /app/fixture", Mode: application.SSR, Dynamic: func(_ *http.Request, p delivery.Profile, _ time.Time, _ templ.Component) templ.Component {
		return templ.ComponentFunc(func(c context.Context, w io.Writer) error {
			close(rendering)
			select {
			case <-allowRender:
			case <-c.Done():
				return c.Err()
			}
			_, err := io.WriteString(w, "fixture-"+string(p))
			return err
		})
	}})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	done := make(chan error, 1)
	go func() { done <- runApplication(ctx, logger, path, false, definition) }()
	wait := func(c <-chan struct{}) {
		t.Helper()
		select {
		case <-c:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout")
		}
	}
	wait(entered)
	// Listener is bound but HTTP serving cannot begin before hooks succeed.
	early := &http.Client{Timeout: 100 * time.Millisecond}
	if r, err := early.Get("http://" + addr + "/readyz"); err == nil {
		r.Body.Close()
		t.Fatal("served before startup completed")
	}
	close(allowStart)
	client := &http.Client{Timeout: 3 * time.Second}
	for i := 0; ; i++ {
		r, err := client.Get("http://" + addr + "/readyz")
		if err == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				break
			}
		}
		if i == 20 {
			t.Fatal("readiness failed", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	response := make(chan error, 1)
	go func() {
		r, err := client.Get("http://" + addr + "/strict/app/fixture?view=terminal")
		if err != nil {
			response <- err
			return
		}
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		if err == nil && (r.StatusCode != 200 || string(b) != "fixture-terminal" || r.Header.Get("Cache-Control") != "no-store" || r.Header.Get("X-Privacy-Mode") != "strict") {
			err = fmt.Errorf("unexpected response %d %s", r.StatusCode, b)
		}
		response <- err
	}()
	wait(rendering)
	cancel()
	select {
	case <-cleaned:
		t.Fatal("cleanup before active render finished")
	case <-time.After(100 * time.Millisecond):
	}
	close(allowRender)
	if err := <-response; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown timeout")
	}
	wait(cleaned)
	if starts.Load() != 1 {
		t.Fatal("hook restarted")
	}
}
func TestApplicationStartupFailure(t *testing.T) {
	path, addr := fixtureConfig(t)
	d := app.Definition()
	failure := errors.New("fixture failure")
	cleaned := false
	d.Hooks = []application.Hook{
		{ID: "first", Start: func(context.Context) (application.Cleanup, error) {
			return func(context.Context) error { cleaned = true; return nil }, nil
		}},
		{ID: "second", Start: func(context.Context) (application.Cleanup, error) { return nil, failure }},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := runApplication(context.Background(), logger, path, false, d); !errors.Is(err, failure) || !cleaned {
		t.Fatal(err, cleaned)
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal("listener leaked", err)
	}
	defer l.Close()
	if err = runApplication(context.Background(), logger, path, false, d); err == nil || !strings.Contains(err.Error(), "address already in use") {
		t.Fatal(err)
	}
	cleaned = false
	if err = runApplication(context.Background(), logger, path, true, d); err != nil || cleaned {
		t.Fatal("inventory ran hooks", err, cleaned)
	}
}
