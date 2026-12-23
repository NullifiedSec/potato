package potato_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/NullifiedSec/potato"
)

func TestExternalMiddlewareSurface(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	app, err := potato.New(potato.Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.SetLogger(logger); err != nil {
		t.Fatal(err)
	}

	var order []string
	mark := func(name string) potato.Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}
	if err := app.Use(potato.Recover(logger), potato.RequestID(), potato.AccessLog(logger), mark("app")); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(potato.Route{
		ID:         "trace",
		Pattern:    "/trace",
		Middleware: []potato.Middleware{mark("route")},
		Handler: func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "handler")
			id := potato.RequestIDFromContext(r.Context())
			if id == "" {
				t.Error("missing request id")
			}
			_, _ = io.WriteString(w, id)
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(potato.Route{
		ID:      "boom",
		Pattern: "/boom",
		Handler: func(http.ResponseWriter, *http.Request) {
			panic("external-boom")
		},
	}); err != nil {
		t.Fatal(err)
	}

	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/trace", nil)
	req.Header.Set("X-Request-Id", "ext-trace-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != "ext-trace-1" || rec.Header().Get("X-Request-Id") != "ext-trace-1" {
		t.Fatalf("trace: %d %s %q", rec.Code, rec.Body.String(), rec.Header().Get("X-Request-Id"))
	}
	if strings.Join(order, ",") != "app,route,handler" {
		t.Fatalf("order %v", order)
	}
	if !strings.Contains(logs.String(), "request_id=ext-trace-1") || !strings.Contains(logs.String(), "status=200") {
		t.Fatalf("access log: %s", logs.String())
	}

	unsafe := httptest.NewRequest(http.MethodGet, "/trace", nil)
	unsafe.Header.Set("X-Request-Id", "bad id")
	replaced := httptest.NewRecorder()
	h.ServeHTTP(replaced, unsafe)
	got := replaced.Header().Get("X-Request-Id")
	if replaced.Code != 200 || got == "" || got == "bad id" || replaced.Body.String() != got {
		t.Fatalf("sanitized: %d %q %q", replaced.Code, got, replaced.Body.String())
	}

	boom := httptest.NewRecorder()
	h.ServeHTTP(boom, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if boom.Code != http.StatusInternalServerError || strings.Contains(boom.Body.String(), "external-boom") {
		t.Fatalf("recover: %d %s", boom.Code, boom.Body.String())
	}
	if !strings.Contains(logs.String(), "external-boom") {
		t.Fatalf("panic not logged: %s", logs.String())
	}
}

func TestExternalMiddlewareConcurrency(t *testing.T) {
	app, err := potato.New(potato.Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := app.Use(potato.Recover(logger), potato.RequestID(), potato.AccessLog(logger)); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(potato.Route{
		ID:      "ping",
		Pattern: "/ping",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, potato.RequestIDFromContext(r.Context()))
		},
	}); err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))
			if rec.Code != 200 || rec.Body.String() == "" || rec.Header().Get("X-Request-Id") != rec.Body.String() {
				t.Errorf("concurrent ping: %d %q %q", rec.Code, rec.Body.String(), rec.Header().Get("X-Request-Id"))
			}
		}()
	}
	wg.Wait()
}

func TestExternalNilMiddlewareHonorsAppLogger(t *testing.T) {
	var appBuf, explicitBuf bytes.Buffer
	appLogger := slog.New(slog.NewTextHandler(&appBuf, nil))
	explicit := slog.New(slog.NewTextHandler(&explicitBuf, nil))

	app, err := potato.New(potato.Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.SetLogger(appLogger); err != nil {
		t.Fatal(err)
	}
	if err := app.Use(potato.Recover(nil), potato.AccessLog(nil)); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(potato.Route{
		ID:      "ok",
		Pattern: "/ok",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "ok")
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(potato.Route{
		ID:      "boom",
		Pattern: "/boom",
		Handler: func(http.ResponseWriter, *http.Request) {
			panic("external-app-logger")
		},
	}); err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}
	ok := httptest.NewRecorder()
	h.ServeHTTP(ok, httptest.NewRequest(http.MethodGet, "/ok", nil))
	if ok.Code != 200 || !strings.Contains(appBuf.String(), "path=/ok") {
		t.Fatalf("external app access log: %d %s", ok.Code, appBuf.String())
	}
	boom := httptest.NewRecorder()
	h.ServeHTTP(boom, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if boom.Code != http.StatusInternalServerError || !strings.Contains(appBuf.String(), "external-app-logger") {
		t.Fatalf("external app recover: %d %s", boom.Code, appBuf.String())
	}

	override, err := potato.New(potato.Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	if err := override.SetLogger(appLogger); err != nil {
		t.Fatal(err)
	}
	if err := override.Use(potato.Recover(explicit), potato.AccessLog(explicit)); err != nil {
		t.Fatal(err)
	}
	if err := override.Handle(potato.Route{
		ID:      "ok",
		Pattern: "/ok",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "ok")
		},
	}); err != nil {
		t.Fatal(err)
	}
	oh, err := override.Handler()
	if err != nil {
		t.Fatal(err)
	}
	before := appBuf.Len()
	orec := httptest.NewRecorder()
	oh.ServeHTTP(orec, httptest.NewRequest(http.MethodGet, "/ok", nil))
	if orec.Code != 200 || !strings.Contains(explicitBuf.String(), "path=/ok") {
		t.Fatalf("external explicit access log: %d %s", orec.Code, explicitBuf.String())
	}
	if appBuf.Len() != before {
		t.Fatalf("external app logger wrote during explicit override: %s", appBuf.String()[before:])
	}
}

func TestExternalAbortHandlerRepanic(t *testing.T) {
	h := potato.Recover(slog.New(slog.NewTextHandler(io.Discard, nil)))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	defer func() {
		if recover() != http.ErrAbortHandler {
			t.Fatal("ErrAbortHandler swallowed")
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	t.Fatal("expected abort panic")
}
