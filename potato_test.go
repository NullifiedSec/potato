package potato

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NullifiedSec/potato/delivery"
	"github.com/NullifiedSec/potato/privacy"
	"github.com/a-h/templ"
)

func testApp(t *testing.T) *App {
	t.Helper()
	app, err := New(Config{Listen: "127.0.0.1:0", MaxBodyBytes: 32})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	return app
}

func helloPage(r *http.Request, _ delivery.Profile) templ.Component {
	name := r.PathValue("name")
	if name == "" {
		name = "potato"
	}
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, "<!DOCTYPE html><html><body><p>hello "+templ.EscapeString(name)+"</p></body></html>")
		return err
	})
}

func TestPublicHandlerPageAndMutation(t *testing.T) {
	app := testApp(t)
	if err := app.Page(Page{ID: "hello", Pattern: "/hello/{name}", Render: helloPage}); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(Route{ID: "echo", Method: http.MethodPost, Pattern: "/echo/{id}", Handler: func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(r.PathValue("id") + ":" + string(body) + ":" + string(privacy.FromContext(r.Context()))))
	}}); err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}

	get := httptest.NewRecorder()
	h.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/hello/world", nil))
	if get.Code != 200 || !strings.Contains(get.Body.String(), "hello world") || get.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("page: %d %s", get.Code, get.Body.String())
	}

	head := httptest.NewRecorder()
	h.ServeHTTP(head, httptest.NewRequest(http.MethodHead, "/hello/world", nil))
	if head.Code != 200 || head.Body.Len() != 0 {
		t.Fatal("HEAD page")
	}

	strict := httptest.NewRecorder()
	h.ServeHTTP(strict, httptest.NewRequest(http.MethodGet, "/strict/hello/world", nil))
	if strict.Code != 200 || strict.Header().Get("X-Privacy-Mode") != "strict" {
		t.Fatal("strict page")
	}

	post := httptest.NewRequest(http.MethodPost, "/echo/item", strings.NewReader("ok"))
	post.Header.Set("Origin", "http://example.com")
	posted := httptest.NewRecorder()
	h.ServeHTTP(posted, post)
	if posted.Code != 200 || posted.Body.String() != "item:ok:standard" {
		t.Fatalf("post: %d %s", posted.Code, posted.Body.String())
	}

	csrf := httptest.NewRequest(http.MethodPost, "/echo/item", strings.NewReader("ok"))
	csrf.Header.Set("Origin", "https://evil.example")
	denied := httptest.NewRecorder()
	h.ServeHTTP(denied, csrf)
	if denied.Code != http.StatusForbidden {
		t.Fatal("csrf")
	}

	large := httptest.NewRequest(http.MethodPost, "/echo/item", strings.NewReader(strings.Repeat("a", 64)))
	large.Header.Set("Origin", "http://example.com")
	over := httptest.NewRecorder()
	h.ServeHTTP(over, large)
	if over.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("body bound: %d", over.Code)
	}

	bodyGet := httptest.NewRecorder()
	h.ServeHTTP(bodyGet, httptest.NewRequest(http.MethodGet, "/hello/world", strings.NewReader("nope")))
	if bodyGet.Code != 400 {
		t.Fatal("GET body accepted")
	}

	if err := app.Page(Page{ID: "late", Pattern: "/late", Render: helloPage}); err == nil {
		t.Fatal("registered after freeze")
	}
}

func TestStandardOnlyAndListener(t *testing.T) {
	app := testApp(t)
	started := make(chan struct{})
	if err := app.Hook(Hook{ID: "boot", Start: func(context.Context) (Cleanup, error) {
		close(started)
		return func(context.Context) error { return nil }, nil
	}}); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(Route{ID: "admin", Method: http.MethodGet, Pattern: "/admin", StandardOnly: true, Handler: func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "admin")
	}}); err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}
	priv := httptest.NewRecorder()
	h.ServeHTTP(priv, httptest.NewRequest(http.MethodGet, "/private/admin", nil))
	if priv.Code != 404 {
		t.Fatal("standard-only leaked")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := app.NewServer()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for srv.Addr() == nil && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	resp, err := http.Get("http://" + ln.Addr().String() + "/admin")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "admin" {
		t.Fatalf("live: %d %s", resp.StatusCode, body)
	}
	if err := srv.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestConfigDecode(t *testing.T) {
	cfg, err := DecodeConfig(bytes.NewReader([]byte(`{"listen":"127.0.0.1:0"}`)))
	if err != nil || cfg.MaxBodyBytes != 64<<10 {
		t.Fatal(cfg, err)
	}
	if _, err := DecodeConfig(bytes.NewReader([]byte(`{"listen":"127.0.0.1:0","listen":"127.0.0.1:1"}`))); err == nil {
		t.Fatal("duplicate key accepted")
	}
}
