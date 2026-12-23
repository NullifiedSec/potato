package site

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/privacy"
)

const testOrigin = "https://example.test"

func TestDiscoveryVisibility(t *testing.T) {
	start := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start.Add(-time.Second)
	h := newServiceWithOrigin(slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return now }, testOrigin, testApp())
	get := func(method, path string, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.Host = "attacker.invalid"
		r.Header.Set("X-Forwarded-Host", "evil.invalid")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d want %d", path, w.Code, code)
		}
		if strings.Contains(w.Body.String(), "attacker.invalid") || strings.Contains(strings.Join(w.Header().Values("Link"), ","), "evil.invalid") {
			t.Fatal("untrusted origin")
		}
		return w
	}
	sitemapURLs := func() map[string]bool {
		w := get("GET", "/sitemap.xml", 200)
		var doc sitemap
		if err := xml.Unmarshal(w.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.XMLName.Space != "http://www.sitemaps.org/schemas/sitemap/0.9" {
			t.Fatal("sitemap namespace")
		}
		found := map[string]bool{}
		for _, u := range doc.URLs {
			found[u.Loc] = true
		}
		return found
	}
	assertFeed := func(locale, id string, want bool) {
		t.Helper()
		path := "/" + locale + "/blog/" + id
		for _, suffix := range []string{"/rss.xml", "/feed.xml"} {
			w := get("GET", "/"+locale+suffix, 200)
			if err := xml.Unmarshal(w.Body.Bytes(), new(anyXML)); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(w.Body.String(), testOrigin+path) != want {
				t.Fatalf("%s visibility mismatch for %s", suffix, id)
			}
			if strings.Contains(w.Body.String(), "draft-fixture") {
				t.Fatal("draft leaked")
			}
		}
	}
	urls := sitemapURLs()
	if !urls[testOrigin+"/ar/blog/engine-fixture"] || urls[testOrigin+"/en/blog/scheduled-fixture"] || urls[testOrigin+"/bn/blog/scheduled-fixture"] || urls[testOrigin+"/en/blog/draft-fixture"] {
		t.Fatal("initial sitemap visibility")
	}
	assertFeed("en", "engine-fixture", true)
	assertFeed("en", "scheduled-fixture", false)
	assertFeed("bn", "scheduled-fixture", false)
	w := get("GET", "/en/blog/engine-fixture?view=enhanced", 200)
	links := strings.Join(w.Header().Values("Link"), ",")
	if !strings.Contains(links, "<"+testOrigin+"/en/blog/engine-fixture>; rel=\"canonical\"") || !strings.Contains(links, "hreflang=\"ar\"") || w.Header().Get("X-Robots-Tag") != "" {
		t.Fatal("canonical/alternates missing")
	}
	if !strings.Contains(w.Body.String(), `property="og:title"`) || !strings.Contains(w.Body.String(), `type="application/ld+json"`) {
		t.Fatal("article metadata absent")
	}
	// The inert JSON block must parse and must not contain arbitrary script.
	raw := strings.SplitN(strings.SplitN(w.Body.String(), `<script type="application/ld+json">`, 2)[1], "</script>", 2)[0]
	var data map[string]any
	if err := json.Unmarshal([]byte(raw), &data); err != nil || data["@type"] != "BlogPosting" {
		t.Fatalf("invalid JSON-LD: %v", err)
	}
	for _, mode := range []privacy.Mode{privacy.Private, privacy.Strict} {
		for _, path := range []string{"/sitemap.xml", "/robots.txt", "/en/rss.xml", "/en/feed.xml"} {
			get("GET", privacy.Path(mode, path), 404)
		}
		w := get("GET", privacy.Path(mode, "/en/blog/engine-fixture?view=enhanced"), 200)
		if w.Header().Get("Link") != "" || w.Header().Get("X-Robots-Tag") != "noindex" || strings.Contains(w.Body.String(), "application/ld+json") {
			t.Fatal("privacy discovery leak")
		}
	}
	now = start
	urls = sitemapURLs()
	if !urls[testOrigin+"/en/blog/scheduled-fixture"] || urls[testOrigin+"/bn/blog/scheduled-fixture"] {
		t.Fatal("start boundary")
	}
	assertFeed("en", "scheduled-fixture", true)
	assertFeed("bn", "scheduled-fixture", false)
	w = get("GET", "/en/blog/scheduled-fixture", 200)
	if strings.Contains(strings.Join(w.Header().Values("Link"), ","), "hreflang=\"bn\"") {
		t.Fatal("future translation advertised")
	}
	now = start.Add(24 * time.Hour)
	assertFeed("bn", "scheduled-fixture", true)
	if !sitemapURLs()[testOrigin+"/bn/blog/scheduled-fixture"] {
		t.Fatal("translation not activated")
	}
	w = get("GET", "/en/blog/scheduled-fixture", 200)
	if !strings.Contains(strings.Join(w.Header().Values("Link"), ","), "hreflang=\"bn\"") {
		t.Fatal("active translation absent")
	}
	now = time.Date(2099, 2, 1, 0, 0, 0, 0, time.UTC)
	if sitemapURLs()[testOrigin+"/en/blog/scheduled-fixture"] {
		t.Fatal("expired sitemap entry")
	}
	assertFeed("en", "scheduled-fixture", false)
	assertFeed("bn", "scheduled-fixture", false)
	get("GET", "/en/blog/scheduled-fixture", 404)
	if get("HEAD", "/sitemap.xml", 200).Body.Len() != 0 {
		t.Fatal("HEAD returned body")
	}
	if !strings.Contains(get("GET", "/robots.txt", 200).Body.String(), "Sitemap: "+testOrigin+"/sitemap.xml") {
		t.Fatal("robots discovery missing")
	}
}

type anyXML struct{ XMLName xml.Name }

func TestDiscoveryDisabledAndErrors(t *testing.T) {
	h := testHandler()
	for _, path := range []string{"/sitemap.xml", "/en/rss.xml", "/en/feed.xml"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 {
			t.Fatal("discovery enabled by default")
		}
	}
	for _, path := range []string{"/robots.txt", "/en/blog/engine-fixture", "/en/", "/en/blog"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Header().Get("X-Robots-Tag") != "noindex" || w.Header().Get("Link") != "" {
			t.Fatal("development indexing enabled")
		}
		if path == "/robots.txt" && !strings.Contains(w.Body.String(), "Disallow: /") {
			t.Fatal("robots not disabled")
		}
	}
	enabled := newServiceWithOrigin(slog.New(slog.NewTextHandler(io.Discard, nil)), time.Now, testOrigin, testApp())
	for _, path := range []string{"/en/", "/en/blog", "/en/blog/engine-fixture"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Accept-Encoding", "*;q=0")
		w := httptest.NewRecorder()
		enabled.ServeHTTP(w, r)
		if w.Code != 406 || w.Header().Get("Link") != "" || w.Header().Get("X-Robots-Tag") != "noindex" {
			t.Fatal("indexable error")
		}
	}
}

func TestFeedSelection(t *testing.T) {
	now := time.Now()
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)
	b := content.Bundle{Entries: []content.Entry{
		{ID: "public", Locale: "en", Status: content.Published, Indexable: true, Window: content.Window{PublishAt: &past}},
		{ID: "undated", Locale: "en", Status: content.Published, Indexable: true},
		{ID: "unlisted", Locale: "en", Status: content.Unlisted, Indexable: true, Window: content.Window{PublishAt: &past}},
		{ID: "noindex", Locale: "en", Status: content.Published, Window: content.Window{PublishAt: &past}},
		{ID: "draft", Locale: "en", Status: content.Draft, Indexable: true, Window: content.Window{PublishAt: &past}},
		{ID: "future", Locale: "en", Status: content.Scheduled, Indexable: true, Window: content.Window{PublishAt: &future}},
		{ID: "expired", Locale: "en", Status: content.Published, Indexable: true, Window: content.Window{PublishAt: &past, ExpireAt: &past}},
	}}
	got := feedEntries(&b, "en", now)
	if len(got) != 1 || got[0].ID != "public" {
		t.Fatalf("invalid selection %v", got)
	}
}
