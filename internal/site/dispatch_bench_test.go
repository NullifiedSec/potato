package site

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/NullifiedSec/potato/internal/admission"
	"github.com/NullifiedSec/potato/internal/app"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/site/catalog"
	"github.com/NullifiedSec/potato/internal/views"
)

var benchHTTPStatus int
var benchHTTPBytes int

func benchClock() time.Time {
	return time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
}

func benchPotatoHandler() http.Handler {
	return newHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), benchClock, app.Definition())
}

func benchStdlibStatic() http.Handler {
	body := load(catalog.PrivacyArtifact("home", delivery.Lightweight, "standard")).identity
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Length", delivery.Length(len(body)))
		_, _ = w.Write(body)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok\n")
	})
	return mux
}

func benchStdlibSSR() http.Handler {
	stamp := benchClock().UTC().Format(time.RFC3339)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /demo/ssr", func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		if err := views.ServerPage(delivery.Lightweight, stamp).Render(r.Context(), &buf); err != nil {
			http.Error(w, "render", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(buf.Bytes())
	})
	return mux
}

func benchRequest(path, ua string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if ua != "" {
		r.Header.Set("User-Agent", ua)
	}
	r.Header.Set("Accept-Encoding", "identity")
	return r
}

func runHTTPBench(b *testing.B, h http.Handler, req *http.Request) {
	b.Helper()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		benchHTTPStatus = w.Code
		benchHTTPBytes = w.Body.Len()
		if w.Code != http.StatusOK || w.Body.Len() == 0 {
			b.Fatalf("status=%d bytes=%d", w.Code, w.Body.Len())
		}
	}
}

func runHTTPParallel(b *testing.B, h http.Handler, req *http.Request) {
	b.Helper()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusOK || w.Body.Len() == 0 {
				b.Errorf("status=%d bytes=%d", w.Code, w.Body.Len())
				return
			}
		}
	})
}

func TestDispatchBenchmarkFixtures(t *testing.T) {
	potato := benchPotatoHandler()
	static := benchStdlibStatic()
	ssr := benchStdlibSSR()
	cases := []struct {
		h    http.Handler
		path string
	}{
		{potato, "/"},
		{potato, "/demo/ssr"},
		{potato, "/healthz"},
		{potato, "/private/"},
		{potato, "/strict/"},
		{static, "/"},
		{static, "/healthz"},
		{ssr, "/demo/ssr"},
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		tc.h.ServeHTTP(w, benchRequest(tc.path, ""))
		if w.Code != http.StatusOK || w.Body.Len() == 0 {
			t.Fatalf("%s: status=%d bytes=%d body=%s", tc.path, w.Code, w.Body.Len(), w.Body.String())
		}
	}
}

func BenchmarkHTTPDispatch(b *testing.B) {
	potato := benchPotatoHandler()
	static := benchStdlibStatic()
	ssr := benchStdlibSSR()
	chrome := "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140.0.0.0 Safari/537.36"

	b.Run("stdlib-static-home", func(b *testing.B) {
		runHTTPBench(b, static, benchRequest("/", chrome))
	})
	b.Run("potato-static-home", func(b *testing.B) {
		runHTTPBench(b, potato, benchRequest("/", chrome))
	})
	b.Run("potato-static-home-private", func(b *testing.B) {
		runHTTPBench(b, potato, benchRequest("/private/", chrome))
	})
	b.Run("potato-static-home-strict", func(b *testing.B) {
		runHTTPBench(b, potato, benchRequest("/strict/", chrome))
	})
	b.Run("stdlib-healthz", func(b *testing.B) {
		runHTTPBench(b, static, benchRequest("/healthz", chrome))
	})
	b.Run("potato-healthz", func(b *testing.B) {
		runHTTPBench(b, potato, benchRequest("/healthz", chrome))
	})
	b.Run("stdlib-templ-ssr", func(b *testing.B) {
		runHTTPBench(b, ssr, benchRequest("/demo/ssr", chrome))
	})
	b.Run("potato-templ-ssr", func(b *testing.B) {
		runHTTPBench(b, potato, benchRequest("/demo/ssr", chrome))
	})
}

func BenchmarkHTTPDispatchParallel(b *testing.B) {
	potato := benchPotatoHandler()
	static := benchStdlibStatic()
	chrome := "Mozilla/5.0 Chrome/140.0"
	b.Run("stdlib-static-home", func(b *testing.B) {
		runHTTPParallel(b, static, benchRequest("/", chrome))
	})
	b.Run("potato-static-home", func(b *testing.B) {
		runHTTPParallel(b, potato, benchRequest("/", chrome))
	})
}

func BenchmarkPotatoAdmissionReject(b *testing.B) {
	budget := admission.New(false, false)
	for i := 0; i < admission.MaxRequests; i++ {
		if !budget.Requests.TryAcquire() {
			b.Fatal("hold")
		}
	}
	defer func() {
		for i := 0; i < admission.MaxRequests; i++ {
			budget.Requests.Release()
		}
	}()
	h := policyWithAdmission(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.Error("handler ran while admission was saturated")
	}), budget)
	req := benchRequest("/healthz", "")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		benchHTTPStatus = w.Code
		if w.Code != http.StatusServiceUnavailable {
			b.Fatalf("status %d", w.Code)
		}
	}
}
