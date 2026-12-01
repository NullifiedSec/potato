package compiler

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullifiedSec/potato/internal/content"
)

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMediaAndHighlighting(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "article", `{"id":"article","status":"published","locales":{"en":{"source":"en.md","title":"A"}}}`,
		"![A <sample>](assets/potato.png)\n\n```go\nfmt.Println(\"<script>\")\n```\n\n```not-a-real-lexer\n<unsafe>\n```")
	dir := filepath.Join(root, "article", "assets")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "potato.png"), testPNG(t), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	e := b.Entries[0]
	if len(e.Media) != 1 {
		t.Fatal("expected a single compiled media asset")
	}
	for key, a := range e.Media {
		if a.Type != "image/png" || a.Width != 3 || a.Height != 2 {
			t.Fatalf("invalid asset: %+v", a)
		}
		if _, err := png.Decode(bytes.NewReader(a.Data)); err != nil {
			t.Fatal(err)
		}
		light := string(e.Variants["lightweight"].HTML)
		if !strings.Contains(light, "/en/blog/article/assets/"+key) || !strings.Contains(light, `width="3" height="2"`) || !strings.Contains(light, "A &lt;sample&gt;") {
			t.Fatalf("missing image metadata: %s", light)
		}
		if !strings.Contains(light, `class="chroma"`) || strings.Contains(light, "<script>") || strings.Contains(light, "<unsafe>") {
			t.Fatalf("invalid highlighted code: %s", light)
		}
		terminal := string(e.Variants["terminal"].HTML)
		if strings.Contains(terminal, "<img") || strings.Contains(terminal, `class="chroma"`) || !strings.Contains(terminal, "A &lt;sample&gt;") || !strings.Contains(terminal, "fmt.Println") {
			t.Fatalf("terminal fallback failed: %s", terminal)
		}
	}
}

func TestMediaRejection(t *testing.T) {
	for _, tc := range []struct {
		name, dest string
		setup      func(*testing.T, string)
	}{
		{"remote", "https://example.com/image.png", nil},
		{"traversal", "assets/../secret.png", nil},
		{"svg", "assets/x.svg", nil},
		{"encoded traversal", "assets/%2e%2e/x.png", nil},
		{"missing", "assets/missing.png", nil},
		{"wrong format", "assets/a.jpg", func(t *testing.T, d string) {
			if err := os.WriteFile(filepath.Join(d, "a.jpg"), testPNG(t), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{"invalid", "assets/a.png", func(t *testing.T, d string) {
			if err := os.WriteFile(filepath.Join(d, "a.png"), []byte("not an image"), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{"symlink", "assets/a.png", func(t *testing.T, d string) {
			if err := os.Symlink(filepath.Join(d, "missing.png"), filepath.Join(d, "a.png")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, root, "article", `{"id":"article","status":"published","locales":{"en":{"source":"en.md","title":"A"}}}`, "![alt]("+tc.dest+")")
			dir := filepath.Join(root, "article", "assets")
			if err := os.Mkdir(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if tc.setup != nil {
				tc.setup(t, dir)
			}
			if _, err := Compile(root); err == nil {
				t.Fatal("invalid media accepted")
			}
		})
	}
}
func TestDraftMediaNeverRead(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "draft", `{"id":"draft","status":"draft","locales":{"en":{"source":"en.md","title":"A"}}}`, "![secret](assets/missing.png)")
	b, err := Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Entries) != 0 || b.Version != content.BundleVersion {
		t.Fatal("draft compiled")
	}
}

func TestJPEG(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "article", `{"id":"article","status":"published","locales":{"en":{"source":"en.md","title":"A"}}}`, "![alt](assets/photo.jpg)")
	dir := filepath.Join(root, "article", "assets")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 3)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "photo.jpg"), b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	bundle, err := Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Entries[0].Media) != 1 {
		t.Fatal("missing JPEG")
	}
	for _, a := range bundle.Entries[0].Media {
		if a.Type != "image/jpeg" || a.Width != 4 || a.Height != 3 {
			t.Fatal("incorrect JPEG metadata")
		}
		if _, err := jpeg.Decode(bytes.NewReader(a.Data)); err != nil {
			t.Fatal(err)
		}
	}
}
