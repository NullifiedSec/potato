package assets_test

import (
	"embed"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/NullifiedSec/potato"
	"github.com/NullifiedSec/potato/assets"
)

//go:embed testdata/site
var embedded embed.FS

func TestExternalBundleFromEmbedAndDirFS(t *testing.T) {
	site, err := fs.Sub(embedded, "testdata/site")
	if err != nil {
		t.Fatal(err)
	}
	fromEmbed, err := assets.New(site, assets.WithGzip())
	if err != nil {
		t.Fatal(err)
	}
	cssURL := fromEmbed.URL("app.css")
	if cssURL == "" || !strings.HasPrefix(cssURL, "/assets/app.") || !strings.HasSuffix(cssURL, ".css") {
		t.Fatalf("embed url: %s", cssURL)
	}
	if _, ok := fromEmbed.Lookup("app.css"); !ok {
		t.Fatal("embed lookup")
	}
	if hash, ok := fromEmbed.Hash("app.js"); !ok || len(hash) != 64 {
		t.Fatalf("embed hash: %s %v", hash, ok)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.css"), []byte("body{margin:0}"), 0o644); err != nil {
		t.Fatal(err)
	}
	fromDir, err := assets.New(os.DirFS(dir), assets.WithPrefix("/static/"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(fromDir.URL("app.css"), "/static/app.") {
		t.Fatalf("dirfs url: %s", fromDir.URL("app.css"))
	}

	rec := httptest.NewRecorder()
	fromEmbed.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, cssURL, nil))
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("embed serve: %d %s", rec.Code, rec.Header().Get("Cache-Control"))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("ETag") == "" {
		t.Fatalf("embed headers: %v", rec.Header())
	}
}

func TestExternalMountInsidePotatoApp(t *testing.T) {
	bundle, err := assets.New(fstest.MapFS{
		"app.css": {Data: []byte("body{background:#fff}")},
		"app.js":  {Data: []byte("console.log('potato')")},
	}, assets.WithGzip())
	if err != nil {
		t.Fatal(err)
	}

	app, err := potato.New(potato.Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(potato.Route{
		ID:      "assets",
		Method:  http.MethodGet,
		Pattern: "/assets/{path...}",
		Handler: bundle.Handler().ServeHTTP,
	}); err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}

	cssURL := bundle.URL("app.css")
	page := httptest.NewRecorder()
	h.ServeHTTP(page, httptest.NewRequest(http.MethodGet, cssURL, nil))
	if page.Code != 200 || page.Body.String() != "body{background:#fff}" {
		t.Fatalf("mounted get: %d %q", page.Code, page.Body.String())
	}
	if page.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("mounted cache: %s", page.Header().Get("Cache-Control"))
	}
	if page.Header().Get("ETag") == "" || page.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("mounted headers: %v", page.Header())
	}

	head := httptest.NewRecorder()
	h.ServeHTTP(head, httptest.NewRequest(http.MethodHead, cssURL, nil))
	if head.Code != 200 || head.Body.Len() != 0 {
		t.Fatalf("mounted head: %d %q", head.Code, head.Body.String())
	}

	cond := httptest.NewRequest(http.MethodGet, cssURL, nil)
	cond.Header.Set("If-None-Match", page.Header().Get("ETag"))
	cached := httptest.NewRecorder()
	h.ServeHTTP(cached, cond)
	if cached.Code != http.StatusNotModified {
		t.Fatalf("mounted 304: %d", cached.Code)
	}

	missing := httptest.NewRecorder()
	h.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/assets/app.css", nil))
	if missing.Code != 404 {
		t.Fatalf("unhashed through app: %d", missing.Code)
	}

	post := httptest.NewRecorder()
	h.ServeHTTP(post, httptest.NewRequest(http.MethodPost, cssURL, nil))
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatalf("mounted post: %d", post.Code)
	}

	gzReq := httptest.NewRequest(http.MethodGet, cssURL, nil)
	gzReq.Header.Set("Accept-Encoding", "gzip")
	gz := httptest.NewRecorder()
	h.ServeHTTP(gz, gzReq)
	if gz.Code != 200 {
		t.Fatalf("mounted gzip: %d", gz.Code)
	}
}

func TestExternalWithCacheControlNoStore(t *testing.T) {
	bundle, err := assets.New(fstest.MapFS{"app.css": {Data: []byte("a{}")}}, assets.WithUnhashed(), assets.WithCacheControl("no-store"))
	if err != nil {
		t.Fatal(err)
	}
	finger := httptest.NewRecorder()
	bundle.Handler().ServeHTTP(finger, httptest.NewRequest(http.MethodGet, bundle.URL("app.css"), nil))
	if finger.Code != 200 || finger.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("external fingerprinted no-store: %d %s", finger.Code, finger.Header().Get("Cache-Control"))
	}
	alias := httptest.NewRecorder()
	bundle.Handler().ServeHTTP(alias, httptest.NewRequest(http.MethodGet, "/assets/app.css", nil))
	if alias.Code != 200 || alias.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("external unhashed no-store: %d %s", alias.Code, alias.Header().Get("Cache-Control"))
	}

	custom, err := assets.New(fstest.MapFS{"app.css": {Data: []byte("a{}")}}, assets.WithCacheControl("private, max-age=30"))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	custom.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, custom.URL("app.css"), nil))
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "private, max-age=30" {
		t.Fatalf("external custom cache: %d %s", rec.Code, rec.Header().Get("Cache-Control"))
	}

	if _, err := assets.New(fstest.MapFS{"app.css": {Data: []byte("a{}")}}, assets.WithCacheControl("no-store\r\nX-Injected: 1")); err == nil {
		t.Fatal("external invalid cache-control accepted")
	}
}

func TestExternalWithSubDirAssetsPrefix(t *testing.T) {
	css := []byte("body{color:#111}")
	bundle, err := assets.New(fstest.MapFS{
		"assets/base.css": {Data: css},
		"assets/app.js":   {Data: []byte("console.log('ok')")},
	}, assets.WithSubDir("assets"))
	if err != nil {
		t.Fatal(err)
	}
	url := bundle.URL("base.css")
	if url == "" || !strings.HasPrefix(url, "/assets/base.") || strings.Contains(url, "/assets/assets/") {
		t.Fatalf("external subdir url: %s", url)
	}
	if bundle.URL("assets/base.css") != "" {
		t.Fatal("external subdir kept parent prefix")
	}
	rec := httptest.NewRecorder()
	bundle.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	if rec.Code != 200 || rec.Body.String() != string(css) {
		t.Fatalf("external subdir serve: %d %q", rec.Code, rec.Body.String())
	}
}

func TestExternalViewURLEmbedding(t *testing.T) {
	bundle, err := assets.New(fstest.MapFS{"app.css": {Data: []byte("a{}")}})
	if err != nil {
		t.Fatal(err)
	}
	href := bundle.URL("app.css")
	html := `<link rel="stylesheet" href="` + href + `">`
	if !strings.Contains(html, "/assets/app.") || strings.Contains(html, `href="/assets/app.css"`) {
		t.Fatalf("view url: %s", html)
	}

	req := httptest.NewRequest(http.MethodGet, href, nil)
	rec := httptest.NewRecorder()
	bundle.Handler().ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Result().Body)
	if rec.Code != 200 || string(body) != "a{}" {
		t.Fatalf("embedded href fetch: %d %q", rec.Code, body)
	}
}
