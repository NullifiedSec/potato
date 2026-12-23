package site

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/content/compiler"
	"github.com/NullifiedSec/potato/internal/privacy"
)

func TestResponsivePackedDelivery(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "article")
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	meta := `{"id":"article","status":"published","responsiveImages":true,"publication":{"expireAt":"2030-01-01T00:00:00Z"},"locales":{"en":{"source":"en.md","title":"Article"}}}`
	for name, data := range map[string]string{"metadata.json": meta, "en.md": "![local](assets/photo.png)"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, 1000, 600))
	x := uint32(42)
	for i := 0; i < len(img.Pix); i += 4 {
		x = x*1664525 + 1013904223
		img.Pix[i] = byte(x >> 24)
		img.Pix[i+1] = byte(x >> 16)
		img.Pix[i+2] = byte(x >> 8)
		img.Pix[i+3] = 255
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "photo.png"), raw.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := compiler.Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	var spool, pack bytes.Buffer
	writer := content.NewPackWriter(&spool)
	if err = writer.Append(b); err != nil {
		t.Fatal(err)
	}
	if err = writer.Finish(&pack, &spool); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "article.pack")
	if err = os.WriteFile(path, pack.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := content.LoadPacked(path, fmt.Sprintf("%x", sha256.Sum256(pack.Bytes())))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC)
	h := newServiceWithStorage(slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return now }, "", p.Bundle, false, nil, p, false, testApp())
	defer h.Close()
	e := b.Entries[0]
	if len(e.Media) < 2 {
		t.Fatal("no responsive derivatives")
	}
	for _, mode := range privacy.Modes() {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", privacy.Path(mode, e.URL())+"?view=lightweight", nil)
		r.Header.Set("Accept-Encoding", "identity")
		h.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "srcset=") {
			t.Fatal("missing responsive markup")
		}
		for key, asset := range e.Media {
			url := privacy.Path(mode, e.URL()+"/assets/"+key)
			for _, method := range []string{"GET", "HEAD"} {
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest(method, url, nil))
				if w.Code != 200 || w.Header().Get("Content-Type") != asset.Type || w.Header().Get("Cache-Control") != "no-store" {
					t.Fatal(method, url, w.Code, w.Header())
				}
				if method == "GET" && !bytes.Equal(w.Body.Bytes(), asset.Data) || method == "HEAD" && w.Body.Len() != 0 {
					t.Fatal("wrong derivative body")
				}
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", privacy.Path(mode, "/en/blog/other/assets/"+key), nil))
			if w.Code != 404 {
				t.Fatal("cross-entry media leak")
			}
		}
	}
	now = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	for key := range e.Media {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/strict"+e.URL()+"/assets/"+key, nil))
		if w.Code != 404 {
			t.Fatal("expired derivative still served")
		}
	}
}
