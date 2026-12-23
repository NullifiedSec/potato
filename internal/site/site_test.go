package site

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NullifiedSec/potato/internal/assets"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/site/catalog"
)

func testHandler() http.Handler {
	return newHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC) }, testApp())
}

func TestRepresentations(t *testing.T) {
	h := testHandler()
	for _, tc := range []struct{ path, marker string }{
		{"/", "rendered during the build"},
		{"/demo/ssr", "Rendered on request: 2026-11-25T00:00:00Z"},
		{"/demo/hybrid", "Dynamic section rendered on request: 2026-11-25T00:00:00Z"},
	} {
		for _, profile := range delivery.Profiles() {
			t.Run(tc.path+"/"+string(profile), func(t *testing.T) {
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest("GET", tc.path+"?view="+string(profile), nil))
				body := w.Body.String()
				if w.Code != 200 || !strings.Contains(body, tc.marker) || !strings.Contains(body, "<h1>Engine foundation</h1>") {
					t.Fatalf("response: %d %s", w.Code, body)
				}
				if strings.Contains(body, "<script") || w.Header().Get("Set-Cookie") != "" {
					t.Fatal("unexpected script or cookie")
				}
				if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Security-Policy") == "" {
					t.Fatal("missing baseline policy")
				}
				if w.Header().Get("X-Presentation") != string(profile) {
					t.Fatal("wrong representation")
				}
				if strings.Contains(body, assets.URL("base.css")) != (profile != delivery.Terminal) || strings.Contains(body, assets.URL("enhanced.css")) != (profile == delivery.Enhanced) {
					t.Fatal("wrong stylesheet selection")
				}
			})
		}
	}
}

func TestGeneratedArtifactsCurrent(t *testing.T) {
	for _, page := range testApp().Pages {
		if page.Mode != catalog.SSG {
			continue
		}
		for _, p := range delivery.Profiles() {
			var b bytes.Buffer
			if err := page.Static(p).Render(context.Background(), &b); err != nil {
				t.Fatal(err)
			}
			a := load(catalog.Artifact(page.ID, p))
			if !bytes.Equal(b.Bytes(), a.identity) {
				t.Fatal("stale static artifact")
			}
			if !bytes.Equal(decompress(t, a.gzip), a.identity) {
				t.Fatal("stale gzip artifact")
			}
		}
	}
	for name, c := range testApp().Fragments {
		var b bytes.Buffer
		if err := c.Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		data, err := artifacts.ReadFile("generated/" + catalog.FragmentArtifact(name))
		if err != nil || !bytes.Equal(b.Bytes(), data) {
			t.Fatal("stale fragment")
		}
	}
	for _, name := range []string{"base.css", "enhanced.css"} {
		a := load(name)
		if !bytes.Equal(decompress(t, a.gzip), a.identity) || !bytes.Equal(a.identity, assets.Bytes(name)) {
			t.Fatal("stale compressed stylesheet")
		}
	}
}
func decompress(t *testing.T, b []byte) []byte {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	out, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func TestEncodingAndHEAD(t *testing.T) {
	h := testHandler()
	for _, path := range []string{"/", "/demo/ssr", "/demo/hybrid", assets.URL("base.css"), assets.URL("enhanced.css"), "/assets/base.css", "/assets/enhanced.css"} {
		t.Run(path, func(t *testing.T) {
			request := func(method, accept string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, path, nil)
				r.Header.Set("Accept-Encoding", accept)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w
			}
			plain := request("GET", "identity")
			encoded := request("GET", "gzip, identity;q=0")
			if plain.Code != 200 || encoded.Code != 200 || encoded.Header().Get("Content-Encoding") != "gzip" || !bytes.Equal(plain.Body.Bytes(), decompress(t, encoded.Body.Bytes())) {
				t.Fatal("incorrect encoded response")
			}
			head := request("HEAD", "gzip, identity;q=0")
			if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Encoding") != "gzip" || head.Header().Get("Content-Length") != strconv.Itoa(encoded.Body.Len()) {
				t.Fatal("incorrect HEAD")
			}
			if request("GET", "identity;q=0, gzip;q=0").Code != 406 {
				t.Fatal("expected 406")
			}
		})
	}
}

func TestRouting(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/healthz", 200}, {"GET", "/unknown", 404}, {"POST", "/", 405}, {"GET", "/assets/unknown.css", 404},
	} {
		w := httptest.NewRecorder()
		testHandler().ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status {
			t.Fatalf("%s %s: got %d, want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
}
func BenchmarkSSG(b *testing.B) {
	h := testHandler()
	r := httptest.NewRequest("GET", "/", nil)
	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
}
