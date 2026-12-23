package potato

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var benchCompressStatus int
var benchCompressBytes int

func BenchmarkCompress(b *testing.B) {
	html := []byte("<!DOCTYPE html><html><body>" + strings.Repeat("<p>potato compress html payload</p>", 80) + "</body></html>")
	jsonBody := []byte(`{"items":[` + strings.Repeat(`{"id":"potato","ok":true},`, 80) + `{"id":"end","ok":true}]}`)
	small := []byte("ok")
	incompressible := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01, 0x02, 0x03}

	cases := []struct {
		name        string
		contentType string
		body        []byte
		accept      string
	}{
		{"html-brotli", "text/html; charset=utf-8", html, "br, gzip"},
		{"html-gzip", "text/html; charset=utf-8", html, "gzip"},
		{"json-brotli", "application/json", jsonBody, "br, gzip"},
		{"json-gzip", "application/json", jsonBody, "gzip"},
		{"small-passthrough", "text/plain; charset=utf-8", small, "br, gzip"},
		{"incompressible-passthrough", "image/png", incompressible, "br, gzip"},
	}

	mw := Compress()
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				_, _ = w.Write(tc.body)
			}))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Accept-Encoding", tc.accept)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				benchCompressStatus = rec.Code
				benchCompressBytes = rec.Body.Len()
			}
			if benchCompressStatus != http.StatusOK || benchCompressBytes == 0 {
				b.Fatalf("status=%d bytes=%d", benchCompressStatus, benchCompressBytes)
			}
		})
	}
}
