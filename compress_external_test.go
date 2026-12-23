package potato_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NullifiedSec/potato"
	"github.com/andybalholm/brotli"
)

func TestExternalCompressAppUse(t *testing.T) {
	app, err := potato.New(potato.Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Use(potato.Compress()); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("external-compress-", 96)
	if err := app.Handle(potato.Route{
		ID:      "payload",
		Pattern: "/payload",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("ETag", `"ext"`)
			if r.Method == http.MethodHead {
				return
			}
			_, _ = io.WriteString(w, body)
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(potato.Route{
		ID:         "json",
		Pattern:    "/json",
		Middleware: []potato.Middleware{potato.CompressWithConfig(potato.CompressConfig{MinBytes: 32})},
		Handler: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"items":["`+strings.Repeat("n", 80)+`"]}`)
		},
	}); err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}

	brReq := httptest.NewRequest(http.MethodGet, "/payload", nil)
	brReq.Header.Set("Accept-Encoding", "gzip, br")
	brRec := httptest.NewRecorder()
	h.ServeHTTP(brRec, brReq)
	if brRec.Code != 200 || brRec.Header().Get("Content-Encoding") != "br" {
		t.Fatalf("external br: %d %v", brRec.Code, brRec.Header())
	}
	if brRec.Header().Get("Content-Length") != "" || brRec.Header().Get("ETag") != `W/"ext"` {
		t.Fatalf("external compressed headers: %v", brRec.Header())
	}
	if !strings.Contains(strings.Join(brRec.Header().Values("Vary"), ","), "Accept-Encoding") {
		t.Fatalf("missing Vary: %v", brRec.Header())
	}
	decoded, err := io.ReadAll(brotli.NewReader(bytes.NewReader(brRec.Body.Bytes())))
	if err != nil || string(decoded) != body {
		t.Fatalf("external br body: %v", err)
	}

	gzReq := httptest.NewRequest(http.MethodGet, "/payload", nil)
	gzReq.Header.Set("Accept-Encoding", "gzip")
	gzRec := httptest.NewRecorder()
	h.ServeHTTP(gzRec, gzReq)
	if gzRec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("external gzip: %v", gzRec.Header())
	}
	zr, err := gzip.NewReader(bytes.NewReader(gzRec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	gzBody, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || string(gzBody) != body {
		t.Fatalf("external gzip body: %v", err)
	}

	head := httptest.NewRequest(http.MethodHead, "/payload", nil)
	head.Header.Set("Accept-Encoding", "br, gzip")
	headRec := httptest.NewRecorder()
	h.ServeHTTP(headRec, head)
	if headRec.Code != 200 || headRec.Body.Len() != 0 || headRec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("external HEAD: %d %v %q", headRec.Code, headRec.Header(), headRec.Body.String())
	}

	small := httptest.NewRecorder()
	h.ServeHTTP(small, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if small.Code != 200 || small.Header().Get("Content-Encoding") != "" || small.Body.String() != "ok\n" {
		t.Fatalf("healthz compressed: %d %v %q", small.Code, small.Header(), small.Body.String())
	}

	jsonReq := httptest.NewRequest(http.MethodGet, "/json", nil)
	jsonReq.Header.Set("Accept-Encoding", "gzip")
	jsonRec := httptest.NewRecorder()
	h.ServeHTTP(jsonRec, jsonReq)
	if jsonRec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("route middleware: %v", jsonRec.Header())
	}

	plainReq := httptest.NewRequest(http.MethodGet, "/payload", nil)
	plainRec := httptest.NewRecorder()
	h.ServeHTTP(plainRec, plainReq)
	if plainRec.Header().Get("Content-Encoding") != "" || plainRec.Body.String() != body {
		t.Fatalf("identity: %v %d", plainRec.Header(), plainRec.Body.Len())
	}
}
