package assets

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

var benchAssetStatus int
var benchAssetBytes int

func BenchmarkBundleHandler(b *testing.B) {
	body := bytes.Repeat([]byte("body{color:#123456;margin:0}"), 80)
	bundle, err := New(fstest.MapFS{"app.css": {Data: body}}, WithGzip())
	if err != nil {
		b.Fatal(err)
	}
	url := bundle.URL("app.css")
	h := bundle.Handler()

	identity := httptest.NewRecorder()
	h.ServeHTTP(identity, httptest.NewRequest(http.MethodGet, url, nil))
	if identity.Code != 200 {
		b.Fatalf("setup identity: %d", identity.Code)
	}
	etag := identity.Header().Get("ETag")

	b.Run("get-identity", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			benchAssetStatus = rec.Code
			benchAssetBytes = rec.Body.Len()
		}
		if benchAssetStatus != 200 || benchAssetBytes == 0 {
			b.Fatalf("identity: %d %d", benchAssetStatus, benchAssetBytes)
		}
	})

	b.Run("get-gzip", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			benchAssetStatus = rec.Code
			benchAssetBytes = rec.Body.Len()
		}
		if benchAssetStatus != 200 || benchAssetBytes == 0 {
			b.Fatalf("gzip: %d %d", benchAssetStatus, benchAssetBytes)
		}
	})

	b.Run("if-none-match", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("If-None-Match", etag)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			benchAssetStatus = rec.Code
			benchAssetBytes = rec.Body.Len()
		}
		if benchAssetStatus != http.StatusNotModified {
			b.Fatalf("304: %d", benchAssetStatus)
		}
	})
}
