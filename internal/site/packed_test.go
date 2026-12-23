package site

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"github.com/NullifiedSec/potato/internal/admission"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/hotcache"
	"github.com/NullifiedSec/potato/internal/privacy"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPackedEquivalent(t *testing.T) {
	b := compiledContent()
	var spool, buf bytes.Buffer
	p := content.NewPackWriter(&spool)
	if err := p.Append(*b); err != nil {
		t.Fatal(err)
	}
	if err := p.Finish(&buf, &spool); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "content.pack")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
	if _, err := content.LoadPacked(path, fmt.Sprintf("%064x", 0)); err == nil {
		t.Fatal("bad checksum accepted")
	}
	packed, err := content.LoadPacked(path, sum)
	if err != nil {
		t.Fatal(err)
	}
	defer packed.Close()
	now := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := newServiceWithBundle(logger, clock, "https://example.test", b, true, nil, testApp())
	cache := hotcache.New(1 << 20)
	cache.SetBudget(1 << 20)
	h := newServiceWithAdmission(logger, clock, "https://example.test", packed.Bundle, true, nil, packed, admission.New(false, false), testApp(), cache)
	defer cache.Close()
	compare := func(path, encoding, method string) {
		t.Helper()
		r := func(s *Service) *httptest.ResponseRecorder {
			req := httptest.NewRequest(method, path, nil)
			req.Header.Set("Accept-Encoding", encoding)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, req)
			return w
		}
		x, y := r(a), r(h)
		if z := r(h); z.Code != y.Code || !bytes.Equal(z.Body.Bytes(), y.Body.Bytes()) {
			t.Fatalf("warm cache mismatch %s", path)
		}
		if x.Code != y.Code || !bytes.Equal(x.Body.Bytes(), y.Body.Bytes()) {
			t.Fatalf("body/status mismatch %s %s %s: %d/%d", path, encoding, method, x.Code, y.Code)
		}
		for _, k := range []string{"Content-Length", "Content-Type", "Content-Encoding", "Cache-Control", "X-Robots-Tag", "Content-Language", "Link"} {
			if fmt.Sprint(x.Header().Values(k)) != fmt.Sprint(y.Header().Values(k)) {
				t.Fatalf("%s %s header %s mismatch: %v / %v", path, encoding, k, x.Header(), y.Header())
			}
		}
	}
	for _, instant := range []time.Time{now, time.Date(2099, 1, 2, 0, 0, 0, 0, time.UTC), time.Date(2099, 2, 1, 0, 0, 0, 0, time.UTC)} {
		now = instant
		for _, e := range b.Entries {
			for _, mode := range privacy.Modes() {
				for _, p := range delivery.Profiles() {
					for _, enc := range []string{"identity", "gzip,identity;q=0", "br,identity;q=0", "*;q=0"} {
						path := privacy.Path(mode, e.URL()) + "?view=" + string(p)
						compare(path, enc, "GET")
						compare(path, enc, "HEAD")
					}
				}
				for k := range e.Media {
					compare(privacy.Path(mode, e.URL()+"/assets/"+k), "identity", "GET")
				}
			}
		}
		for _, path := range []string{"/sitemap.xml", "/en/feed.xml", "/en/rss.xml", "/strict/api/v1/en/search?q=markdown", "/en/search?q=markdown", "/en/blog", "/strict/en/blog/draft-fixture"} {
			compare(path, "identity", "GET")
		}
	}
	if stats := cache.Stats(); stats.Hits == 0 || stats.Entries == 0 {
		t.Fatal("cache not exercised", stats)
	}
	// Hash-pinned but structurally invalid/truncated directory.
	raw := buf.Bytes()[:len(buf.Bytes())-1]
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if p, err := content.LoadPacked(path, fmt.Sprintf("%x", sha256.Sum256(raw))); err == nil {
		p.Close()
		t.Fatal("truncated payload accepted")
	}
}

func TestSurvivalAdmission(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	h := policyWithBudget(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/work" {
			close(entered)
			<-release
		}
		w.WriteHeader(200)
	}), true)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/work", nil))
	}()
	<-entered
	for _, tc := range []struct {
		path   string
		status int
	}{{"/strict/api/v1/en/search?q=x", 503}, {"/strict/readyz", 200}, {"/healthz", 200}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(tc, w.Code)
		}
		if tc.status == 503 && w.Header().Get("Retry-After") != "1" {
			t.Fatal("no retry hint")
		}
	}
	close(release)
	<-done
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/next", nil))
	if w.Code != 200 {
		t.Fatal("worker did not recover")
	}
}
