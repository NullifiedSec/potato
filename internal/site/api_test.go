package site

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NullifiedSec/potato/internal/api"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/privacy"
)

func TestAPI(t *testing.T) {
	start := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start.Add(-time.Second)
	h := newServiceWithBundle(slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return now }, "", compiledContent(), true, []byte("/* test fixture */"), testApp())
	get := func(method, path string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Robots-Tag") != "noindex" || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%s %s: %d %+v", method, path, w.Code, w.Header())
		}
		if status >= 400 && status != 406 {
			var p api.Problem
			if w.Header().Get("Content-Type") != "application/problem+json" || json.Unmarshal(w.Body.Bytes(), &p) != nil || p.Status != status || p.Type != "about:blank" {
				t.Fatal("invalid problem", w.Body.String())
			}
		}
		return w
	}
	for _, mode := range privacy.Modes() {
		base := privacy.Path(mode, "/api/v1")
		w := get("GET", base+"/en/articles?limit=1", 200)
		var p api.Page
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || len(p.Items) != 1 || !strings.HasPrefix(p.Next, base+"/") || !strings.HasPrefix(p.Items[0].URL, privacy.Path(mode, "/en/blog/")) {
			t.Fatal("invalid page", p, err)
		}
		get("GET", p.Next, 200)
		get("GET", base+"/locales", 200)
		get("GET", base+"/ar/search?q=123", 200)
		get("GET", base+"/en/articles/draft-fixture", 404)
		get("GET", base+"/en/articles/scheduled-fixture", 404)
		get("GET", base+"/xx/articles", 404)
		get("GET", base+"/en/articles?limit=51", 400)
		get("GET", base+"/en/articles?offset=-1", 400)
		get("GET", base+"/en/articles?limit=1&limit=2", 400)
		get("GET", base+"/en/articles?unknown=secret", 400)
		get("GET", base+"/en/search", 400)
		get("GET", base+"/en/search?q=%FF", 400)
		get("GET", base+"/en/search?q=%ZZ", 400)
		get("GET", base+"/en/articles?"+strings.Repeat("x", 4100), 414)
		get("GET", base+"/unknown", 404)
		w = get("POST", base+"/en/articles", 405)
		if w.Header().Get("Allow") != "GET, HEAD" {
			t.Fatal("missing Allow")
		}
		w = get("GET", base+"/en/articles/engine-fixture", 200)
		for _, key := range []string{`"variants"`, `"media"`, `"index"`, `"window"`, `"status"`} {
			if strings.Contains(w.Body.String(), key) {
				t.Fatal("internal fields exposed")
			}
		}
		head := get("HEAD", base+"/en/articles/engine-fixture", 200)
		if head.Body.Len() != 0 || head.Header().Get("Content-Length") != w.Header().Get("Content-Length") {
			t.Fatal("HEAD mismatch")
		}
		var spec map[string]any
		if err := json.Unmarshal(get("GET", base+"/openapi.json", 200).Body.Bytes(), &spec); err != nil || spec["openapi"] != "3.1.0" {
			t.Fatal("spec invalid")
		}
		if mode == privacy.Standard {
			get("GET", base+"/docs", 200)
		} else {
			get("GET", base+"/docs", 404)
			get("GET", base+"/docs/scalar.js", 404)
		}
	}
	now = start
	get("GET", "/api/v1/en/articles/scheduled-fixture", 200)
	get("GET", "/api/v1/bn/articles/scheduled-fixture", 404)
	now = start.Add(24 * time.Hour)
	get("GET", "/api/v1/bn/articles/scheduled-fixture", 200)
	now = time.Date(2099, 2, 1, 0, 0, 0, 0, time.UTC)
	get("GET", "/api/v1/en/articles/scheduled-fixture", 404)
	r := httptest.NewRequest("GET", "/api/v1/locales", nil)
	r.Header.Set("Accept-Encoding", "gzip,identity;q=0")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 406 || w.Body.Len() != 0 {
		t.Fatal("unacceptable encoding")
	}
	r = httptest.NewRequest("GET", "/strict/api/v1/locales", strings.NewReader("body"))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 400 || w.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatal("body policy")
	}
}

func TestAPIVisibilityAndDefault(t *testing.T) {
	b := &content.Bundle{Entries: []content.Entry{
		{ID: "public", Locale: "en", Status: content.Published, Indexable: true, Title: "Public"},
		{ID: "unlisted", Locale: "en", Status: content.Unlisted, Indexable: true, Title: "Unlisted"},
		{ID: "noindex", Locale: "en", Status: content.Published, Title: "Noindex"},
		{ID: "draft", Locale: "en", Status: content.Draft, Indexable: true, Title: "Draft"},
	}}
	h := newServiceWithBundle(slog.New(slog.NewTextHandler(io.Discard, nil)), time.Now, "", b, true, nil, testApp())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/en/articles", nil))
	var p api.Page
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || len(p.Items) != 1 || p.Items[0].ID != "public" {
		t.Fatal("list leaked excluded articles")
	}
	for _, id := range []string{"unlisted", "noindex"} {
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/en/articles/"+id, nil))
		if w.Code != 200 {
			t.Fatal("visible direct article unavailable")
		}
	}
	w = httptest.NewRecorder()
	testHandler().ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/locales", nil))
	if w.Code != 404 {
		t.Fatal("API enabled by default")
	}
}
