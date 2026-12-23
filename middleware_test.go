package potato

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestSanitizeRequestID(t *testing.T) {
	if id, ok := sanitizeRequestID("  abc-DEF_1.2  "); !ok || id != "abc-DEF_1.2" {
		t.Fatalf("accepted id: %q %v", id, ok)
	}
	for _, bad := range []string{"", "has space", "id\ninject", "id,other", strings.Repeat("a", maxRequestIDLength+1), "slash/id"} {
		if _, ok := sanitizeRequestID(bad); ok {
			t.Fatalf("accepted unsafe id %q", bad)
		}
	}
}

func TestRequestIDGeneratePropagateAndContext(t *testing.T) {
	var seen string
	h := RequestID()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = RequestIDFromContext(r.Context())
		if r.Header.Get(requestIDHeader) != seen {
			t.Errorf("request header %q context %q", r.Header.Get(requestIDHeader), seen)
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	gen := httptest.NewRecorder()
	h.ServeHTTP(gen, httptest.NewRequest(http.MethodGet, "/id", nil))
	if seen == "" || gen.Header().Get(requestIDHeader) != seen {
		t.Fatalf("generated id %q header %q", seen, gen.Header().Get(requestIDHeader))
	}
	if _, ok := sanitizeRequestID(seen); !ok {
		t.Fatalf("generated unsafe id %q", seen)
	}

	keep := httptest.NewRequest(http.MethodGet, "/id", nil)
	keep.Header.Set(requestIDHeader, "client-req-1")
	kept := httptest.NewRecorder()
	h.ServeHTTP(kept, keep)
	if seen != "client-req-1" || kept.Header().Get(requestIDHeader) != "client-req-1" {
		t.Fatalf("propagated %q %q", seen, kept.Header().Get(requestIDHeader))
	}

	bad := httptest.NewRequest(http.MethodGet, "/id", nil)
	bad.Header.Set(requestIDHeader, "bad id\r\nX-Injected: 1")
	replaced := httptest.NewRecorder()
	h.ServeHTTP(replaced, bad)
	if seen == "" || seen == "bad id\r\nX-Injected: 1" || replaced.Header().Get(requestIDHeader) != seen {
		t.Fatalf("unsanitized id leaked: %q", seen)
	}
	if RequestIDFromContext(context.Background()) != "" || RequestIDFromContext(nil) != "" {
		t.Fatal("empty context returned an id")
	}
}

func TestAccessLogCapturesStatusBytesAndRequestID(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	h := wrapHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "hello")
	}), []Middleware{RequestID(), AccessLog(logger)})

	req := httptest.NewRequest(http.MethodPost, "/log", nil)
	req.Header.Set(requestIDHeader, "log-id-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || rec.Body.String() != "hello" {
		t.Fatalf("handler: %d %s", rec.Code, rec.Body.String())
	}
	line := buf.String()
	for _, want := range []string{"method=POST", "path=/log", "status=201", "bytes=5", "request_id=log-id-1", "duration="} {
		if !strings.Contains(line, want) {
			t.Fatalf("log missing %q: %s", want, line)
		}
	}
}

func TestAccessLogDefaultStatusAndFlushUnwrap(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	flushed := false
	base := &flushRecorder{ResponseRecorder: httptest.NewRecorder(), flushed: &flushed}
	h := AccessLog(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := w.(interface{ Unwrap() http.ResponseWriter }); !ok {
			t.Fatal("missing Unwrap")
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Fatalf("flush: %v", err)
		}
		_, _ = io.WriteString(w, "ok")
	}))
	h.ServeHTTP(base, httptest.NewRequest(http.MethodGet, "/flush", nil))
	if !flushed {
		t.Fatal("flush did not reach the underlying writer")
	}
	if base.Code != 200 || base.Body.String() != "ok" {
		t.Fatalf("flush write: %d %s", base.Code, base.Body.String())
	}
	if !strings.Contains(buf.String(), "status=200") || !strings.Contains(buf.String(), "bytes=2") {
		t.Fatalf("default status log: %s", buf.String())
	}
}

func TestNilRecoverAndAccessLogUseAppLogger(t *testing.T) {
	var appBuf bytes.Buffer
	appLogger := slog.New(slog.NewTextHandler(&appBuf, nil))
	app := testApp(t)
	if err := app.SetLogger(appLogger); err != nil {
		t.Fatal(err)
	}
	if err := app.Use(RequestID(), Recover(nil), AccessLog(nil)); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(Route{
		ID:      "ok",
		Pattern: "/ok",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "ok")
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(Route{
		ID:      "boom",
		Pattern: "/boom",
		Handler: func(http.ResponseWriter, *http.Request) {
			panic("app-logger-boom")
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
	if ok.Code != 200 || ok.Body.String() != "ok" {
		t.Fatalf("ok: %d %s", ok.Code, ok.Body.String())
	}
	if !strings.Contains(appBuf.String(), "path=/ok") || !strings.Contains(appBuf.String(), "status=200") {
		t.Fatalf("access log missed app logger: %s", appBuf.String())
	}

	boom := httptest.NewRecorder()
	h.ServeHTTP(boom, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if boom.Code != http.StatusInternalServerError {
		t.Fatalf("boom: %d", boom.Code)
	}
	if !strings.Contains(appBuf.String(), "app-logger-boom") {
		t.Fatalf("recover missed app logger: %s", appBuf.String())
	}
}

func TestExplicitRecoverAndAccessLogBeatAppLogger(t *testing.T) {
	var appBuf, explicitBuf bytes.Buffer
	appLogger := slog.New(slog.NewTextHandler(&appBuf, nil))
	explicit := slog.New(slog.NewTextHandler(&explicitBuf, nil))
	app := testApp(t)
	if err := app.SetLogger(appLogger); err != nil {
		t.Fatal(err)
	}
	if err := app.Use(Recover(explicit), AccessLog(explicit)); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(Route{
		ID:      "ok",
		Pattern: "/ok",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "ok")
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(Route{
		ID:      "boom",
		Pattern: "/boom",
		Handler: func(http.ResponseWriter, *http.Request) {
			panic("explicit-logger-boom")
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
	if ok.Code != 200 {
		t.Fatalf("ok: %d", ok.Code)
	}
	if !strings.Contains(explicitBuf.String(), "path=/ok") {
		t.Fatalf("explicit access log: %s", explicitBuf.String())
	}
	if strings.Contains(appBuf.String(), "path=/ok") {
		t.Fatalf("app logger stole access log: %s", appBuf.String())
	}

	boom := httptest.NewRecorder()
	h.ServeHTTP(boom, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if boom.Code != http.StatusInternalServerError {
		t.Fatalf("boom: %d", boom.Code)
	}
	if !strings.Contains(explicitBuf.String(), "explicit-logger-boom") {
		t.Fatalf("explicit recover: %s", explicitBuf.String())
	}
	if strings.Contains(appBuf.String(), "explicit-logger-boom") {
		t.Fatalf("app logger stole recover: %s", appBuf.String())
	}
}

func TestStandaloneNilRecoverAndAccessLogUseDefault(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	access := AccessLog(nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	rec := httptest.NewRecorder()
	access.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/standalone", nil))
	if rec.Code != 200 || !strings.Contains(buf.String(), "path=/standalone") {
		t.Fatalf("standalone access log: %d %s", rec.Code, buf.String())
	}

	recoverH := Recover(nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("standalone-boom")
	}))
	boom := httptest.NewRecorder()
	recoverH.ServeHTTP(boom, httptest.NewRequest(http.MethodGet, "/standalone-panic", nil))
	if boom.Code != http.StatusInternalServerError || !strings.Contains(buf.String(), "standalone-boom") {
		t.Fatalf("standalone recover: %d %s", boom.Code, buf.String())
	}
}

func TestRecoverLogsAndHidesStack(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	h := Recover(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("secret-boom")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panic", nil))
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != "Internal Server Error\n" {
		t.Fatalf("recover response: %d %q", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "secret-boom") || strings.Contains(rec.Body.String(), "goroutine") {
		t.Fatal("panic leaked to client")
	}
	log := buf.String()
	if !strings.Contains(log, "secret-boom") || !strings.Contains(log, "stack=") {
		t.Fatalf("panic log: %s", log)
	}
}

func TestRecoverRepanicsAbortHandler(t *testing.T) {
	h := Recover(slog.New(slog.NewTextHandler(io.Discard, nil)))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	defer func() {
		if recover() != http.ErrAbortHandler {
			t.Fatal("ErrAbortHandler was not re-panicked")
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/abort", nil))
	t.Fatal("expected panic")
}

func TestRecoverCommittedPanicAborts(t *testing.T) {
	h := Recover(slog.New(slog.NewTextHandler(io.Discard, nil)))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "partial")
		panic("after-commit")
	}))
	defer func() {
		if recover() != http.ErrAbortHandler {
			t.Fatal("committed panic did not abort")
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/partial", nil))
	t.Fatal("expected abort")
}

func TestAppAndRouteMiddlewareOrder(t *testing.T) {
	app := testApp(t)
	var order []string
	mark := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}
	if err := app.Use(mark("app1"), mark("app2")); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(Route{
		ID:      "ordered",
		Method:  http.MethodGet,
		Pattern: "/ordered",
		Middleware: []Middleware{
			mark("route1"),
			mark("route2"),
		},
		Handler: func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "handler")
			_, _ = io.WriteString(w, "ok")
		},
	}); err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ordered", nil))
	if rec.Code != 200 || rec.Body.String() != "ok" {
		t.Fatalf("ordered: %d %s", rec.Code, rec.Body.String())
	}
	got := strings.Join(order, ",")
	if got != "app1,app2,route1,route2,handler" {
		t.Fatalf("order %s", got)
	}
	if err := app.Use(mark("late")); err == nil {
		t.Fatal("Use after freeze")
	}
}

func TestPageRouteMiddleware(t *testing.T) {
	app := testApp(t)
	var saw bool
	if err := app.Page(Page{
		ID:      "hello",
		Pattern: "/hello/{name}",
		Render:  helloPage,
		Middleware: []Middleware{func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				saw = true
				w.Header().Set("X-Page-Middleware", "1")
				next.ServeHTTP(w, r)
			})
		}},
	}); err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/hello/world", nil))
	if rec.Code != 200 || !saw || rec.Header().Get("X-Page-Middleware") != "1" || !strings.Contains(rec.Body.String(), "hello world") {
		t.Fatalf("page middleware: %d %v %s", rec.Code, saw, rec.Body.String())
	}
}

func TestMiddlewarePreservesPolicyInvariants(t *testing.T) {
	app := testApp(t)
	if err := app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-App-Middleware", "1")
			next.ServeHTTP(w, r)
		})
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(Route{
		ID:      "echo",
		Method:  http.MethodPost,
		Pattern: "/echo",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "ok")
		},
	}); err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}

	csrf := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader("ok"))
	csrf.Header.Set("Origin", "https://evil.example")
	denied := httptest.NewRecorder()
	h.ServeHTTP(denied, csrf)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("csrf bypass: %d", denied.Code)
	}
	if denied.Header().Get("X-App-Middleware") != "" {
		t.Fatal("middleware ran before policy")
	}

	okReq := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader("ok"))
	okReq.Header.Set("Origin", "http://example.com")
	ok := httptest.NewRecorder()
	h.ServeHTTP(ok, okReq)
	if ok.Code != 200 || ok.Header().Get("X-App-Middleware") != "1" || ok.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("allowed post: %d %v", ok.Code, ok.Header())
	}
}

func TestUseRejectsNilMiddleware(t *testing.T) {
	app := testApp(t)
	if err := app.Use(nil); err == nil {
		t.Fatal("nil app middleware accepted")
	}
	if err := app.Handle(Route{ID: "nilmw", Pattern: "/nilmw", Handler: func(http.ResponseWriter, *http.Request) {}, Middleware: []Middleware{nil}}); err == nil {
		t.Fatal("nil route middleware accepted")
	}
}

func TestMiddlewareConcurrency(t *testing.T) {
	app := testApp(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := app.Use(Recover(logger), RequestID(), AccessLog(logger)); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(Route{
		ID:      "ping",
		Pattern: "/ping",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			if RequestIDFromContext(r.Context()) == "" {
				t.Error("missing request id")
			}
			_, _ = io.WriteString(w, "pong")
		},
	}); err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))
				if rec.Code != 200 || rec.Body.String() != "pong" || rec.Header().Get(requestIDHeader) == "" {
					t.Errorf("concurrent: %d %s %q", rec.Code, rec.Body.String(), rec.Header().Get(requestIDHeader))
					return
				}
			}
		}()
	}
	wg.Wait()
}

type flushRecorder struct {
	*httptest.ResponseRecorder
	flushed *bool
}

func (f *flushRecorder) Flush() { *f.flushed = true }
