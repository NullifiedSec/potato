package routing

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

var benchStatus int

func benchMuxHandlers() (http.HandlerFunc, *http.ServeMux, *Registry) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok\n")
	}
	std := http.NewServeMux()
	std.HandleFunc("GET /{$}", h)
	std.HandleFunc("GET /demo/ssr", h)
	std.HandleFunc("GET /healthz", h)
	std.HandleFunc("GET /en/blog/{id}", h)

	reg := New(false)
	reg.Must(Contract{ID: "home", Pattern: "GET /{$}", Kind: SSG, Cache: NoStore, Scope: AllPrivacy}, h)
	reg.Must(Contract{ID: "ssr", Pattern: "GET /demo/ssr", Kind: SSR, Cache: NoStore, Scope: AllPrivacy}, h)
	reg.Must(Contract{ID: "healthz", Pattern: "GET /healthz", Kind: Probe, Cache: NoStore, Scope: AllPrivacy}, h)
	reg.Must(Contract{ID: "article", Pattern: "GET /en/blog/{id}", Kind: Article, Cache: NoStore, Scope: AllPrivacy}, h)
	return h, std, reg
}

func serveOnce(b *testing.B, h http.Handler, path string) {
	b.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		benchStatus = w.Code
		if w.Code != http.StatusOK {
			b.Fatalf("%s: %d", path, w.Code)
		}
	}
}

func BenchmarkDispatch(b *testing.B) {
	_, std, reg := benchMuxHandlers()
	paths := []string{"/", "/demo/ssr", "/healthz", "/en/blog/engine-fixture"}
	for _, path := range paths {
		path := path
		b.Run("stdlib"+path, func(b *testing.B) { serveOnce(b, std, path) })
		b.Run("registry"+path, func(b *testing.B) { serveOnce(b, reg, path) })
	}
}

func BenchmarkDispatchParallel(b *testing.B) {
	_, std, reg := benchMuxHandlers()
	req := httptest.NewRequest(http.MethodGet, "/en/blog/engine-fixture", nil)
	run := func(h http.Handler) func(*testing.B) {
		return func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					w := httptest.NewRecorder()
					h.ServeHTTP(w, req)
					if w.Code != http.StatusOK {
						b.Errorf("status %d", w.Code)
						return
					}
				}
			})
		}
	}
	b.Run("stdlib", run(std))
	b.Run("registry", run(reg))
}
