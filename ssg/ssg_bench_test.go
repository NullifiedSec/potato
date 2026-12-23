package ssg

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var benchSSGStatus int
var benchSSGBytes int

func BenchmarkBundleHandler(b *testing.B) {
	site := New()
	html := []byte("<!DOCTYPE html><html><body>" + strings.Repeat("<p>packed potato html</p>", 80) + "</body></html>")
	if err := site.Bytes("/", html); err != nil {
		b.Fatal(err)
	}
	bundle, err := site.Build(context.Background())
	if err != nil {
		b.Fatal(err)
	}
	h := bundle.Handler()
	entry, ok := bundle.Page("/")
	if !ok {
		b.Fatal("missing packed home")
	}

	b.Run("get-identity", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			benchSSGStatus = rec.Code
			benchSSGBytes = rec.Body.Len()
		}
		if benchSSGStatus != 200 || benchSSGBytes == 0 {
			b.Fatalf("identity: %d %d", benchSSGStatus, benchSSGBytes)
		}
	})

	b.Run("get-gzip", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			benchSSGStatus = rec.Code
			benchSSGBytes = rec.Body.Len()
		}
		if benchSSGStatus != 200 || benchSSGBytes == 0 {
			b.Fatalf("gzip: %d %d", benchSSGStatus, benchSSGBytes)
		}
	})

	b.Run("if-none-match", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("If-None-Match", entry.ETag)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			benchSSGStatus = rec.Code
			benchSSGBytes = rec.Body.Len()
		}
		if benchSSGStatus != http.StatusNotModified {
			b.Fatalf("304: %d", benchSSGStatus)
		}
	})
}
