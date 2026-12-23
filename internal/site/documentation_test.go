package site

import (
	"bytes"
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/andybalholm/brotli"
)

func TestNativeDocumentation(t *testing.T) {
	service := NewService(slog.New(slog.NewTextHandler(io.Discard, nil)), testApp())
	defer service.Close()
	get := func(method, path, encoding string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Accept-Encoding", encoding)
		w := httptest.NewRecorder()
		service.ServeHTTP(w, r)
		return w
	}
	for _, prefix := range []string{"", "/private", "/strict"} {
		for _, p := range delivery.Profiles() {
			for _, e := range service.docs.Package.Bundle.Entries {
				path := prefix + "/docs/" + e.ID + "?view=" + string(p)
				w := get("GET", path, "identity")
				body := w.Body.String()
				if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Robots-Tag") != "noindex" || w.Header().Get("Content-Language") != "en" || w.Header().Get("X-Presentation") != string(p) || !strings.Contains(body, `aria-current="page"`) || !strings.Contains(body, `href="`+prefix+`/docs/search"`) || strings.Contains(body, "<script") || strings.Contains(body, "<link") == (p == delivery.Terminal) {
					t.Fatal(path, w.Code)
				}
				for _, enc := range []string{"gzip", "br"} {
					z := get("GET", path, enc+",identity;q=0")
					var decoded []byte
					var err error
					if enc == "gzip" {
						r, e := gzip.NewReader(z.Body)
						if e != nil {
							t.Fatal(e)
						}
						decoded, err = io.ReadAll(r)
						r.Close()
					} else {
						decoded, err = io.ReadAll(brotli.NewReader(z.Body))
					}
					if z.Code != 200 || err != nil || !bytes.Equal(decoded, w.Body.Bytes()) {
						t.Fatal(path, enc, err)
					}
				}
				head := get("HEAD", path, "identity")
				if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Length") != w.Header().Get("Content-Length") {
					t.Fatal("HEAD", path)
				}
			}
			w := get("GET", prefix+"/docs/components?view="+string(p), "identity")
			if strings.Contains(w.Body.String(), "<details") == (p == delivery.Terminal) || strings.Contains(w.Body.String(), "<svg") == (p == delivery.Terminal) {
				t.Fatal("component profile", p)
			}
		}
		w := get("GET", prefix+"/docs/search?q=adaptive", "identity")
		_, results, found := strings.Cut(w.Body.String(), "<h2>Search results</h2>")
		if !found {
			t.Fatal("missing results heading")
		}
		results, _, _ = strings.Cut(results, `<nav aria-label="Documentation tools">`)
		if w.Code != 200 || !strings.Contains(results, `href="`+prefix+`/docs/resources"`) || strings.Contains(results, `/docs/quickstart"`) {
			t.Fatal("search", prefix)
		}
		w = get("GET", prefix+"/docs/search?q=zzzznonexistent", "identity")
		if !strings.Contains(w.Body.String(), "No matching documentation pages") {
			t.Fatal("empty")
		}
		for _, query := range []string{"q=%zz", "q=a&q=b", "q=%ff", "q=" + strings.Repeat("a", 257)} {
			if get("GET", prefix+"/docs/search?"+query, "identity").Code != 400 {
				t.Fatal(query)
			}
		}
		if get("GET", prefix+"/docs/missing", "identity").Code != 404 || get("GET", prefix+"/docs/navigation.json", "identity").Code != 404 || get("POST", prefix+"/docs", "identity").Code != http.StatusMethodNotAllowed {
			t.Fatal("route policy", prefix)
		}
	}
	if w := get("GET", "/en/search?q=adaptive", "identity"); strings.Contains(w.Body.String(), "/docs/resources") {
		t.Fatal("blog index mixed with docs")
	}
}
