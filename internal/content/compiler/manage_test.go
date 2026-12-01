package compiler

import (
	"github.com/NullifiedSec/potato/internal/content"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPublishingWorkflow(t *testing.T) {
	root := t.TempDir()
	if err := NewArticle(root, "../escape", "en", "A", ""); err == nil {
		t.Fatal("traversal")
	}
	if err := NewArticle(root, "article", "en", "Title", "Author"); err != nil {
		t.Fatal(err)
	}
	if err := NewArticle(root, "article", "en", "Overwrite", ""); err == nil {
		t.Fatal("overwrite accepted")
	}
	if err := TranslateArticle(root, "article", "bn", "বাংলা"); err != nil {
		t.Fatal(err)
	}
	if err := TranslateArticle(root, "article", "bn", "Overwrite"); err == nil {
		t.Fatal("duplicate locale")
	}
	m, err := ReadArticle(root, "article")
	if err != nil || m.Status != content.Draft || len(m.Locales) != 2 {
		t.Fatal(m, err)
	}
	path := filepath.Join(root, "article", "metadata.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	if err = SetPublication(root, "article", content.Scheduled, &start, &end); err == nil {
		t.Fatal("empty draft published")
	}
	for _, locale := range []string{"en", "bn"} {
		if err = os.WriteFile(filepath.Join(root, "article", locale+".md"), []byte("Draftprivatefixture **body**"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = SetPublication(root, "article", content.Scheduled, &end, &start); err == nil {
		t.Fatal("invalid window")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatal("failed edit changed metadata")
	}
	html, err := Preview(root, "article", "en")
	if err != nil || !strings.Contains(string(html), "Draftprivatefixture") || strings.Contains(string(html), "<script") {
		t.Fatal("preview failed", err)
	}
	b, err := Compile(root)
	if err != nil || len(b.Entries) != 0 {
		t.Fatal("draft compiled")
	}
	if err = SetPublication(root, "article", content.Scheduled, &start, &end); err != nil {
		t.Fatal(err)
	}
	b, err = Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Entries) != 2 {
		t.Fatal("missing translation")
	}
	if _, ok := b.Find("en", "article", start.Add(-time.Nanosecond)); ok {
		t.Fatal("early publication")
	}
	if _, ok := b.Find("en", "article", start); !ok {
		t.Fatal("activation failed")
	}
	if _, ok := b.Find("bn", "article", end); ok {
		t.Fatal("expiry failed")
	}
	if err = TranslateArticle(root, "article", "ar", "مقال"); err == nil {
		t.Fatal("empty public translation allowed")
	}
	if err = SetPublication(root, "article", content.Archived, nil, nil); err != nil {
		t.Fatal(err)
	}
	b, err = Compile(root)
	if err != nil || len(b.Entries) != 0 {
		t.Fatal("archived content compiled")
	}
}
func TestPublicationRejectsUnsafeInput(t *testing.T) {
	root := t.TempDir()
	if err := NewArticle(root, "post", "en", "Title", ""); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "post", "en.md")
	if err := os.WriteFile(path, []byte("![remote](https://example.test/a.png)"), 0600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := SetPublication(root, "post", content.Published, &start, nil); err == nil {
		t.Fatal("unbuildable public source accepted")
	}
	m, err := ReadArticle(root, "post")
	if err != nil || m.Status != content.Draft {
		t.Fatal("failed edit modified status")
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("/dev/null", path); err != nil {
		t.Fatal(err)
	}
	if _, err = Preview(root, "post", "en"); err == nil {
		t.Fatal("symlink preview")
	}
}
