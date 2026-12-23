package ssg

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func htmlComponent(body string) templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, body)
		return err
	})
}

func TestNormalizeRouteRejectsUnsafePaths(t *testing.T) {
	t.Parallel()
	cases := []string{
		"",
		"about",
		"/about?x=1",
		"/about#top",
		"/../etc/passwd",
		"/en/../../secret",
		"/foo/..",
		"/foo/../bar",
		"/%2e%2e/secret",
		"/foo//bar",
		"/foo\\bar",
		"/hello/{name}",
		"/files/{path...}",
		"/wild*",
	}
	for _, route := range cases {
		if _, err := normalizeRoute(route); err == nil {
			t.Errorf("normalizeRoute(%q) accepted unsafe path", route)
		}
	}
	ok, err := normalizeRoute("/en/blog/")
	if err != nil || ok != "/en/blog" {
		t.Fatalf("trailing slash: %q %v", ok, err)
	}
	root, err := normalizeRoute("/")
	if err != nil || root != "/" {
		t.Fatalf("root: %q %v", root, err)
	}
}

func TestRegistrationValidation(t *testing.T) {
	t.Parallel()
	site := New()
	if err := site.Page("about", htmlComponent("x")); err == nil {
		t.Fatal("expected missing slash to fail")
	}
	if err := site.Page("/about", nil); err == nil {
		t.Fatal("expected nil component to fail")
	}
	if err := site.PageFunc("/about", nil); err == nil {
		t.Fatal("expected nil render func to fail")
	}
	if err := site.Bytes("/about", nil); err == nil {
		t.Fatal("expected nil HTML to fail")
	}
	if err := site.Page("/about", htmlComponent("one")); err != nil {
		t.Fatal(err)
	}
	if err := site.Bytes("/about/", []byte("two")); err == nil {
		t.Fatal("expected duplicate after trailing-slash normalize")
	}
	if err := site.Page("/about?draft=1", htmlComponent("q")); err == nil {
		t.Fatal("expected query string to fail")
	}
	if err := site.Page("/../secret", htmlComponent("no")); err == nil {
		t.Fatal("expected parent segment to fail")
	}
}

func TestBuildPacksImmutableEntries(t *testing.T) {
	t.Parallel()
	site := New()
	source := []byte("<html>home</html>")
	if err := site.Bytes("/", source); err != nil {
		t.Fatal(err)
	}
	if err := site.Page("/about", htmlComponent("<html>about</html>")); err != nil {
		t.Fatal(err)
	}
	if err := site.PageFunc("/contact", func(context.Context) (templ.Component, error) {
		return htmlComponent("<html>contact</html>"), nil
	}); err != nil {
		t.Fatal(err)
	}
	source[0] = 'X'

	bundle, err := site.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	routes := bundle.Routes()
	if len(routes) != 3 || routes[0] != "/" || routes[1] != "/about" || routes[2] != "/contact" {
		t.Fatalf("routes: %v", routes)
	}

	home, ok := bundle.Page("/")
	if !ok {
		t.Fatal("missing home")
	}
	if string(home.HTML) != "<html>home</html>" {
		t.Fatalf("copied bytes mutated: %q", home.HTML)
	}
	if home.ContentType != ContentType {
		t.Fatalf("content type: %q", home.ContentType)
	}
	sum := sha256.Sum256(home.HTML)
	want := `"` + hex.EncodeToString(sum[:]) + `"`
	if home.ETag != want {
		t.Fatalf("etag %q want %q", home.ETag, want)
	}
	if home.ETag == home.GzipETag {
		t.Fatal("gzip representation must have a distinct strong ETag")
	}
	zr, err := gzip.NewReader(bytes.NewReader(home.Gzip))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if err := zr.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(plain, home.HTML) {
		t.Fatalf("gzip round trip: %q", plain)
	}

	home.HTML[0] = 'Z'
	again, _ := bundle.Page("/")
	if again.HTML[0] == 'Z' {
		t.Fatal("Page must return a copy of packed bytes")
	}
}

func TestBuildHonorsContextAndRenderErrors(t *testing.T) {
	t.Parallel()
	site := New()
	if err := site.PageFunc("/slow", func(ctx context.Context) (templ.Component, error) {
		return nil, errors.New("boom")
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := site.Build(context.Background()); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("render error: %v", err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	ready := New()
	if err := ready.Bytes("/", []byte("ok")); err != nil {
		t.Fatal(err)
	}
	if _, err := ready.Build(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled build: %v", err)
	}

	nilComponent := New()
	if err := nilComponent.PageFunc("/nil", func(context.Context) (templ.Component, error) {
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := nilComponent.Build(context.Background()); err == nil {
		t.Fatal("expected nil rendered component to fail")
	}
}

func TestHandlerServesPackedHTML(t *testing.T) {
	t.Parallel()
	site := New()
	if err := site.Page("/", htmlComponent("<html>home</html>")); err != nil {
		t.Fatal(err)
	}
	if err := site.Page("/en/blog", htmlComponent("<html>blog</html>")); err != nil {
		t.Fatal(err)
	}
	bundle, err := site.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h := bundle.Handler()
	home, _ := bundle.Page("/")

	get := httptest.NewRecorder()
	h.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/", nil))
	if get.Code != 200 || get.Body.String() != "<html>home</html>" {
		t.Fatalf("GET /: %d %q", get.Code, get.Body.String())
	}
	if get.Header().Get("Content-Type") != ContentType {
		t.Fatalf("content type: %q", get.Header().Get("Content-Type"))
	}
	if get.Header().Get("ETag") != home.ETag {
		t.Fatalf("etag: %q", get.Header().Get("ETag"))
	}
	if get.Header().Get("Cache-Control") != DefaultCacheControl {
		t.Fatalf("cache: %q", get.Header().Get("Cache-Control"))
	}
	if !strings.Contains(strings.Join(get.Header().Values("Vary"), ","), "Accept-Encoding") {
		t.Fatalf("vary: %v", get.Header().Values("Vary"))
	}

	head := httptest.NewRecorder()
	h.ServeHTTP(head, httptest.NewRequest(http.MethodHead, "/", nil))
	if head.Code != 200 || head.Body.Len() != 0 {
		t.Fatalf("HEAD: %d %q", head.Code, head.Body.String())
	}
	if head.Header().Get("Content-Length") != get.Header().Get("Content-Length") {
		t.Fatalf("HEAD length %q GET %q", head.Header().Get("Content-Length"), get.Header().Get("Content-Length"))
	}

	post := httptest.NewRecorder()
	h.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/", nil))
	if post.Code != http.StatusMethodNotAllowed || post.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST: %d allow=%q", post.Code, post.Header().Get("Allow"))
	}

	missing := httptest.NewRecorder()
	h.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/missing", nil))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", missing.Code)
	}
}

func TestHandlerGzipAndConditionalRequests(t *testing.T) {
	t.Parallel()
	site := New(WithCacheControl("public, max-age=60"))
	if err := site.Bytes("/", []byte(strings.Repeat("<html>packed</html>", 20))); err != nil {
		t.Fatal(err)
	}
	bundle, err := site.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h := bundle.Handler()
	entry, _ := bundle.Page("/")

	gzReq := httptest.NewRequest(http.MethodGet, "/", nil)
	gzReq.Header.Set("Accept-Encoding", "gzip")
	gz := httptest.NewRecorder()
	h.ServeHTTP(gz, gzReq)
	if gz.Code != 200 || gz.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip: %d enc=%q", gz.Code, gz.Header().Get("Content-Encoding"))
	}
	if gz.Header().Get("ETag") != entry.GzipETag {
		t.Fatalf("gzip etag %q want %q", gz.Header().Get("ETag"), entry.GzipETag)
	}
	if gz.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("custom cache: %q", gz.Header().Get("Cache-Control"))
	}
	if !bytes.Equal(gz.Body.Bytes(), entry.Gzip) {
		t.Fatal("gzip body mismatch")
	}

	cond := httptest.NewRequest(http.MethodGet, "/", nil)
	cond.Header.Set("Accept-Encoding", "gzip")
	cond.Header.Set("If-None-Match", entry.GzipETag)
	notMod := httptest.NewRecorder()
	h.ServeHTTP(notMod, cond)
	if notMod.Code != http.StatusNotModified || notMod.Body.Len() != 0 {
		t.Fatalf("304: %d %q", notMod.Code, notMod.Body.String())
	}
	if notMod.Header().Get("ETag") != entry.GzipETag {
		t.Fatalf("304 etag: %q", notMod.Header().Get("ETag"))
	}

	identity := httptest.NewRequest(http.MethodGet, "/", nil)
	identity.Header.Set("If-None-Match", entry.ETag)
	plain304 := httptest.NewRecorder()
	h.ServeHTTP(plain304, identity)
	if plain304.Code != http.StatusNotModified {
		t.Fatalf("identity 304: %d", plain304.Code)
	}

	mismatch := httptest.NewRequest(http.MethodGet, "/", nil)
	mismatch.Header.Set("If-None-Match", `"deadbeef"`)
	fresh := httptest.NewRecorder()
	h.ServeHTTP(fresh, mismatch)
	if fresh.Code != 200 {
		t.Fatalf("mismatch: %d", fresh.Code)
	}

	star := httptest.NewRequest(http.MethodHead, "/", nil)
	star.Header.Set("If-None-Match", "*")
	starRec := httptest.NewRecorder()
	h.ServeHTTP(starRec, star)
	if starRec.Code != http.StatusNotModified || starRec.Body.Len() != 0 {
		t.Fatalf("star HEAD: %d", starRec.Code)
	}

	reject := httptest.NewRequest(http.MethodGet, "/", nil)
	reject.Header.Set("Accept-Encoding", "gzip;q=0, identity;q=0")
	none := httptest.NewRecorder()
	h.ServeHTTP(none, reject)
	if none.Code != http.StatusNotAcceptable {
		t.Fatalf("406: %d", none.Code)
	}
}

func TestWriteDirLayoutAndContainment(t *testing.T) {
	t.Parallel()
	site := New()
	if err := site.Bytes("/", []byte("root")); err != nil {
		t.Fatal(err)
	}
	if err := site.Bytes("/en/blog", []byte("blog")); err != nil {
		t.Fatal(err)
	}
	bundle, err := site.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := bundle.WriteDir(dir); err != nil {
		t.Fatal(err)
	}
	rootHTML, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil || string(rootHTML) != "root" {
		t.Fatalf("root export: %q %v", rootHTML, err)
	}
	blogHTML, err := os.ReadFile(filepath.Join(dir, "en", "blog", "index.html"))
	if err != nil || string(blogHTML) != "blog" {
		t.Fatalf("nested export: %q %v", blogHTML, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "index.html.gz")); err != nil {
		t.Fatalf("gzip sidecar: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "en", "blog", "index.html.gz")); err != nil {
		t.Fatalf("nested gzip sidecar: %v", err)
	}

	if err := bundle.WriteDir(""); err == nil {
		t.Fatal("empty dir must fail")
	}

	if _, err := diskRel("/../escape"); err == nil {
		t.Fatal("diskRel must reject parent routes")
	}
	root := t.TempDir()
	if err := contain(root, filepath.Join(root, "..", "escape.html")); err == nil {
		t.Fatal("contain must reject escape")
	}

	plain := New(WithGzipSidecars(false))
	if err := plain.Bytes("/", []byte("root")); err != nil {
		t.Fatal(err)
	}
	plainBundle, err := plain.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	plainDir := t.TempDir()
	if err := plainBundle.WriteDir(plainDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(plainDir, "index.html.gz")); !os.IsNotExist(err) {
		t.Fatalf("sidecar should be omitted: %v", err)
	}
}

func TestWriteDirRejectsSymlinkEscape(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	root := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "en")); err != nil {
		t.Fatal(err)
	}
	site := New()
	if err := site.Bytes("/en/blog", []byte("blog")); err != nil {
		t.Fatal(err)
	}
	bundle, err := site.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := bundle.WriteDir(root); err == nil {
		t.Fatal("expected symlink escape to fail")
	}
	if _, err := os.Stat(filepath.Join(outside, "blog", "index.html")); !os.IsNotExist(err) {
		t.Fatal("escaped write landed outside the output directory")
	}
}

func TestPackerAliasAndEmptyBundle(t *testing.T) {
	t.Parallel()
	packer := NewPacker()
	if err := packer.Bytes("/", []byte("ok")); err != nil {
		t.Fatal(err)
	}
	bundle, err := packer.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := bundle.Page("/"); !ok {
		t.Fatal("packer build missing page")
	}

	empty, err := New().Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Routes()) != 0 {
		t.Fatalf("empty routes: %v", empty.Routes())
	}
	rec := httptest.NewRecorder()
	empty.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("empty handler: %d", rec.Code)
	}
}

func TestNilBundleHandler(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	(*Bundle)(nil).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("nil handler: %d", rec.Code)
	}
}

func TestWriteDirRejectsLeafSymlink(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.html")
	if err := os.WriteFile(secret, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(secret, filepath.Join(root, "index.html")); err != nil {
		t.Fatal(err)
	}
	site := New()
	if err := site.Bytes("/", []byte("root")); err != nil {
		t.Fatal(err)
	}
	bundle, err := site.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := bundle.WriteDir(root); err == nil {
		t.Fatal("expected leaf symlink to fail")
	}
	got, err := os.ReadFile(secret)
	if err != nil || string(got) != "keep" {
		t.Fatalf("symlink target overwritten: %q %v", got, err)
	}
}

func TestETagMatch(t *testing.T) {
	t.Parallel()
	etag := `"abc"`
	if !etagMatch(`"abc"`, etag) || !etagMatch(`W/"abc"`, etag) || !etagMatch(`"zzz", "abc"`, etag) || !etagMatch("*", etag) {
		t.Fatal("expected matches")
	}
	if etagMatch(`"zzz"`, etag) || etagMatch("", etag) {
		t.Fatal("unexpected match")
	}
}
