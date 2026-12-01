package compiler

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullifiedSec/potato/internal/content"
)

func writeFixture(t *testing.T, root, id, meta, source string) {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "metadata.json"), []byte(meta), 0600); err != nil {
		t.Fatal(err)
	}
	if source != "" {
		if err := os.WriteFile(filepath.Join(dir, "en.md"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
func TestCompile(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "article", `{"id":"article","status":"published","locales":{"en":{"source":"en.md","title":"<script>alert(1)</script>"}}}`,
		"**bold**\n\n~~strike~~\n\n- [x] done\n\n<script>alert(2)</script>\n\n[unsafe](javascript:alert%281%29)\n\nTerm\n: Definition\n\nA note.[^a]\n\n[^a]: Footnote")
	// Missing Markdown for non-public entries is intentional: they must not be read.
	writeFixture(t, root, "draft", `{"id":"draft","status":"draft","locales":{"en":{"source":"en.md","title":"DraftSecretMarker"}}}`, "")
	writeFixture(t, root, "preview", `{"id":"preview","status":"preview","locales":{"en":{"source":"en.md","title":"PreviewSecretMarker"}}}`, "")
	writeFixture(t, root, "unlisted", `{"id":"unlisted","status":"unlisted","locales":{"en":{"source":"en.md","title":"UnlistedMarker"}}}`, "UnlistedMarker")
	b, err := Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Entries) != 2 {
		t.Fatalf("unexpected entries: %d", len(b.Entries))
	}
	entry := b.Entries[0]
	if len(entry.Variants) != 9 {
		t.Fatal("expected nine variants")
	}
	for _, v := range entry.Variants {
		html := string(v.HTML)
		for _, needle := range []string{"<strong>bold</strong>", "<del>strike</del>", "type=\"checkbox\"", "<dl>", "footnote", "&lt;script&gt;"} {
			if !strings.Contains(html, needle) {
				t.Fatalf("missing %q in %s", needle, html)
			}
		}
		if strings.Contains(html, "<script") || strings.Contains(html, "javascript:") {
			t.Fatal("unsafe HTML or URL")
		}
		z, err := gzip.NewReader(bytes.NewReader(v.Gzip))
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := io.ReadAll(z)
		_ = z.Close()
		if err != nil || !bytes.Equal(decoded, v.HTML) {
			t.Fatal("bad gzip")
		}
	}
	if _, ok := b.Index["en"]["unlistedmarker"]; ok {
		t.Fatal("unlisted indexed")
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("DraftSecretMarker")) || bytes.Contains(raw, []byte("PreviewSecretMarker")) {
		t.Fatal("excluded metadata leaked")
	}
	b2, err := Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	raw2, err := json.Marshal(b2)
	if err != nil || !bytes.Equal(raw, raw2) {
		t.Fatal("non-reproducible bundle")
	}
}
func TestMetadataValidation(t *testing.T) {
	for _, tc := range []struct{ name, meta string }{
		{"duplicate-state", `{"id":"article","status":"draft","Status":"published","locales":{"en":{"source":"en.md","title":"A"}}}`},
		{"unknown", `{"id":"article","status":"published","locales":{"en":{"source":"en.md","title":"A"}},"extra":true}`},
		{"traversal", `{"id":"article","status":"published","locales":{"en":{"source":"../en.md","title":"A"}}}`},
		{"schedule", `{"id":"article","status":"scheduled","locales":{"en":{"source":"en.md","title":"A"}}}`},
		{"bad-window", `{"id":"article","status":"scheduled","publication":{"publishAt":"2099-02-01T00:00:00Z","expireAt":"2099-01-01T00:00:00Z"},"locales":{"en":{"source":"en.md","title":"A"}}}`},
		{"locale-window", `{"id":"article","status":"scheduled","publication":{"publishAt":"2099-01-01T00:00:00Z","expireAt":"2099-02-01T00:00:00Z"},"locales":{"en":{"source":"en.md","title":"A","publishAt":"2099-03-01T00:00:00Z"}}}`},
		{"locale", `{"id":"article","status":"published","locales":{"xx":{"source":"xx.md","title":"A"}}}`},
		{"dialect", `{"id":"article","status":"published","dialect":"mdx","locales":{"en":{"source":"en.md","title":"A"}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, root, "article", tc.meta, "text")
			if _, err := Compile(root); err == nil {
				t.Fatal("accepted invalid metadata")
			}
		})
	}
}
func TestWindowNarrowing(t *testing.T) {
	start := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	earlier := start.Add(-time.Hour)
	later := end.Add(time.Hour)
	got := effectiveWindow(content.Window{PublishAt: &start, ExpireAt: &end}, LocaleSource{PublishAt: &earlier, ExpireAt: &later})
	if !got.PublishAt.Equal(start) || !got.ExpireAt.Equal(end) {
		t.Fatal("locale widened global window")
	}
}
func TestImageAndSymlinkRejected(t *testing.T) {
	if _, _, err := markdown([]byte("![external](https://example.org/a.png)"), "extended"); err == nil {
		t.Fatal("accepted unsupported image")
	}
	root := t.TempDir()
	writeFixture(t, root, "article", `{"id":"article","status":"published","locales":{"en":{"source":"en.md","title":"A"}}}`, "")
	if err := os.Symlink(filepath.Join(root, "article", "metadata.json"), filepath.Join(root, "article", "en.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := Compile(root); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestPrivacyLinkScope(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "article", `{"id":"article","status":"published","locales":{"en":{"source":"en.md","title":"A"}}}`, "[normal](/en/blog) [private](/private/en/blog) [strict](/strict/en/blog) [relative](../blog) [anchor](#section)")
	b, err := Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"private-terminal", "strict-enhanced"} {
		html := string(b.Entries[0].Variants[key].HTML)
		for _, bad := range []string{"/strict/strict/", "/private/private/", "/private/strict/", "/strict/private/"} {
			if strings.Contains(html, bad) {
				t.Fatal("nested privacy link", bad)
			}
		}
		if !strings.Contains(html, `href="/strict/en/blog">strict</a>`) {
			t.Fatal("explicit strict link weakened")
		}
		prefix := "/private"
		if strings.HasPrefix(key, "strict") {
			prefix = "/strict"
		}
		if !strings.Contains(html, `href="`+prefix+`/en/blog">normal</a>`) {
			t.Fatal("ordinary link escaped namespace")
		}
	}
}

func TestManualPublicationCannotCompileEmptySource(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "article", `{"id":"article","status":"published","locales":{"en":{"source":"en.md","title":"A"}}}`, " \n\t")
	if _, err := Compile(root); err == nil || !strings.Contains(err.Error(), "empty public source") {
		t.Fatal("empty public source accepted", err)
	}
}
