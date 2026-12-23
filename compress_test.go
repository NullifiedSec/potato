package potato

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/andybalholm/brotli"
)

func TestCompressDefaultsAndHelpers(t *testing.T) {
	c := newCompressor(CompressConfig{})
	if c.minBytes != defaultCompressMinBytes || c.gzipLevel != gzip.DefaultCompression || !c.enableBrotli {
		t.Fatalf("defaults: %+v", c)
	}
	if !c.compressible("text/html; charset=utf-8") || !c.compressible("application/problem+json") || c.compressible("image/png") || c.compressible("text/event-stream") {
		t.Fatal("default compressible types")
	}
	custom := newCompressor(CompressConfig{MinBytes: -1, ContentTypes: []string{"application/x-potato"}, BrotliLevel: -1, Level: 99})
	if custom.minBytes != 0 || custom.enableBrotli || custom.gzipLevel != gzip.DefaultCompression {
		t.Fatalf("normalized custom: %+v", custom)
	}
	if !custom.compressible("application/x-potato; charset=utf-8") || custom.compressible("text/html") {
		t.Fatal("custom content types")
	}

	h := make(http.Header)
	addAcceptEncodingVary(h)
	addAcceptEncodingVary(h)
	if got := h.Values("Vary"); len(got) != 1 || got[0] != "Accept-Encoding" {
		t.Fatalf("vary: %v", h)
	}
	h.Set("ETag", `"abc"`)
	weakenETag(h)
	if h.Get("ETag") != `W/"abc"` {
		t.Fatalf("etag %q", h.Get("ETag"))
	}
	weakenETag(h)
	if h.Get("ETag") != `W/"abc"` {
		t.Fatal("weak etag rewritten")
	}
	h.Set("Cache-Control", "no-store, no-transform")
	if !hasNoTransform(h) {
		t.Fatal("no-transform missed")
	}
}

func TestCompressGzipAndBrotliNegotiation(t *testing.T) {
	body := strings.Repeat("potato-compress-", 128)
	h := Compress()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.Header().Set("ETag", `"plain"`)
		_, _ = io.WriteString(w, body)
	}))

	br := compressDo(h, http.MethodGet, "br, gzip")
	if br.Code != 200 || br.Header().Get("Content-Encoding") != "br" || br.Header().Get("Content-Length") != "" {
		t.Fatalf("brotli tie: %d %v", br.Code, br.Header())
	}
	if br.Header().Get("ETag") != `W/"plain"` || !varyHasAcceptEncoding(br.Header()) {
		t.Fatalf("brotli headers: %v", br.Header())
	}
	if decodeBrotli(t, br.Body.Bytes()) != body {
		t.Fatal("brotli body")
	}

	gz := compressDo(h, http.MethodGet, "gzip, br;q=0.1")
	if gz.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip quality: %v", gz.Header())
	}
	if decodeGzip(t, gz.Body.Bytes()) != body {
		t.Fatal("gzip body")
	}

	plain := compressDo(h, http.MethodGet, "")
	if plain.Header().Get("Content-Encoding") != "" || plain.Body.String() != body || plain.Header().Get("Content-Length") != strconv.Itoa(len(body)) {
		t.Fatalf("identity missing AE: %v %d", plain.Header(), plain.Body.Len())
	}

	reject := compressDo(h, http.MethodGet, "gzip;q=0, br;q=0")
	if reject.Header().Get("Content-Encoding") != "" || reject.Body.String() != body {
		t.Fatalf("q=0: %v", reject.Header())
	}

	gzipOnly := compressDo(h, http.MethodGet, "br;q=0, gzip")
	if gzipOnly.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("br rejected: %v", gzipOnly.Header())
	}
}

func TestCompressSkipCases(t *testing.T) {
	large := strings.Repeat("a", 2048)
	small := "tiny"
	handler := func(mutate func(http.ResponseWriter, *http.Request), payload string) http.Handler {
		return Compress()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			if mutate != nil {
				mutate(w, r)
			}
			_, _ = io.WriteString(w, payload)
		}))
	}

	head := compressDo(handler(nil, large), http.MethodHead, "gzip")
	if head.Header().Get("Content-Encoding") != "" || head.Body.String() != large || !varyHasAcceptEncoding(head.Header()) {
		t.Fatalf("HEAD compressed: %v %d", head.Header(), head.Body.Len())
	}

	noTE := Compress()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := compressDo(noTE, http.MethodGet, "gzip")
	if rec.Code != 204 || rec.Header().Get("Content-Encoding") != "" || rec.Body.Len() != 0 {
		t.Fatalf("204: %d %v", rec.Code, rec.Header())
	}

	notMod := Compress()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotModified)
	}))
	rec = compressDo(notMod, http.MethodGet, "gzip")
	if rec.Code != 304 || rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("304: %d %v", rec.Code, rec.Header())
	}

	pre := compressDo(handler(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
	}, large), http.MethodGet, "gzip")
	if pre.Header().Get("Content-Encoding") != "gzip" || pre.Body.String() != large {
		t.Fatal("already encoded body rewritten")
	}

	nt := compressDo(handler(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-transform")
	}, large), http.MethodGet, "gzip")
	if nt.Header().Get("Content-Encoding") != "" || nt.Body.String() != large {
		t.Fatal("no-transform compressed")
	}

	png := compressDo(handler(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
	}, large), http.MethodGet, "gzip")
	if png.Header().Get("Content-Encoding") != "" || png.Body.String() != large {
		t.Fatal("png compressed")
	}

	tiny := compressDo(handler(nil, small), http.MethodGet, "gzip")
	if tiny.Header().Get("Content-Encoding") != "" || tiny.Body.String() != small {
		t.Fatal("small body compressed")
	}

	ranged := Compress()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, large)
	}))
	req := httptest.NewRequest(http.MethodGet, "/range", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("Range", "bytes=0-10")
	out := httptest.NewRecorder()
	ranged.ServeHTTP(out, req)
	if out.Header().Get("Content-Encoding") != "" {
		t.Fatal("range compressed")
	}
}

func TestCompressFlushMinBytesAndController(t *testing.T) {
	var flushed bool
	base := &flushRecorder{ResponseRecorder: httptest.NewRecorder(), flushed: &flushed}
	h := Compress()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := w.(interface{ Unwrap() http.ResponseWriter }); !ok {
			t.Fatal("missing Unwrap")
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "short")
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Fatalf("flush: %v", err)
		}
		_, _ = io.WriteString(w, strings.Repeat("x", 2048))
	}))
	req := httptest.NewRequest(http.MethodGet, "/flush", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(base, req)
	if !flushed {
		t.Fatal("flush did not reach the underlying writer")
	}
	if base.Header().Get("Content-Encoding") != "" {
		t.Fatal("flush below MinBytes still compressed")
	}
	if !strings.HasPrefix(base.Body.String(), "short") || base.Body.Len() != 5+2048 {
		t.Fatalf("flush body %d %q", base.Body.Len(), base.Body.String()[:16])
	}

	flushed = false
	base = &flushRecorder{ResponseRecorder: httptest.NewRecorder(), flushed: &flushed}
	large := Compress()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, strings.Repeat("y", 2048))
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Fatalf("compressed flush: %v", err)
		}
	}))
	req = httptest.NewRequest(http.MethodGet, "/flush-large", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	large.ServeHTTP(base, req)
	if !flushed || base.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("compressed flush: flushed=%v enc=%q", flushed, base.Header().Get("Content-Encoding"))
	}
	if decodeGzip(t, base.Body.Bytes()) != strings.Repeat("y", 2048) {
		t.Fatal("compressed flush body")
	}
}

func TestCompressSniffAndConfig(t *testing.T) {
	payload := strings.Repeat("<html>potato</html>", 80)
	h := CompressWithConfig(CompressConfig{MinBytes: 16, Level: gzip.BestSpeed})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, payload)
	}))
	rec := compressDo(h, http.MethodGet, "gzip")
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("sniff: %v", rec.Header())
	}
	if decodeGzip(t, rec.Body.Bytes()) != payload {
		t.Fatal("sniff body")
	}

	onlyJSON := CompressWithConfig(CompressConfig{MinBytes: 16, ContentTypes: []string{"application/json"}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, payload)
	}))
	plain := compressDo(onlyJSON, http.MethodGet, "gzip")
	if plain.Header().Get("Content-Encoding") != "" {
		t.Fatal("custom types compressed text/plain")
	}
}

func TestCompressInformationalThenBody(t *testing.T) {
	body := strings.Repeat("z", 2048)
	h := Compress()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusContinue)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, body)
	}))
	base := &continueRecorder{header: make(http.Header), status: http.StatusOK}
	req := httptest.NewRequest(http.MethodGet, "/continue", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(base, req)
	if base.Header().Get("Content-Encoding") != "gzip" || decodeGzip(t, base.body.Bytes()) != body {
		t.Fatalf("after 100: %v", base.Header())
	}
}

type continueRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (c *continueRecorder) Header() http.Header { return c.header }

func (c *continueRecorder) WriteHeader(code int) {
	if code >= 200 {
		c.status = code
	}
}

func (c *continueRecorder) Write(p []byte) (int, error) { return c.body.Write(p) }

func TestCompressConcurrency(t *testing.T) {
	body := strings.Repeat("concurrent-potato-", 80)
	h := Compress()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			accept := "gzip"
			if i%2 == 0 {
				accept = "br"
			}
			rec := compressDo(h, http.MethodGet, accept)
			var got string
			if rec.Header().Get("Content-Encoding") == "br" {
				got = decodeBrotli(t, rec.Body.Bytes())
			} else {
				got = decodeGzip(t, rec.Body.Bytes())
			}
			if rec.Code != 200 || got != body {
				t.Errorf("concurrent %d: %d %q", i, rec.Code, rec.Header().Get("Content-Encoding"))
			}
		}(i)
	}
	wg.Wait()
}

func TestCompressAppMiddlewareAndRoute(t *testing.T) {
	app := testApp(t)
	if err := app.Use(Compress()); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("route-body-", 120)
	if err := app.Handle(Route{
		ID:      "plain",
		Pattern: "/plain",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, body)
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(Route{
		ID:         "routecompress",
		Pattern:    "/route",
		Middleware: []Middleware{CompressWithConfig(CompressConfig{MinBytes: 8})},
		Handler: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"ok":true,"pad":"`+strings.Repeat("n", 64)+`"}`)
		},
	}); err != nil {
		t.Fatal(err)
	}
	handler, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/plain", nil)
	req.Header.Set("Accept-Encoding", "br")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Encoding") != "br" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("app compress: %d %v", rec.Code, rec.Header())
	}
	if decodeBrotli(t, rec.Body.Bytes()) != body {
		t.Fatal("app body")
	}

	routeReq := httptest.NewRequest(http.MethodGet, "/route", nil)
	routeReq.Header.Set("Accept-Encoding", "gzip")
	routeRec := httptest.NewRecorder()
	handler.ServeHTTP(routeRec, routeReq)
	if routeRec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("route compress: %v", routeRec.Header())
	}
}

func compressDo(h http.Handler, method, accept string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/compress", nil)
	if accept != "" {
		req.Header.Set("Accept-Encoding", accept)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeGzip(t *testing.T, b []byte) string {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func decodeBrotli(t *testing.T, b []byte) string {
	t.Helper()
	out, err := io.ReadAll(brotli.NewReader(bytes.NewReader(b)))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func varyHasAcceptEncoding(h http.Header) bool {
	for _, value := range h.Values("Vary") {
		for _, part := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "Accept-Encoding") {
				return true
			}
		}
	}
	return false
}
