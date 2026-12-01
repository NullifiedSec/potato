package site

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/site/assets"
	"github.com/NullifiedSec/potato/internal/site/catalog"
)

func TestPrivacyNavigation(t *testing.T) {
	h := testHandler()
	for _, mode := range privacy.Modes() {
		for _, profile := range delivery.Profiles() {
			for _, route := range []string{"/", "/demo/ssr", "/demo/hybrid", "/en/blog/engine-fixture", "/bn/blog", "/en/search?q=markdown"} {
				sep := "?"
				if strings.Contains(route, "?") {
					sep = "&"
				}
				path := privacy.Path(mode, route) + sep + "view=" + string(profile)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
				body := w.Body.String()
				if w.Code != 200 || w.Header().Get("X-Privacy-Mode") != string(mode) || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Set-Cookie") != "" {
					t.Fatalf("%s: %d %+v", path, w.Code, w.Header())
				}
				if !strings.Contains(body, `href="`+privacy.Path(mode, "/en/blog")+`"`) {
					t.Fatalf("navigation escaped mode: %s", path)
				}
				if profile != delivery.Terminal && !strings.Contains(body, `href="`+privacy.Path(mode, assets.URL("base.css"))+`"`) {
					t.Fatalf("stylesheet escaped mode: %s", path)
				}
				if strings.Contains(route, "/blog/engine-fixture") && profile != delivery.Terminal && !strings.Contains(body, `src="`+privacy.Path(mode, "/en/blog/engine-fixture/assets/")) {
					t.Fatal("media escaped mode")
				}
				if mode != privacy.Standard && w.Header().Get("X-Robots-Tag") != "noindex" {
					t.Fatal("privacy variant indexable")
				}
				if strings.Contains(route, "/search") && !strings.Contains(body, `action="`+privacy.Path(mode, "/en/search")+`"`) {
					t.Fatal("search form escaped mode")
				}
			}
		}
	}
}

func TestPrivacyArtifacts(t *testing.T) {
	for _, page := range catalog.Pages() {
		if page.Mode != catalog.SSG {
			continue
		}
		for _, mode := range privacy.Modes() {
			for _, p := range delivery.Profiles() {
				var b bytes.Buffer
				if err := page.Static(p).Render(privacy.WithMode(context.Background(), mode), &b); err != nil {
					t.Fatal(err)
				}
				a := load(catalog.PrivacyArtifact(page.ID, p, mode))
				if !bytes.Equal(a.identity, b.Bytes()) || !bytes.Equal(a.identity, decompress(t, a.gzip)) {
					t.Fatal("stale privacy artifact")
				}
			}
		}
	}
}

func TestCSSCacheIsolation(t *testing.T) {
	h := testHandler()
	get := func(method, path, encoding, etag string, extra map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Accept-Encoding", encoding)
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		for k, v := range extra {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	path := assets.URL("base.css")
	for _, mode := range []privacy.Mode{privacy.Standard, privacy.Private} {
		p := privacy.Path(mode, path)
		plain := get("GET", p, "identity", "", nil)
		gz := get("GET", p, "gzip", "", nil)
		tag := plain.Header().Get("ETag")
		gtag := gz.Header().Get("ETag")
		if plain.Code != 200 || gz.Code != 200 || tag == "" || gtag == "" || tag == gtag || !strings.Contains(plain.Header().Get("Cache-Control"), "private") {
			t.Fatal("wrong encoding/cache policy")
		}
		for _, m := range []string{"GET", "HEAD"} {
			w := get(m, p, "identity", "W/"+tag, nil)
			if w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != tag {
				t.Fatal("conditional response failed")
			}
		}
		if get("GET", p, "gzip", tag, nil).Code != 200 {
			t.Fatal("identity tag matched gzip")
		}
		w := get("GET", p, "identity", "", map[string]string{"If-Match": `"wrong"`})
		if w.Code != 412 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
			t.Fatalf("cacheable error: %d %+v", w.Code, w.Header())
		}
		for _, extra := range []map[string]string{{"Authorization": "Bearer fixture"}, {"Cookie": "test=fixture"}} {
			w := get("GET", p, "identity", tag, extra)
			if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
				t.Fatal("credentialed request cacheable")
			}
		}
		strict := get("GET", privacy.Path(privacy.Strict, path), "identity", tag, nil)
		if strict.Code != 200 || strict.Header().Get("ETag") != "" || strict.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("strict used standard cache")
		}
	}
	for _, p := range []string{"/assets/base.css", "/private/assets/base.css", "/strict/assets/base.css", "/strict" + path} {
		w := get("GET", p, "identity", "*", nil)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
			t.Fatal("unexpected cacheable alias or strict CSS")
		}
	}
	w := get("GET", path, "*;q=0", "", nil)
	if w.Code != 406 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("cacheable 406")
	}
}

func TestPrivacyErrors(t *testing.T) {
	h := testHandler()
	for _, tc := range []struct {
		path string
		code int
	}{
		{"/strict", 308}, {"/strict/unknown", 404}, {"/private/en/blog/draft-fixture", 404}, {"/strict/en/blog/scheduled-fixture", 404},
		{"/strict/../", 400}, {"/strict//en/blog", 400}, {"/strict/%2e%2e/", 400}, {"/strict/en/search?q=" + strings.Repeat("a", 4100), 414},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.code || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%s: %d", tc.path, w.Code)
		}
		if tc.code == 308 && w.Header().Get("Location") != "/strict/" {
			t.Fatal("mode escaped redirect")
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/strict/", strings.NewReader("unexpected body")))
	if w.Code != 400 {
		t.Fatal("unexpected GET body accepted")
	}
}

func TestInFlightLimit(t *testing.T) {
	entered := make(chan struct{}, maxInFlight)
	release := make(chan struct{})
	h := baselinePolicy(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		_, _ = io.WriteString(w, "ok")
	}))
	var wg sync.WaitGroup
	for i := 0; i < maxInFlight; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil)) }()
	}
	for i := 0; i < maxInFlight; i++ {
		<-entered
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/strict/", nil))
	close(release)
	wg.Wait()
	if w.Code != 503 || w.Header().Get("Retry-After") != "1" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("overload not rejected safely")
	}
}
