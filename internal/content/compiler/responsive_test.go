package compiler

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/privacy"
)

func TestResponsiveMedia(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "responsive", `{"id":"responsive","status":"published","responsiveImages":true,"locales":{"en":{"source":"en.md","title":"Responsive"}}}`, "![first](assets/photo.png)\n\n![second](assets/copy.png)")
	dir := filepath.Join(root, "responsive", "assets")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 1200, 800))
	// Deterministic varied opaque pixels, enough entropy to make smaller
	// representations smaller in bytes.
	x := uint32(123456)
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
	for _, name := range []string{"photo.png", "copy.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), raw.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	b, err := Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = content.NewPackage(b).Validate(); err != nil {
		t.Fatal(err)
	}
	e := b.Entries[0]
	if len(e.Media) != 3 {
		t.Fatal("expected original and two deduplicated derivatives", len(e.Media))
	}
	widths := map[int]bool{}
	for key, a := range e.Media {
		decoded, err := png.Decode(bytes.NewReader(a.Data))
		if err != nil || decoded.Bounds().Dx() != a.Width || decoded.Bounds().Dy() != a.Height {
			t.Fatal(key, err)
		}
		widths[a.Width] = true
	}
	for _, w := range []int{480, 960, 1200} {
		if !widths[w] {
			t.Fatal("missing width", w)
		}
	}
	for _, mode := range privacy.Modes() {
		html := string(e.Variants[privacy.VariantKey(mode, "lightweight")].HTML)
		if strings.Count(html, "srcset=") != 2 || !strings.Contains(html, "480w") || !strings.Contains(html, "960w") || !strings.Contains(html, "1200w") || !strings.Contains(html, "alt=\"second\"") {
			t.Fatal("responsive rendering", html)
		}
		for key := range e.Media {
			if !strings.Contains(html, privacy.Path(mode, e.URL()+"/assets/"+key)) {
				t.Fatal("missing privacy-scoped URL", mode, key)
			}
		}
		if strings.Contains(string(e.Variants[privacy.VariantKey(mode, "terminal")].HTML), "<img") {
			t.Fatal("terminal image")
		}
	}
	// Verify file-backed serialization/validation still accepts these media keys.
	var spool, packed bytes.Buffer
	writer := content.NewPackWriter(&spool)
	if err = writer.Append(b); err != nil {
		t.Fatal(err)
	}
	if err = writer.Finish(&packed, &spool); err != nil {
		t.Fatal(err)
	}
}
func TestDownscaleAlpha(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.SetNRGBA(0, 0, color.NRGBA{255, 0, 0, 255})
	img.SetNRGBA(1, 0, color.NRGBA{0, 0, 255, 0})
	img.SetNRGBA(0, 1, color.NRGBA{255, 0, 0, 255})
	img.SetNRGBA(1, 1, color.NRGBA{0, 0, 255, 0})
	got := downscale(img, 1).NRGBAAt(0, 0)
	if got.R != 255 || got.G != 0 || got.B != 0 || got.A != 128 {
		t.Fatal(got)
	}
}
