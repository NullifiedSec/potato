package site

import (
	"bytes"
	"github.com/andybalholm/brotli"
	"io"
	"net/http/httptest"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"strings"
	"testing"
)

func TestRichArticleDelivery(t *testing.T) {
	h := testHandler()
	for _, mode := range privacy.Modes() {
		for _, profile := range delivery.Profiles() {
			path := privacy.Path(mode, "/en/blog/rich-fixture") + "?view=" + string(profile)
			r := httptest.NewRequest("GET", path, nil)
			r.Header.Set("Accept-Encoding", "br, identity;q=0")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 || w.Header().Get("Content-Encoding") != "br" || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("rich delivery policy")
			}
			body, err := io.ReadAll(brotli.NewReader(bytes.NewReader(w.Body.Bytes())))
			if err != nil {
				t.Fatal(err)
			}
			s := string(body)
			for _, needle := range []string{"Praise the potato", "Build-time pipeline", "No browser JavaScript"} {

				if !strings.Contains(s, needle) {
					t.Fatalf("missing %s", needle)
				}
			}
			if strings.Contains(s, "<script") || strings.Contains(s, "katex.css") {
				t.Fatal("runtime math dependency")
			}
			for _, tag := range []string{"<math ", "<svg ", "<details>"} {
				if strings.Contains(s, tag) == (profile == delivery.Terminal) {
					t.Fatal("bad profile fallback")
				}
			}
		}
	}
}
