package site

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/NullifiedSec/potato/internal/config"
	"github.com/NullifiedSec/potato/internal/content"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestIndependentPackage(t *testing.T) {
	p := content.NewPackage(*compiledContent())
	// An empty package removes all embedded articles without changing the binary.
	p.Bundle.Entries = nil
	p.Bundle.Index = nil
	dir := t.TempDir()
	path := filepath.Join(dir, "content.json")
	write := func(p content.Package) string {
		t.Helper()
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", sha256.Sum256(b))
	}
	sha := write(p)
	cfg := config.Config{ContentPackage: path, ContentSHA256: sha}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h, err := NewConfiguredService(logger, cfg, testApp())
	if err != nil {
		t.Fatal(err)
	}
	get := func(h *Service, url string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		return w.Code
	}
	if get(h, "/en/blog/engine-fixture") != 404 || get(h, "/readyz") != 200 {
		t.Fatal("external content not activated")
	}
	// Failed package loading never silently falls back to embedded content.
	cfg.ContentSHA256 = fmt.Sprintf("%064x", 0)
	if _, err = NewConfiguredService(logger, cfg, testApp()); err == nil {
		t.Fatal("accepted mismatched checksum")
	}
	p.Contract = "bad"
	cfg.ContentSHA256 = write(p)
	if _, err = NewConfiguredService(logger, cfg, testApp()); err == nil {
		t.Fatal("accepted mismatched contract")
	}
	if get(h, "/readyz") != 200 || get(h, "/en/blog/engine-fixture") != 404 {
		t.Fatal("running service changed")
	}
	p = content.NewPackage(*compiledContent())
	p.Styles["base.css"] = "/wrong"
	cfg.ContentSHA256 = write(p)
	if _, err = NewConfiguredService(logger, cfg, testApp()); err == nil {
		t.Fatal("accepted mismatched CSS")
	}
	p = content.NewPackage(*compiledContent())
	p.Bundle.Entries[0].Status = content.Draft
	cfg.ContentSHA256 = write(p)
	if _, err = NewConfiguredService(logger, cfg, testApp()); err == nil {
		t.Fatal("accepted draft package")
	}
	p = content.NewPackage(*compiledContent())
	p.Bundle.Index = map[string]map[string][]int{"en": {"bad": {999999}}}
	cfg.ContentSHA256 = write(p)
	if _, err = NewConfiguredService(logger, cfg, testApp()); err == nil {
		t.Fatal("accepted invalid index")
	}
	fallback, err := NewConfiguredService(logger, config.Config{}, testApp())
	if err != nil || get(fallback, "/en/blog/engine-fixture") != 200 {
		t.Fatal("explicit embedded rollback failed")
	}
}
