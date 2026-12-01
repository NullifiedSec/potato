package site

import (
	"bytes"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/site/assets"
)

func TestBrotliDelivery(t *testing.T) {
	h := testHandler()
	get := func(method, path, accept, etag string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Accept-Encoding", accept)
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, mode := range privacy.Modes() {
		for _, p := range delivery.Profiles() {
			for _, path := range []string{"/", "/en/blog/engine-fixture", "/bn/blog/engine-fixture"} {
				url := privacy.Path(mode, path) + "?view=" + string(p)
				identity := get("GET", url, "identity", "")
				encoded := get("GET", url, "br, identity;q=0", "")
				if encoded.Code != 200 || encoded.Header().Get("Content-Encoding") != "br" || encoded.Header().Get("Cache-Control") != "no-store" || !strings.Contains(strings.Join(encoded.Header().Values("Vary"), ","), "Accept-Encoding") {
					t.Fatalf("bad Brotli response: %s %+v", url, encoded.Header())
				}
				body, err := io.ReadAll(brotli.NewReader(bytes.NewReader(encoded.Body.Bytes())))
				if err != nil || !bytes.Equal(body, identity.Body.Bytes()) {
					t.Fatal("Brotli representation mismatch")
				}
				head := get("HEAD", url, "br, identity;q=0", "")
				if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Length") != encoded.Header().Get("Content-Length") {
					t.Fatal("bad Brotli HEAD")
				}
			}
		}
		for _, id := range []string{"draft-fixture", "scheduled-fixture"} {
			w := get("GET", privacy.Path(mode, "/en/blog/"+id), "br, identity;q=0", "")
			if w.Code != 404 || w.Header().Get("Content-Encoding") != "" {
				t.Fatal("unpublished content leaked")
			}
		}
		css := privacy.Path(mode, assets.URL("base.css"))
		encoded := get("GET", css, "br, identity;q=0", "")
		plain := get("GET", css, "identity", "")
		gz := get("GET", css, "gzip, identity;q=0", "")
		decoded, err := io.ReadAll(brotli.NewReader(bytes.NewReader(encoded.Body.Bytes())))
		if encoded.Code != 200 || err != nil || !bytes.Equal(decoded, plain.Body.Bytes()) {
			t.Fatal("bad CSS Brotli")
		}
		tag := encoded.Header().Get("ETag")
		if mode == privacy.Strict {
			if tag != "" || encoded.Header().Get("Cache-Control") != "no-store" || get("GET", css, "br", "*").Code != 200 {
				t.Fatal("strict CSS cache regression")
			}
		} else {
			if tag == "" || tag == plain.Header().Get("ETag") || tag == gz.Header().Get("ETag") || get("GET", css, "br, identity;q=0", tag).Code != 304 || get("GET", css, "gzip, identity;q=0", tag).Code != 200 {
				t.Fatal("Brotli conditional isolation failed")
			}
		}
	}
	if get("GET", "/demo/ssr", "br, identity;q=0", "").Code != 406 {
		t.Fatal("dynamic advertised unavailable Brotli")
	}
	if get("GET", "/", "br;q=0, gzip;q=0, identity;q=0", "").Code != 406 {
		t.Fatal("excluded coding served")
	}
}
