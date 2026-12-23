package site

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestContentRoutes(t *testing.T) {
	start := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start.Add(-time.Nanosecond)
	h := newHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return now }, testApp())
	get := func(path string, code int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: got %d", path, w.Code)
		}
		return w
	}
	for _, p := range []string{"terminal", "lightweight", "enhanced"} {
		w := get("/en/blog/engine-fixture?view="+p, 200)
		if !strings.Contains(w.Body.String(), "<strong>Bold</strong>") || w.Header().Get("X-Presentation") != p {
			t.Fatal("bad article variant")
		}
	}
	w := get("/bn/blog/engine-fixture", 200)
	if w.Header().Get("Content-Language") != "bn" || !strings.Contains(w.Body.String(), `<html lang="bn" dir="ltr">`) {
		t.Fatal("missing locale")
	}
	if !strings.Contains(get("/bn/search?q="+url.QueryEscape("বাংলা"), 200).Body.String(), "/bn/blog/engine-fixture") {
		t.Fatal("Bengali search failed")
	}
	if !strings.Contains(get("/en/search?q=markdown", 200).Body.String(), "/en/blog/engine-fixture") {
		t.Fatal("English search failed")
	}
	get("/en/blog/draft-fixture", 404)
	get("/xx/blog", 404)
	get("/en/blog/scheduled-fixture", 404)
	get("/bn/blog/scheduled-fixture", 404)
	for _, path := range []string{"/en/blog", "/en/search?q=futurepublicationfixture"} {
		if strings.Contains(get(path, 200).Body.String(), "scheduled-fixture") {
			t.Fatal("scheduled content leaked")
		}
	}
	now = start
	get("/en/blog/scheduled-fixture", 200)
	get("/bn/blog/scheduled-fixture", 404)
	if !strings.Contains(get("/en/search?q=futurepublicationfixture", 200).Body.String(), "scheduled-fixture") {
		t.Fatal("publication search transition failed")
	}
	now = start.Add(24 * time.Hour)
	get("/bn/blog/scheduled-fixture", 200)
	now = time.Date(2099, 2, 1, 0, 0, 0, 0, time.UTC)
	get("/en/blog/scheduled-fixture", 404)
	get("/bn/blog/scheduled-fixture", 404)
	if strings.Contains(get("/en/blog", 200).Body.String(), "scheduled-fixture") {
		t.Fatal("expired content leaked")
	}
	get("/en/search?q="+strings.Repeat("x", 257), 400)
	w = get("/en/search?q="+url.QueryEscape("<script>alert(1)</script>"), 200)
	if strings.Contains(w.Body.String(), "<script>") {
		t.Fatal("query escaped incorrectly")
	}
}

func TestContentBundleAndEncoding(t *testing.T) {
	b := compiledContent()
	for _, locale := range []string{"en", "bn"} {
		if _, ok := b.Find(locale, "engine-fixture", time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)); !ok {
			t.Fatalf("missing %s fixture", locale)
		}
	}
	for _, e := range b.Entries {
		if e.ID == "draft-fixture" {
			t.Fatal("draft embedded")
		}
		for _, v := range e.Variants {
			if !bytes.Equal(decompress(t, v.Gzip), v.HTML) {
				t.Fatal("bad compressed content")
			}
			if bytes.Contains(v.HTML, []byte("Draftartifactexclusionmarker")) {
				t.Fatal("draft body embedded")
			}
		}
	}
	if _, ok := b.Index["en"]["draftartifactexclusionmarker"]; ok {
		t.Fatal("draft indexed")
	}
	h := testHandler()
	r := httptest.NewRequest(http.MethodGet, "/en/blog/engine-fixture", nil)
	r.Header.Set("Accept-Encoding", "gzip, identity;q=0")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" || !bytes.Contains(decompress(t, w.Body.Bytes()), []byte("Engine content fixture")) {
		t.Fatal("bad article gzip response")
	}
}
