package site

import (
	"github.com/NullifiedSec/potato/internal/config"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchPreferencePreserved(t *testing.T) {
	h := testHandler()
	for _, path := range []string{"/en/search?q=markdown&view=terminal", "/private/en/search?q=markdown&view=terminal", "/strict/en/search?q=markdown&view=terminal"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		s := w.Body.String()
		for _, needle := range []string{`href="?q=markdown&amp;view=enhanced"`, `href="?q=markdown"`, `name="view" value="terminal"`, `value="markdown"`} {
			if w.Code != 200 || !strings.Contains(s, needle) {
				t.Fatalf("%s missing %s: %s", path, needle, s)
			}
		}
	}
}
func TestDirectPackageConfigRejectsHalfPair(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, cfg := range []config.Config{{ContentSHA256: strings.Repeat("a", 64)}, {ContentPackage: "relative", ContentSHA256: strings.Repeat("a", 64)}} {
		if _, err := NewConfiguredService(logger, cfg, testApp()); err == nil {
			t.Fatal("accepted invalid package selection")
		}
	}
}

func TestSearchRejectsMalformedQuery(t *testing.T) {
	h := testHandler()
	for _, query := range []string{"q=%FF", "q=%ZZ", "q=a&q=b"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/strict/en/search?"+query, nil))
		if w.Code != 400 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("invalid search accepted", query, w.Code)
		}
	}
}
