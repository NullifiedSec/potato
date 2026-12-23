package assets

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestFingerprintURLAndLookup(t *testing.T) {
	css := []byte("body{margin:0}")
	js := []byte("console.log(1)")
	fsys := fstest.MapFS{
		"app.css":         {Data: css},
		"js/app.js":       {Data: js},
		"nested/logo.bin": {Data: []byte{0x00, 0x01, 0x02}},
	}
	b, err := New(fsys)
	if err != nil {
		t.Fatal(err)
	}

	cssHash := sha256Hex(css)
	jsHash := sha256Hex(js)
	wantCSS := "/assets/app." + cssHash[:HashLength] + ".css"
	wantJS := "/assets/js/app." + jsHash[:HashLength] + ".js"
	if got := b.URL("app.css"); got != wantCSS {
		t.Fatalf("css url: %s", got)
	}
	if got := b.URL("/js/app.js"); got != wantJS {
		t.Fatalf("js url: %s", got)
	}
	if b.URL("missing.css") != "" {
		t.Fatal("missing url")
	}

	asset, ok := b.Lookup("app.css")
	if !ok || asset.URL != wantCSS || asset.Hash != cssHash || asset.Size != len(css) || asset.Path != "app.css" {
		t.Fatalf("lookup: %+v %v", asset, ok)
	}
	if asset.ContentType == "" {
		t.Fatal("empty content type")
	}
	hash, ok := b.Hash("js/app.js")
	if !ok || hash != jsHash {
		t.Fatalf("hash: %s %v", hash, ok)
	}
	if _, ok := b.Hash("nope"); ok {
		t.Fatal("missing hash")
	}

	again, err := New(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if again.URL("app.css") != b.URL("app.css") || again.URL("js/app.js") != b.URL("js/app.js") {
		t.Fatal("fingerprints were not deterministic")
	}
}

func TestCustomPrefixAndRootPrefix(t *testing.T) {
	fsys := fstest.MapFS{"app.css": {Data: []byte("a{b:c}")}}
	b, err := New(fsys, WithPrefix("/static"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(b.URL("app.css"), "/static/app.") || !strings.HasSuffix(b.URL("app.css"), ".css") {
		t.Fatalf("prefix url: %s", b.URL("app.css"))
	}
	root, err := New(fsys, WithPrefix("/"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(root.URL("app.css"), "/app.") {
		t.Fatalf("root url: %s", root.URL("app.css"))
	}
}

func TestHandlerServesFingerprintedGETAndHEAD(t *testing.T) {
	body := []byte("body{color:red}")
	b := mustBundle(t, fstest.MapFS{"app.css": {Data: body}})
	url := b.URL("app.css")
	hash, _ := b.Hash("app.css")

	get := serve(b, http.MethodGet, url, nil)
	if get.Code != 200 || !bytes.Equal(get.Body.Bytes(), body) {
		t.Fatalf("get: %d %q", get.Code, get.Body.Bytes())
	}
	if get.Header().Get("Cache-Control") != immutableCache {
		t.Fatalf("cache: %s", get.Header().Get("Cache-Control"))
	}
	if get.Header().Get("ETag") != `"`+hash+`"` {
		t.Fatalf("etag: %s", get.Header().Get("ETag"))
	}
	if get.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("nosniff")
	}
	if get.Header().Get("Content-Type") == "" {
		t.Fatal("content type")
	}
	if get.Header().Get("Content-Length") != itoa(len(body)) {
		t.Fatalf("length: %s", get.Header().Get("Content-Length"))
	}

	head := serve(b, http.MethodHead, url, nil)
	if head.Code != 200 || head.Body.Len() != 0 {
		t.Fatalf("head: %d %q", head.Code, head.Body.Bytes())
	}
	if head.Header().Get("ETag") != get.Header().Get("ETag") || head.Header().Get("Content-Length") != get.Header().Get("Content-Length") {
		t.Fatalf("head headers: %v", head.Header())
	}
}

func TestConditionalAndMethodPolicy(t *testing.T) {
	b := mustBundle(t, fstest.MapFS{"app.css": {Data: []byte("h1{margin:0}")}})
	url := b.URL("app.css")
	hash, _ := b.Hash("app.css")
	etag := `"` + hash + `"`

	matched := serve(b, http.MethodGet, url, http.Header{"If-None-Match": {etag}})
	if matched.Code != http.StatusNotModified || matched.Body.Len() != 0 {
		t.Fatalf("304: %d %q", matched.Code, matched.Body.Bytes())
	}
	if matched.Header().Get("ETag") != etag || matched.Header().Get("Cache-Control") != immutableCache {
		t.Fatalf("304 headers: %v", matched.Header())
	}

	weak := serve(b, http.MethodGet, url, http.Header{"If-None-Match": {`W/` + etag}})
	if weak.Code != http.StatusNotModified {
		t.Fatalf("weak match: %d", weak.Code)
	}
	star := serve(b, http.MethodGet, url, http.Header{"If-None-Match": {"*"}})
	if star.Code != http.StatusNotModified {
		t.Fatalf("star match: %d", star.Code)
	}
	miss := serve(b, http.MethodGet, url, http.Header{"If-None-Match": {`"deadbeef"`}})
	if miss.Code != 200 {
		t.Fatalf("etag miss: %d", miss.Code)
	}

	post := serve(b, http.MethodPost, url, nil)
	if post.Code != http.StatusMethodNotAllowed || post.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("post: %d allow=%s", post.Code, post.Header().Get("Allow"))
	}
}

func TestRejectsUnknownUnhashedTraversalAndNull(t *testing.T) {
	b := mustBundle(t, fstest.MapFS{"app.css": {Data: []byte("x{}")}})
	url := b.URL("app.css")
	cases := []string{
		"/assets/app.css",
		"/assets/missing.css",
		"/assets/",
		"/other" + url,
		"/assets/../app.css",
		"/assets/foo/../../etc/passwd",
		"/assets/%2e%2e/app.css",
	}
	for _, path := range cases {
		rec := serve(b, http.MethodGet, path, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", path, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, url, nil)
	req.URL.Path = "/assets/app.css\x00.png"
	rec := httptest.NewRecorder()
	b.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("null byte: %d", rec.Code)
	}
}

func TestUnhashedServingIsOptIn(t *testing.T) {
	body := []byte("plain{}")
	fsys := fstest.MapFS{"app.css": {Data: body}}
	closed := mustBundle(t, fsys)
	if rec := serve(closed, http.MethodGet, "/assets/app.css", nil); rec.Code != 404 {
		t.Fatalf("default unhashed: %d", rec.Code)
	}
	open, err := New(fsys, WithUnhashed())
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(open, http.MethodGet, "/assets/app.css", nil)
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatalf("unhashed: %d %q", rec.Code, rec.Body.Bytes())
	}
	if rec.Header().Get("Cache-Control") != unhashedCache {
		t.Fatalf("unhashed cache: %s", rec.Header().Get("Cache-Control"))
	}
	finger := serve(open, http.MethodGet, open.URL("app.css"), nil)
	if finger.Code != 200 || finger.Header().Get("Cache-Control") != immutableCache {
		t.Fatalf("fingerprinted still immutable: %d %s", finger.Code, finger.Header().Get("Cache-Control"))
	}
}

func TestGzipNegotiationAndDistinctETags(t *testing.T) {
	body := bytes.Repeat([]byte("body{color:#123456}"), 40)
	b, err := New(fstest.MapFS{"app.css": {Data: body}}, WithGzip())
	if err != nil {
		t.Fatal(err)
	}
	url := b.URL("app.css")
	plain := serve(b, http.MethodGet, url, nil)
	if plain.Code != 200 || !bytes.Equal(plain.Body.Bytes(), body) {
		t.Fatalf("identity: %d", plain.Code)
	}
	if !strings.Contains(strings.Join(plain.Header().Values("Vary"), ","), "Accept-Encoding") {
		t.Fatalf("vary: %v", plain.Header().Values("Vary"))
	}

	gz := serve(b, http.MethodGet, url, http.Header{"Accept-Encoding": {"gzip"}})
	if gz.Code != 200 || gz.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip: %d enc=%s", gz.Code, gz.Header().Get("Content-Encoding"))
	}
	if bytes.Equal(gz.Body.Bytes(), body) {
		t.Fatal("gzip body was identity")
	}
	if got := gunzip(t, gz.Body.Bytes()); !bytes.Equal(got, body) {
		t.Fatal("gzip payload mismatch")
	}
	if gz.Header().Get("ETag") == "" || gz.Header().Get("ETag") == plain.Header().Get("ETag") {
		t.Fatalf("gzip etag: %s identity %s", gz.Header().Get("ETag"), plain.Header().Get("ETag"))
	}

	notMod := serve(b, http.MethodGet, url, http.Header{
		"Accept-Encoding": {"gzip"},
		"If-None-Match":   {gz.Header().Get("ETag")},
	})
	if notMod.Code != http.StatusNotModified {
		t.Fatalf("gzip 304: %d", notMod.Code)
	}
	cross := serve(b, http.MethodGet, url, http.Header{
		"Accept-Encoding": {"gzip"},
		"If-None-Match":   {plain.Header().Get("ETag")},
	})
	if cross.Code != 200 {
		t.Fatalf("identity etag must not match gzip: %d", cross.Code)
	}

	denied := serve(b, http.MethodGet, url, http.Header{"Accept-Encoding": {"gzip;q=0, identity;q=0"}})
	if denied.Code != http.StatusNotAcceptable {
		t.Fatalf("406: %d", denied.Code)
	}
	ident := serve(b, http.MethodGet, url, http.Header{"Accept-Encoding": {"gzip;q=0"}})
	if ident.Code != 200 || ident.Header().Get("Content-Encoding") != "" || !bytes.Equal(ident.Body.Bytes(), body) {
		t.Fatalf("gzip excluded: %d enc=%s", ident.Code, ident.Header().Get("Content-Encoding"))
	}

	head := serve(b, http.MethodHead, url, http.Header{"Accept-Encoding": {"gzip"}})
	if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip head: %d %q enc=%s", head.Code, head.Body.Bytes(), head.Header().Get("Content-Encoding"))
	}
}

func TestBinaryAssetsSkipGzip(t *testing.T) {
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01}
	b, err := New(fstest.MapFS{"logo.png": {Data: png}}, WithGzip())
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(b, http.MethodGet, b.URL("logo.png"), http.Header{"Accept-Encoding": {"gzip"}})
	if rec.Code != 200 || rec.Header().Get("Content-Encoding") != "" || !bytes.Equal(rec.Body.Bytes(), png) {
		t.Fatalf("png: %d enc=%s", rec.Code, rec.Header().Get("Content-Encoding"))
	}
}

func TestDetectContentTypeFallback(t *testing.T) {
	html := []byte("<!DOCTYPE html><html><body>ok</body></html>")
	b := mustBundle(t, fstest.MapFS{"snippet.unknownext": {Data: html}})
	asset, ok := b.Lookup("snippet.unknownext")
	if !ok || !strings.Contains(asset.ContentType, "text/html") {
		t.Fatalf("detect: %+v %v", asset, ok)
	}
}

func TestDirFSAndCopiedBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.css")
	if err := os.WriteFile(path, []byte("one{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := New(os.DirFS(dir))
	if err != nil {
		t.Fatal(err)
	}
	url := b.URL("app.css")
	if err := os.WriteFile(path, []byte("two{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := serve(b, http.MethodGet, url, nil)
	if rec.Code != 200 || rec.Body.String() != "one{}" {
		t.Fatalf("copied bytes: %d %q", rec.Code, rec.Body.String())
	}
}

func TestConstructionErrors(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("nil fs")
	}
	if _, err := New(fstest.MapFS{}, nil); err == nil {
		t.Fatal("nil option")
	}
	if _, err := New(fstest.MapFS{}, WithPrefix("assets")); err == nil {
		t.Fatal("relative prefix")
	}
	if _, err := New(fstest.MapFS{}, WithPrefix("/assets/../x")); err == nil {
		t.Fatal("dotdot prefix")
	}
	if _, err := New(fstest.MapFS{"app.css": {Data: []byte("x")}}, WithMaxFileBytes(0)); err == nil {
		t.Fatal("zero max")
	}
	if _, err := New(fstest.MapFS{"big.css": {Data: []byte("abcdef")}}, WithMaxFileBytes(3)); err == nil {
		t.Fatal("oversize")
	}
	empty, err := New(fstest.MapFS{})
	if err != nil {
		t.Fatal(err)
	}
	if rec := serve(empty, http.MethodGet, "/assets/app.css", nil); rec.Code != 404 {
		t.Fatalf("empty bundle: %d", rec.Code)
	}
}

func TestWithCacheControlOverridesFingerprintedAndUnhashed(t *testing.T) {
	body := []byte("strict{}")
	fsys := fstest.MapFS{"app.css": {Data: body}}

	def, err := New(fsys, WithUnhashed(), WithCacheControl(""))
	if err != nil {
		t.Fatal(err)
	}
	if rec := serve(def, http.MethodGet, def.URL("app.css"), nil); rec.Header().Get("Cache-Control") != immutableCache {
		t.Fatalf("empty cache keeps default: %s", rec.Header().Get("Cache-Control"))
	}
	if rec := serve(def, http.MethodGet, "/assets/app.css", nil); rec.Header().Get("Cache-Control") != unhashedCache {
		t.Fatalf("empty cache keeps unhashed no-store: %s", rec.Header().Get("Cache-Control"))
	}

	strict, err := New(fsys, WithUnhashed(), WithCacheControl("no-store"))
	if err != nil {
		t.Fatal(err)
	}
	finger := serve(strict, http.MethodGet, strict.URL("app.css"), nil)
	if finger.Code != 200 || finger.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("fingerprinted no-store: %d %s", finger.Code, finger.Header().Get("Cache-Control"))
	}
	alias := serve(strict, http.MethodGet, "/assets/app.css", nil)
	if alias.Code != 200 || alias.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unhashed no-store: %d %s", alias.Code, alias.Header().Get("Cache-Control"))
	}

	custom, err := New(fsys, WithUnhashed(), WithCacheControl("private, max-age=60"))
	if err != nil {
		t.Fatal(err)
	}
	if rec := serve(custom, http.MethodGet, custom.URL("app.css"), nil); rec.Header().Get("Cache-Control") != "private, max-age=60" {
		t.Fatalf("custom fingerprinted: %s", rec.Header().Get("Cache-Control"))
	}
	if rec := serve(custom, http.MethodGet, "/assets/app.css", nil); rec.Header().Get("Cache-Control") != "private, max-age=60" {
		t.Fatalf("custom unhashed: %s", rec.Header().Get("Cache-Control"))
	}
}

func TestWithCacheControlRejectsCRLF(t *testing.T) {
	fsys := fstest.MapFS{"app.css": {Data: []byte("x{}")}}
	for _, value := range []string{"no-store\r\nX-Injected: 1", "no-store\n", "no-store\r"} {
		if _, err := New(fsys, WithCacheControl(value)); err == nil {
			t.Fatalf("accepted cache-control %q", value)
		}
	}
}

func TestWithSubDirEmbedStyleFS(t *testing.T) {
	css := []byte("body{margin:0}")
	fsys := fstest.MapFS{
		"assets/base.css": {Data: css},
		"assets/app.js":   {Data: []byte("console.log(1)")},
		"readme.txt":      {Data: []byte("ignore")},
	}
	plain, err := New(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(plain.URL("assets/base.css"), "/assets/assets/base.") {
		t.Fatalf("nested url without subdir: %s", plain.URL("assets/base.css"))
	}

	b, err := New(fsys, WithSubDir("assets"))
	if err != nil {
		t.Fatal(err)
	}
	want := "/assets/base." + sha256Hex(css)[:HashLength] + ".css"
	if got := b.URL("base.css"); got != want {
		t.Fatalf("subdir url: %s", got)
	}
	if b.URL("assets/base.css") != "" || b.URL("readme.txt") != "" {
		t.Fatal("subdir leaked parent paths")
	}
	if rec := serve(b, http.MethodGet, want, nil); rec.Code != 200 || rec.Body.String() != string(css) {
		t.Fatalf("subdir serve: %d %q", rec.Code, rec.Body.String())
	}

	noop, err := New(fstest.MapFS{"app.css": {Data: css}}, WithSubDir(""), WithSubDir("."))
	if err != nil {
		t.Fatal(err)
	}
	if noop.URL("app.css") == "" {
		t.Fatal("empty or dot subdir changed the root")
	}
}

func TestWithSubDirRejectsInvalidMissingAndTraversal(t *testing.T) {
	fsys := fstest.MapFS{
		"assets/base.css": {Data: []byte("x{}")},
		"file.css":        {Data: []byte("y{}")},
	}
	for _, dir := range []string{"..", "../assets", "assets/..", "/assets", "assets/", "missing", "file.css", "assets\\css"} {
		if _, err := New(fsys, WithSubDir(dir)); err == nil {
			t.Fatalf("accepted subdir %q", dir)
		}
	}
}

func TestDotfileFingerprint(t *testing.T) {
	b := mustBundle(t, fstest.MapFS{".keep": {Data: []byte("keep")}})
	url := b.URL(".keep")
	if !strings.HasPrefix(url, "/assets/.keep.") {
		t.Fatalf("dotfile url: %s", url)
	}
	if rec := serve(b, http.MethodGet, url, nil); rec.Code != 200 || rec.Body.String() != "keep" {
		t.Fatalf("dotfile serve: %d %q", rec.Code, rec.Body.String())
	}
}

func TestRangeAndIfRangeStillServeFullBody(t *testing.T) {
	body := []byte("body{color:blue}")
	b := mustBundle(t, fstest.MapFS{"app.css": {Data: body}})
	url := b.URL("app.css")

	plain := serve(b, http.MethodGet, url, nil)
	if plain.Code != 200 || !bytes.Equal(plain.Body.Bytes(), body) {
		t.Fatalf("plain: %d %q", plain.Code, plain.Body.Bytes())
	}

	ranged := serve(b, http.MethodGet, url, http.Header{"Range": {"bytes=0-3"}})
	if ranged.Code != 200 || !bytes.Equal(ranged.Body.Bytes(), body) {
		t.Fatalf("range stripped: %d %q", ranged.Code, ranged.Body.Bytes())
	}
	if ranged.Header().Get("Content-Range") != "" {
		t.Fatalf("range honored: %s", ranged.Header().Get("Content-Range"))
	}

	ifRange := serve(b, http.MethodGet, url, http.Header{
		"Range":    {"bytes=0-3"},
		"If-Range": {plain.Header().Get("ETag")},
	})
	if ifRange.Code != 200 || !bytes.Equal(ifRange.Body.Bytes(), body) {
		t.Fatalf("if-range stripped: %d %q", ifRange.Code, ifRange.Body.Bytes())
	}
}

func TestConcurrentHandler(t *testing.T) {
	b := mustBundle(t, fstest.MapFS{"app.css": {Data: []byte("race{}")}})
	url := b.URL("app.css")
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			for j := 0; j < 50; j++ {
				rec := serve(b, http.MethodGet, url, nil)
				if rec.Code != 200 {
					t.Errorf("concurrent: %d", rec.Code)
					return
				}
			}
		}()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
}

func mustBundle(t *testing.T, fsys fs.FS) *Bundle {
	t.Helper()
	b, err := New(fsys)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func serve(b *Bundle, method, path string, header http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	rec := httptest.NewRecorder()
	b.Handler().ServeHTTP(rec, req)
	return rec
}

func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func gunzip(t *testing.T, body []byte) []byte {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
