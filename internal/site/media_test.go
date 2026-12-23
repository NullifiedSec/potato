package site

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NullifiedSec/potato/internal/assets"
)

func TestPublicationAwareMedia(t *testing.T) {
	b := compiledContent()
	start := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start.Add(-time.Nanosecond)
	h := newHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return now }, testApp())
	req := func(method, path, encoding string, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		if encoding != "" {
			r.Header.Set("Accept-Encoding", encoding)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: got %d want %d", method, path, w.Code, code)
		}
		return w
	}
	for _, e := range b.Entries {
		if e.ID != "engine-fixture" && e.ID != "scheduled-fixture" {
			continue
		}
		if e.Locale == "bn" && e.ID == "engine-fixture" {
			continue
		}
		if len(e.Media) != 1 {
			t.Fatalf("missing media fixture for %s/%s", e.Locale, e.ID)
		}
		for key, a := range e.Media {
			now = start.Add(-time.Nanosecond)
			path := e.URL() + "/assets/" + key
			if !strings.HasPrefix(key, fmt.Sprintf("%x/", sha256.Sum256(a.Data))) {
				t.Fatal("wrong fingerprint")
			}
			if e.ID == "scheduled-fixture" {
				req("GET", path, "", 404)
				req("HEAD", path, "", 404)
				now = start
				if e.Locale == "bn" {
					req("GET", path, "", 404)
					now = start.Add(24 * time.Hour)
				}
			}
			w := req("GET", path, "", 200)
			if !bytes.Equal(w.Body.Bytes(), a.Data) || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Robots-Tag") != "noindex" {
				t.Fatal("invalid image response")
			}
			if req("HEAD", path, "", 200).Body.Len() != 0 {
				t.Fatal("HEAD returned body")
			}
			req("GET", path, "gzip, identity;q=0", 406)
			req("GET", e.URL()+"/assets/wrong/potato.png", "", 404)
			req("GET", "/en/blog/draft-fixture/assets/"+key, "", 404)
			if e.ID == "scheduled-fixture" {
				now = time.Date(2099, 2, 1, 0, 0, 0, 0, time.UTC)
				req("GET", path, "", 404)
			}
		}
	}
}

func TestFingerprintedStylesheet(t *testing.T) {
	h := testHandler()
	for _, name := range assets.Names() {
		path := assets.URL(name)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), assets.Bytes(name)) {
			t.Fatal("stylesheet mismatch")
		}
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/assets/wrong/"+name, nil))
		if w.Code != 404 {
			t.Fatal("invalid hash accepted")
		}
	}
}
