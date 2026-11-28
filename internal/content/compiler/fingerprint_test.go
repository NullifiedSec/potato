package compiler

import (
	"os"
	"path/filepath"
	"testing"
)

func TestContentFingerprint(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "article", `{"id":"article","status":"published","locales":{"en":{"source":"en.md","title":"A"}}}`, "public")
	writeFixture(t, root, "draft", `{"id":"draft","status":"draft","locales":{"en":{"source":"en.md","title":"D"}}}`, "private")
	digest := func() string {
		t.Helper()
		d, err := Fingerprint(root)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	change := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	first := digest()
	change("draft/en.md", "unpublished edit")
	if first != digest() {
		t.Fatal("draft body affected output key")
	}
	change("article/en.md", "public edit")
	second := digest()
	if second == first {
		t.Fatal("public body edit did not invalidate")
	}
	change("draft/metadata.json", `{"id":"draft","status":"published","locales":{"en":{"source":"en.md","title":"D"}}}`)
	third := digest()
	if third == second {
		t.Fatal("publication state change did not invalidate")
	}
	change("draft/en.md", "now public")
	if digest() == third {
		t.Fatal("new public body edit did not invalidate")
	}
}
