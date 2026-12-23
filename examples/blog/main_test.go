package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
)

func TestBlogApp(t *testing.T) {
	app, err := newApp()
	if err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}

	index := get(t, h, "/", "")
	if index.Code != 200 || !strings.Contains(index.Body.String(), "A blog that ships as one binary") {
		t.Fatalf("index: %d %s", index.Code, index.Body.String())
	}
	if !strings.Contains(index.Body.String(), "Fingerprinted CSS without a bundler") || !strings.Contains(index.Body.String(), "Serve live HTML or export it") {
		t.Fatalf("index missing posts: %s", index.Body.String())
	}
	newest := strings.Index(index.Body.String(), "A blog that ships as one binary")
	older := strings.Index(index.Body.String(), "Serve live HTML or export it")
	if newest < 0 || older < 0 || newest > older {
		t.Fatalf("index order: newest=%d older=%d", newest, older)
	}

	cssURL := stylesheetURL(t, index.Body.String())
	css := get(t, h, cssURL, "")
	if css.Code != 200 || !strings.Contains(css.Body.String(), "--accent:") {
		t.Fatalf("css: %d %s", css.Code, css.Body.String())
	}
	if css.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("css cache: %q", css.Header().Get("Cache-Control"))
	}
	if css.Header().Get("ETag") == "" || css.Header().Get("Content-Type") == "" {
		t.Fatalf("css headers: %v", css.Header())
	}

	unhashed := get(t, h, "/assets/style.css", "")
	if unhashed.Code != 404 {
		t.Fatalf("unhashed css: %d", unhashed.Code)
	}

	post := get(t, h, "/posts/single-binary-blog", "")
	if post.Code != 200 || !strings.Contains(post.Body.String(), "content.LoadFS") || !strings.Contains(post.Body.String(), cssURL) {
		t.Fatalf("post: %d %s", post.Code, post.Body.String())
	}

	missingHTML := get(t, h, "/posts/does-not-exist", "text/html")
	if missingHTML.Code != 404 || !strings.Contains(missingHTML.Header().Get("Content-Type"), "text/html") || !strings.Contains(missingHTML.Body.String(), "post not found") {
		t.Fatalf("html 404: %d %s %s", missingHTML.Code, missingHTML.Header().Get("Content-Type"), missingHTML.Body.String())
	}
	missingJSON := get(t, h, "/posts/does-not-exist", "application/json")
	if missingJSON.Code != 404 || missingJSON.Header().Get("Content-Type") != "application/json" || !strings.Contains(missingJSON.Body.String(), `"code":"not_found"`) {
		t.Fatalf("json 404: %d %s %s", missingJSON.Code, missingJSON.Header().Get("Content-Type"), missingJSON.Body.String())
	}

	api := get(t, h, "/api/posts", "application/json")
	if api.Code != 200 || api.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("api: %d %s", api.Code, api.Header().Get("Content-Type"))
	}
	var posts []postJSON
	if err := json.Unmarshal(api.Body.Bytes(), &posts); err != nil {
		t.Fatal(err)
	}
	if len(posts) != 3 || posts[0].Slug != "single-binary-blog" || posts[2].Slug != "live-and-export" {
		t.Fatalf("api posts: %#v", posts)
	}

	health := get(t, h, "/healthz", "")
	if health.Code != 200 || health.Body.String() != "ok\n" {
		t.Fatalf("healthz: %d %q", health.Code, health.Body.String())
	}

	if index.Body.Len() < 1024 {
		t.Fatalf("index too small to exercise Compress: %d", index.Body.Len())
	}
	assertCompressed(t, h, "/", "gzip")
	assertCompressed(t, h, "/", "br")
}

func TestBlogExport(t *testing.T) {
	site, err := loadBlog()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := site.export(dir); err != nil {
		t.Fatal(err)
	}
	assertPacked(t, filepath.Join(dir, "index.html"), "A blog that ships as one binary")
	assertPacked(t, filepath.Join(dir, "posts", "single-binary-blog", "index.html"), "content.LoadFS")
	assertPacked(t, filepath.Join(dir, "posts", "fingerprinted-assets", "index.html"), "assets.New")
	assertPacked(t, filepath.Join(dir, "posts", "live-and-export", "index.html"), "ssg.New")
}

func get(t *testing.T, h http.Handler, path, accept string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func stylesheetURL(t *testing.T, html string) string {
	t.Helper()
	const marker = `href="/assets/style.`
	i := strings.Index(html, marker)
	if i < 0 {
		t.Fatalf("missing fingerprinted stylesheet: %s", html)
	}
	rest := html[i+len(`href="`):]
	j := strings.Index(rest, `"`)
	if j < 0 {
		t.Fatal("unterminated stylesheet href")
	}
	url := rest[:j]
	if !strings.HasPrefix(url, "/assets/style.") || !strings.HasSuffix(url, ".css") || strings.Contains(url, "/assets/assets/") {
		t.Fatalf("stylesheet url: %s", url)
	}
	return url
}

func assertCompressed(t *testing.T, h http.Handler, path, encoding string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Accept-Encoding", encoding)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Encoding") != encoding {
		t.Fatalf("%s compress: %d %q", encoding, rec.Code, rec.Header().Get("Content-Encoding"))
	}
	var decoded []byte
	var err error
	switch encoding {
	case "gzip":
		zr, zerr := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
		if zerr != nil {
			t.Fatal(zerr)
		}
		decoded, err = io.ReadAll(zr)
		_ = zr.Close()
	case "br":
		decoded, err = io.ReadAll(brotli.NewReader(bytes.NewReader(rec.Body.Bytes())))
	default:
		t.Fatalf("unknown encoding %s", encoding)
	}
	if err != nil || !strings.Contains(string(decoded), "Potato blog") {
		t.Fatalf("%s body: %v %q", encoding, err, decoded)
	}
}

func assertPacked(t *testing.T, path, needle string) {
	t.Helper()
	html, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), needle) {
		t.Fatalf("%s missing %q", path, needle)
	}
	gz, err := os.ReadFile(path + ".gz")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || string(plain) != string(html) {
		t.Fatalf("%s gzip sidecar mismatch: %v", path, err)
	}
}
