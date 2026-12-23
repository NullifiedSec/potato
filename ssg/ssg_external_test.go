package ssg_test

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullifiedSec/potato"
	"github.com/NullifiedSec/potato/ssg"
	"github.com/a-h/templ"
)

func TestExternalPackedSiteSurface(t *testing.T) {
	site := ssg.New()
	if err := site.Page("/", templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, "<html>home</html>")
		return err
	})); err != nil {
		t.Fatal(err)
	}
	if err := site.Bytes("/en/blog", []byte("<html>blog</html>")); err != nil {
		t.Fatal(err)
	}
	if err := site.PageFunc("/about", func(context.Context) (templ.Component, error) {
		return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
			_, err := io.WriteString(w, "<html>about</html>")
			return err
		}), nil
	}); err != nil {
		t.Fatal(err)
	}

	bundle, err := site.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := bundle.Page("/"); !ok {
		t.Fatal("missing packed home")
	}
	if got := bundle.Routes(); len(got) != 3 {
		t.Fatalf("routes: %v", got)
	}

	h := bundle.Handler()
	home := httptest.NewRecorder()
	h.ServeHTTP(home, httptest.NewRequest(http.MethodGet, "/", nil))
	if home.Code != 200 || home.Body.String() != "<html>home</html>" {
		t.Fatalf("handler home: %d %q", home.Code, home.Body.String())
	}
	if home.Header().Get("Content-Type") != ssg.ContentType {
		t.Fatalf("content type: %q", home.Header().Get("Content-Type"))
	}
	etag := home.Header().Get("ETag")
	if etag == "" || !strings.HasPrefix(etag, `"`) {
		t.Fatalf("etag: %q", etag)
	}

	cond := httptest.NewRequest(http.MethodGet, "/", nil)
	cond.Header.Set("If-None-Match", etag)
	cached := httptest.NewRecorder()
	h.ServeHTTP(cached, cond)
	if cached.Code != http.StatusNotModified || cached.Body.Len() != 0 {
		t.Fatalf("304: %d", cached.Code)
	}

	gzReq := httptest.NewRequest(http.MethodGet, "/about", nil)
	gzReq.Header.Set("Accept-Encoding", "gzip")
	gz := httptest.NewRecorder()
	h.ServeHTTP(gz, gzReq)
	if gz.Code != 200 || gz.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip: %d %q", gz.Code, gz.Header().Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(gz.Body)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	_ = zr.Close()
	if string(plain) != "<html>about</html>" {
		t.Fatalf("gzip body: %q", plain)
	}

	head := httptest.NewRecorder()
	h.ServeHTTP(head, httptest.NewRequest(http.MethodHead, "/en/blog", nil))
	if head.Code != 200 || head.Body.Len() != 0 {
		t.Fatalf("HEAD: %d %q", head.Code, head.Body.String())
	}

	denied := httptest.NewRecorder()
	h.ServeHTTP(denied, httptest.NewRequest(http.MethodDelete, "/", nil))
	if denied.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE: %d", denied.Code)
	}

	dir := t.TempDir()
	if err := bundle.WriteDir(dir); err != nil {
		t.Fatal(err)
	}
	root, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil || string(root) != "<html>home</html>" {
		t.Fatalf("WriteDir root: %q %v", root, err)
	}
	blog, err := os.ReadFile(filepath.Join(dir, "en", "blog", "index.html"))
	if err != nil || string(blog) != "<html>blog</html>" {
		t.Fatalf("WriteDir blog: %q %v", blog, err)
	}
	about, err := os.ReadFile(filepath.Join(dir, "about", "index.html"))
	if err != nil || string(about) != "<html>about</html>" {
		t.Fatalf("WriteDir about: %q %v", about, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "index.html.gz")); err != nil {
		t.Fatalf("WriteDir sidecar: %v", err)
	}
}

func TestExternalMountInsidePotatoApp(t *testing.T) {
	site := ssg.New(ssg.WithCacheControl("public, max-age=0, must-revalidate"))
	if err := site.Bytes("/", []byte("<html>packed-home</html>")); err != nil {
		t.Fatal(err)
	}
	if err := site.Bytes("/about", []byte("<html>packed-about</html>")); err != nil {
		t.Fatal(err)
	}
	bundle, err := site.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	app, err := potato.New(potato.Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	packed := bundle.Handler()
	for i, route := range bundle.Routes() {
		id := "packed" + string(rune('a'+i))
		pattern := route
		if err := app.Handle(potato.Route{
			ID:      id,
			Method:  http.MethodGet,
			Pattern: pattern,
			Handler: packed.ServeHTTP,
		}); err != nil {
			t.Fatalf("mount %s: %v", route, err)
		}
	}
	handler, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}

	home := httptest.NewRecorder()
	handler.ServeHTTP(home, httptest.NewRequest(http.MethodGet, "/", nil))
	if home.Code != 200 || home.Body.String() != "<html>packed-home</html>" {
		t.Fatalf("app home: %d %q", home.Code, home.Body.String())
	}
	if home.Header().Get("Content-Type") != ssg.ContentType {
		t.Fatalf("app content type: %q", home.Header().Get("Content-Type"))
	}
	if home.Header().Get("ETag") == "" {
		t.Fatal("app response missing packed ETag")
	}

	about := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/about", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	handler.ServeHTTP(about, req)
	if about.Code != 200 || about.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("app gzip about: %d enc=%q body=%q", about.Code, about.Header().Get("Content-Encoding"), about.Body.String())
	}

	head := httptest.NewRecorder()
	handler.ServeHTTP(head, httptest.NewRequest(http.MethodHead, "/about", nil))
	if head.Code != 200 || head.Body.Len() != 0 {
		t.Fatalf("app HEAD: %d %q", head.Code, head.Body.String())
	}

	etag := home.Header().Get("ETag")
	condReq := httptest.NewRequest(http.MethodGet, "/", nil)
	condReq.Header.Set("If-None-Match", etag)
	cond := httptest.NewRecorder()
	handler.ServeHTTP(cond, condReq)
	if cond.Code != http.StatusNotModified {
		t.Fatalf("app 304: %d %q", cond.Code, cond.Body.String())
	}
}

func TestExternalRejectsUnsafeRegistration(t *testing.T) {
	site := ssg.NewPacker()
	if err := site.Page("relative", templ.NopComponent); err == nil {
		t.Fatal("relative route accepted")
	}
	if err := site.Page("/ok", nil); err == nil {
		t.Fatal("nil component accepted")
	}
	if err := site.Bytes("/dup", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := site.Bytes("/dup", []byte("two")); err == nil {
		t.Fatal("duplicate accepted")
	}
	if err := site.Page("/has?query=1", templ.NopComponent); err == nil {
		t.Fatal("query string accepted")
	}
	if err := site.Page("/../secret", templ.NopComponent); err == nil {
		t.Fatal("parent segment accepted")
	}
}
