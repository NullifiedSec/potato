//go:build linux

package site

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullifiedSec/potato/internal/admission"
	"github.com/NullifiedSec/potato/internal/config"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/content/compiler"
	"github.com/NullifiedSec/potato/internal/privacy"
)

func reloadFixture(t *testing.T, base, version string) config.Config {
	t.Helper()
	root := filepath.Join(base, version)
	for _, id := range []string{"shared", version + "-only"} {
		dir := filepath.Join(root, id)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		metadata := fmt.Sprintf(`{"id":%q,"status":"published","publication":{"publishAt":"2020-01-01T00:00:00Z"},"locales":{"en":{"source":"en.md","title":%q}}}`, id, version+"-"+id)
		if err := os.Mkdir(filepath.Join(dir, "assets"), 0700); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 2, 2))
		img.SetRGBA(0, 0, color.RGBA{R: version[0], A: 255})
		var imageBytes bytes.Buffer
		if err := png.Encode(&imageBytes, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "assets/potato.png"), imageBytes.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		for n, v := range map[string]string{"metadata.json": metadata, "en.md": "version-" + version + " body\n\n![fixture](assets/potato.png)"} {
			if err := os.WriteFile(filepath.Join(dir, n), []byte(v), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	b, err := compiler.Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	var spool, raw bytes.Buffer
	w := content.NewPackWriter(&spool)
	if err = w.Append(b); err != nil {
		t.Fatal(err)
	}
	if err = w.Finish(&raw, &spool); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, version+".pack")
	if err = os.WriteFile(path, raw.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return config.Config{Listen: "127.0.0.1:8080", PublicOrigin: "https://example.test", APIEnabled: true, PackedContent: true, AdaptiveMode: true, PackedCacheMiB: 8, LiveReload: true, ContentPackage: path, ContentSHA256: fmt.Sprintf("%x", sha256.Sum256(raw.Bytes()))}
}

type blockedWriter struct {
	*httptest.ResponseRecorder
	entered, unblock chan struct{}
}

func (w *blockedWriter) Write(data []byte) (int, error) {
	close(w.entered)
	<-w.unblock
	return w.ResponseRecorder.Write(data)
}
func TestLiveReloadSnapshot(t *testing.T) {
	base := t.TempDir()
	a, b := reloadFixture(t, base, "alpha"), reloadFixture(t, base, "bravo")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := NewConfiguredService(logger, a, testApp())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// Deterministic resource budget, regardless of the test runner's memory.
	s.Admission.Requests.SetLimit(8)
	old := s.versions.current
	if stats := s.DiagnosticStats(); stats.Generation != 1 || stats.PackedCache == nil {
		t.Fatal(stats)
	}
	old.cache.SetBudget(1 << 20)
	high := func() admission.Sample { return admission.Sample{Headroom: 512 * admission.MiB, CPUs: 4} }
	swap := func(cfg config.Config) error { return s.reload(context.Background(), cfg, high) }
	get := func(path string, status int, include, exclude string) {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Accept-Encoding", "identity")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != status || include != "" && !strings.Contains(w.Body.String(), include) || exclude != "" && strings.Contains(w.Body.String(), exclude) {
			t.Fatalf("%s: HTTP %d expected %d, include %q exclude %q; body %.300s", path, w.Code, status, include, exclude, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("response policy changed")
		}
	}
	get("/strict/en/blog/shared", 200, "version-alpha", "version-bravo")
	if old.cache.Stats().Entries == 0 {
		t.Fatal("old cache not warmed")
	}
	r := httptest.NewRequest("GET", "/strict/en/blog/shared", nil)
	r.Header.Set("Accept-Encoding", "identity")
	w := &blockedWriter{httptest.NewRecorder(), make(chan struct{}), make(chan struct{})}
	done := make(chan struct{})
	go func() { defer close(done); s.ServeHTTP(w, r) }()
	released := false
	defer func() {
		if !released {
			close(w.unblock)
			<-done
		}
	}()
	select {
	case <-w.entered:
	case <-time.After(time.Second):
		t.Fatal("old response did not enter write")
	}
	bad := b
	bad.ContentSHA256 = strings.Repeat("0", 64)
	if err = swap(bad); err == nil {
		t.Fatal("bad digest accepted")
	}
	malformed := b
	broken := []byte("POTPACK1 broken package")
	malformed.ContentPackage = filepath.Join(base, "broken.pack")
	malformed.ContentSHA256 = fmt.Sprintf("%x", sha256.Sum256(broken))
	if err := os.WriteFile(malformed.ContentPackage, broken, 0600); err != nil {
		t.Fatal(err)
	}
	if err = swap(malformed); err == nil {
		t.Fatal("malformed digest-pinned package accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = s.reload(ctx, b, high); err == nil {
		t.Fatal("canceled reload accepted")
	}
	bad = b
	bad.APIEnabled = false
	if err = swap(bad); err == nil {
		t.Fatal("runtime config change accepted")
	}
	if err = s.reload(context.Background(), b, func() admission.Sample { return admission.Sample{Headroom: 32 * admission.MiB} }); err == nil {
		t.Fatal("low-memory reload accepted")
	}
	get("/en/blog/alpha-only", 200, "version-alpha", "")
	metrics, gate := s.Metrics, s.Admission
	if err = swap(b); err != nil {
		t.Fatal(err)
	}
	if stats := s.DiagnosticStats(); stats.Generation != 2 || stats.PackedCache == nil || stats.PackedCache.Hits != 0 || stats.PackedCache.Misses != 0 {
		t.Fatal("generation counters not reset", stats)
	}
	if s.Metrics != metrics || s.Admission != gate {
		t.Fatal("global state replaced")
	}
	if s.versions.retiring != old || old.cache.Stats().Budget != 0 {
		t.Fatal("old generation not draining or cache retained")
	}
	// The old package is still readable while the old response is pinned.
	entry, ok := old.packed.Bundle.Find("en", "shared", time.Now())
	if !ok {
		t.Fatal("old entry missing")
	}
	spans, ok := old.packed.Variant(entry, privacy.VariantKey(privacy.Strict, "terminal"))
	if !ok {
		t.Fatal("old span missing")
	}
	if _, err = old.packed.Reader(spans[0]).Read(make([]byte, 1)); err != nil {
		t.Fatal("descriptor closed early", err)
	}
	if err = swap(a); err == nil {
		t.Fatal("third generation accepted while draining")
	}
	s.versions.current.cache.SetBudget(1 << 20)
	for i := 0; i < 2; i++ {
		get("/strict/en/blog/shared", 200, "version-bravo", "version-alpha")
	}
	oldMedia := ""
	for key := range entry.Media {
		oldMedia = "/strict/en/blog/shared/assets/" + key
	}
	if oldMedia == "" {
		t.Fatal("fixture has no media")
	}
	get(oldMedia, 404, "", "")
	newEntry, ok := s.versions.current.packed.Bundle.Find("en", "shared", time.Now())
	if !ok {
		t.Fatal("new entry missing")
	}
	for key := range newEntry.Media {
		path := "/strict/en/blog/shared/assets/" + key
		if path == oldMedia {
			t.Fatal("media fixture not distinct")
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || fmt.Sprintf("%x/potato.png", sha256.Sum256(w.Body.Bytes())) != key || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("wrong media generation")
		}
		head := httptest.NewRecorder()
		s.ServeHTTP(head, httptest.NewRequest("HEAD", path, nil))
		if head.Code != 200 || head.Body.Len() != 0 {
			t.Fatal("media HEAD changed")
		}
	}
	get("/en/blog/alpha-only", 404, "", "version-alpha")
	get("/en/blog/bravo-only", 200, "version-bravo", "")
	get("/en/blog", 200, "bravo-only", "alpha-only")
	get("/en/search?q=bravo", 200, "bravo-only", "alpha-only")
	get("/api/v1/en/articles/shared", 200, "bravo-shared", "alpha-shared")
	get("/sitemap.xml", 200, "bravo-only", "alpha-only")
	get("/en/feed.xml", 200, "bravo-only", "alpha-only")
	get("/en/rss.xml", 200, "bravo-only", "alpha-only")
	get("/readyz", 200, "ready", "")
	close(w.unblock)
	released = true
	<-done
	if !strings.Contains(w.Body.String(), "version-alpha") || strings.Contains(w.Body.String(), "version-bravo") {
		t.Fatal("in-flight response changed")
	}
	if s.versions.retiring != nil {
		t.Fatal("retired snapshot retained")
	}
	if _, err = old.packed.Reader(spans[0]).Read(make([]byte, 1)); err == nil {
		t.Fatal("old descriptor still open")
	}
	if err = swap(a); err != nil {
		t.Fatal("rollback failed", err)
	}
	get("/strict/en/blog/shared", 200, "version-alpha", "version-bravo")
	get("/en/blog/bravo-only", 404, "", "")
	if err = swap(a); err != nil {
		t.Fatal("same digest reload failed", err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal("double close", err)
	}
	if err = swap(b); err == nil {
		t.Fatal("closed service accepted reload")
	}
}

func TestLiveReloadDisabled(t *testing.T) {
	s := NewService(slog.New(slog.NewTextHandler(io.Discard, nil)), testApp())
	defer s.Close()
	if err := s.Reload(context.Background(), config.Config{}); err == nil {
		t.Fatal("default service accepted reload")
	}
}
