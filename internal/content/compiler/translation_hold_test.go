package compiler

import (
	"github.com/NullifiedSec/potato/internal/content"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTranslationHold(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "article", `{"id":"article","status":"published","locales":{"en":{"source":"en.md","title":"Public"}}}`, "Public content")
	if err := TranslateDraft(root, "article", "bn", "বাংলা"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "article", "bn.md")
	if err := SetLocaleHold(root, "article", "bn", false); err == nil {
		t.Fatal("empty translation released")
	}
	before, err := Fingerprint(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("Secrettranslationpotato"), 0600); err != nil {
		t.Fatal(err)
	}
	after, err := Fingerprint(root)
	if err != nil || before != after {
		t.Fatal("held source changed fingerprint", err)
	}
	b, err := Compile(root)
	if err != nil || len(b.Entries) != 1 {
		t.Fatal(err, len(b.Entries))
	}
	if _, ok := b.Find("bn", "article", time.Now()); ok {
		t.Fatal("draft visible")
	}
	if len(b.Search("bn", "Secrettranslationpotato", time.Now())) != 0 {
		t.Fatal("draft indexed")
	}
	locales, err := ArticleLocales(root, "article")
	if err != nil || len(locales) != 1 || locales[0] != "en" {
		t.Fatal(locales, err)
	}
	unit, err := CompileLocale(root, "article", "bn")
	if err != nil || len(unit.Entries) != 0 {
		t.Fatal("draft unit compiled", err)
	}
	doc, err := ProtectedPreview(root, "article", "bn")
	if err != nil || !strings.Contains(string(doc), "Secrettranslationpotato") || !strings.Contains(string(doc), "ব্যক্তিগত পূর্বরূপ") || !strings.Contains(string(doc), `lang="bn"`) {
		t.Fatal("preview", err)
	}
	if err = SetLocaleHold(root, "article", "bn", false); err != nil {
		t.Fatal(err)
	}
	released, err := Fingerprint(root)
	if err != nil || released == after {
		t.Fatal("release did not invalidate", err)
	}
	b, err = Compile(root)
	if err != nil || len(b.Entries) != 2 {
		t.Fatal(err, len(b.Entries))
	}
	if _, ok := b.Find("bn", "article", time.Now()); !ok {
		t.Fatal("released locale missing")
	}
	if err = SetPublication(root, "article", content.Draft, nil, nil); err != nil {
		t.Fatal(err)
	}
	b, err = Compile(root)
	if err != nil || len(b.Entries) != 0 {
		t.Fatal("global hold overridden", err)
	}
	if err = SetLocaleHold(root, "article", "bn", true); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	} // only own test fixture
	start := time.Now().Add(-time.Hour)
	if err = SetPublication(root, "article", content.Published, &start, nil); err != nil {
		t.Fatal("held missing translation prevented article publication", err)
	}
	b, err = Compile(root)
	if err != nil || len(b.Entries) != 1 {
		t.Fatal(err, len(b.Entries))
	}
}
func TestTranslationCannotWidenPublication(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "post", `{"id":"post","status":"draft","locales":{"en":{"source":"en.md","title":"A","status":"published"}}}`, "Secret")
	if _, err := Compile(root); err == nil {
		t.Fatal("invalid locale override accepted")
	}
}
