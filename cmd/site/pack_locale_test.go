//go:build linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestLocaleCheckpointUnits(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "blogs")
	dir := filepath.Join(root, "sample")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for n, v := range map[string]string{
		"metadata.json": `{"id":"sample","status":"published","locales":{"en":{"source":"en.md","title":"English"},"bn":{"source":"bn.md","title":"বাংলা"},"ar":{"source":"ar.md","title":"العربية"}}}`,
		"en.md":         "English shared terms", "bn.md": "বাংলা", "ar.md": "العربية",
	} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Draft body must remain unread even if missing.
	draft := filepath.Join(root, "draft")
	if err := os.Mkdir(draft, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(draft, "metadata.json"), []byte(`{"id":"draft","status":"draft","locales":{"en":{"source":"en.md","title":"Draft"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(base, "article.pack"), filepath.Join(base, "locale.pack")
	cp := filepath.Join(base, "locale-cp")
	if err := packContentWorkers(root, a, filepath.Join(base, "article-cp"), 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := packContentUnits(root, b, cp, 1, 4, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b); !os.IsNotExist(err) {
		t.Fatal("partial output")
	}
	files, err := filepath.Glob(filepath.Join(cp, "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if err = packContentUnits(root, b, cp, 0, 4, true); err != nil {
		t.Fatal(err)
	}
	x, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := os.ReadFile(b)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(x, y) {
		t.Fatal("locale output differs from article output")
	}
}
