package site

import (
	"github.com/NullifiedSec/potato/internal/assets"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestStrictPathAndCredentialEdges(t *testing.T) {
	h := newServiceWithBundle(slog.New(slog.NewTextHandler(io.Discard, nil)), time.Now, "", compiledContent(), true, nil, testApp())
	for _, path := range []string{"/strict/%25", "/strict/%00", "/strict/a%5Cb", "/strict/%E2%98%83", "/strict/%2e%2e/", "/strict//api/v1/locales"} {
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 || w.Header().Get("Location") != "" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
	for _, header := range []string{"Cookie", "Authorization"} {
		r := httptest.NewRequest("GET", assets.URL("base.css"), nil)
		r.Header[header] = []string{"", "fixture"}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
			t.Fatalf("credential header %s cacheable", header)
		}
	}
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		r := httptest.NewRequest(method, "/api/v1/locales", strings.NewReader("unexpected body"))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 || w.Header().Get("Content-Type") != "application/problem+json" {
			t.Fatal("body accepted")
		}
	}
}
func FuzzRequestPolicy(f *testing.F) {
	for _, s := range []string{"/", "/strict/", "/strict/en", "/private/en/blog/draft-fixture", "/strict/api/v1/en/articles?limit=1", "/strict/%25", "/strict/%2f", "/strict/../", "/strict//", "/strict/en/search?q=%00", "/strict/api/v1/en/search?q=%FF", "/strict/en/blog/scheduled-fixture"} {
		f.Add(s)
	}
	h := newServiceWithBundle(slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC) }, "", compiledContent(), true, nil, testApp())
	f.Fuzz(func(t *testing.T, target string) {
		if len(target) > 5000 || !strings.HasPrefix(target, "/") {
			return
		}
		u, err := url.ParseRequestURI(target)
		if err != nil || u.IsAbs() {
			return
		}
		// Construct from parsed request URI without httptest.NewRequest panicking
		// on malformed request lines. This fuzzes middleware, not net/http parser.
		r := &http.Request{Method: "GET", URL: u, RequestURI: target, Header: make(http.Header)}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code >= 500 {
			t.Fatalf("unexpected server error: %d", w.Code)
		}
		if w.Header().Get("Set-Cookie") != "" {
			t.Fatal("cookie")
		}
		if strings.HasPrefix(u.Path, "/strict/") || u.Path == "/strict" {
			if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
				t.Fatal("strict cache violation")
			}
			if loc := w.Header().Get("Location"); loc != "" && loc != "/strict" && !strings.HasPrefix(loc, "/strict/") {
				t.Fatal("strict redirect escaped")
			}
		}
	})
}
