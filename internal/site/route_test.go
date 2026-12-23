package site

import (
	"github.com/NullifiedSec/potato/internal/config"
	"github.com/NullifiedSec/potato/internal/routing"
	"io"
	"log/slog"
	"strings"
	"testing"
)

func TestRouteInventory(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		s, err := NewConfiguredService(slog.New(slog.NewTextHandler(io.Discard, nil)), config.Config{APIEnabled: enabled}, testApp())
		if err != nil {
			t.Fatal(err)
		}
		rows := s.RouteContracts()
		ids := map[string]routing.Contract{}
		for i, r := range rows {
			if i > 0 && rows[i-1].ID >= r.ID {
				t.Fatal("unsorted or duplicate", r)
			}
			ids[r.ID] = r
			if strings.HasPrefix(r.ID, "api.") && !enabled {
				t.Fatal("disabled API exposed")
			}
		}
		for _, id := range []string{"page.home", "page.ssr", "page.hybrid", "content.article", "content.media", "content.search", "engine.readyz", "discovery.sitemap", "asset.fingerprint.base.css"} {
			if _, ok := ids[id]; !ok {
				t.Fatal("missing", id)
			}
		}
		if ids["content.article"].Cache != routing.NoStore || !ids["content.article"].Content || ids["discovery.sitemap"].Scope != routing.StandardOnly || ids["asset.fingerprint.base.css"].Cache != routing.FingerprintedCSS {
			t.Fatal("contract mismatch")
		}
		if enabled && ids["api.getArticle"].Operation != "getArticle" {
			t.Fatal("missing API contract")
		}
		if _, ok := ids["api.docs"]; ok {
			t.Fatal("disabled Scalar exposed")
		}
		rows[0].ID = "changed"
		if s.RouteContracts()[0].ID == "changed" {
			t.Fatal("inventory mutated")
		}
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
		if s.RouteContracts() != nil {
			t.Fatal("closed inventory retained")
		}
	}
}
