package config

import (
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	for _, input := range []string{
		`{}`, `null`, `{"listen":":8080","listen":":8081"}`, `{"listen":":8080","APIEnabled":false,"apiEnabled":true}`, `{"listen":"127.0.0.1"}`,
		`{"listen":":65536"}`, `{"listen":":0"}`,
		`{"listen":":8080","unknown":true}`,
		`{"listen":":8080"} {}`,
	} {
		t.Run(input, func(t *testing.T) {
			if _, err := Decode(strings.NewReader(input)); err == nil {
				t.Fatal("accepted invalid config")
			}
		})
	}
	cfg, err := Load("")
	if err != nil || cfg.Listen != "127.0.0.1:8080" {
		t.Fatalf("default: %+v, %v", cfg, err)
	}
}

func TestPublicOrigin(t *testing.T) {
	for _, origin := range []string{"", "https://example.test", "https://www.example.test"} {
		if err := ValidateOrigin(origin); err != nil {
			t.Fatal(origin, err)
		}
	}
	for _, origin := range []string{"http://example.test", "https://example.test/", "https://user@example.test", "https://example.test?x=y", "https://example.test:443", "https://127.0.0.1", "https://example.test/path", "https://EXAMPLE.test", "https://example.test#fragment", "https://example.test\nX-Evil: x"} {
		if ValidateOrigin(origin) == nil {
			t.Fatal("accepted invalid origin", origin)
		}
	}
}

func TestPackageConfig(t *testing.T) {
	for _, input := range []string{
		`{"listen":":8080","contentPackage":"/tmp/p.json"}`,
		`{"listen":":8080","contentSHA256":"` + strings.Repeat("a", 64) + `"}`,
		`{"listen":":8080","contentPackage":"relative.json","contentSHA256":"` + strings.Repeat("a", 64) + `"}`,
	} {
		if _, err := Decode(strings.NewReader(input)); err == nil {
			t.Fatal("invalid package config accepted")
		}
	}
	if _, err := Decode(strings.NewReader(`{"listen":":8080","contentPackage":"/tmp/p.json","contentSHA256":"` + strings.Repeat("a", 64) + `"}`)); err != nil {
		t.Fatal(err)
	}
}

func TestScalarConfig(t *testing.T) {
	cfg := Config{Listen: "127.0.0.1:8080", APIEnabled: true, ScalarBundle: "/tmp/scalar.js", ScalarSHA256: strings.Repeat("a", 64)}
	if err := ValidateScalar(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Listen = "0.0.0.0:8080"
	if ValidateScalar(cfg) == nil {
		t.Fatal("nonloopback scalar allowed")
	}
	cfg.Listen = "127.0.0.1:8080"
	cfg.PublicOrigin = "https://example.test"
	if ValidateScalar(cfg) == nil {
		t.Fatal("public scalar allowed")
	}
}

func TestConfigSize(t *testing.T) {
	if _, err := Decode(strings.NewReader(strings.Repeat(" ", 65537))); err == nil {
		t.Fatal("oversized config accepted")
	}
}

func TestAdaptiveConfig(t *testing.T) {
	for _, cfg := range []Config{{AdaptiveMode: true, SurvivalMode: true}, {AdaptiveMode: true, ScalarBundle: "/tmp/scalar.js"}} {
		if ValidatePackage(cfg) == nil {
			t.Fatal("accepted incompatible adaptive mode", cfg)
		}
	}
	if err := ValidatePackage(Config{AdaptiveMode: true}); err != nil {
		t.Fatal(err)
	}
}

func TestPackedCacheConfig(t *testing.T) {
	for _, cfg := range []Config{{PackedCacheMiB: -1}, {PackedCacheMiB: 65}, {PackedCacheMiB: 1}, {AdaptiveMode: true, PackedCacheMiB: 1}} {
		if ValidatePackage(cfg) == nil {
			t.Fatal("accepted invalid cache config", cfg)
		}
	}
	cfg := Config{AdaptiveMode: true, PackedContent: true, PackedCacheMiB: 64, ContentPackage: "/tmp/site.pack", ContentSHA256: strings.Repeat("a", 64)}
	if err := ValidatePackage(cfg); err != nil {
		t.Fatal(err)
	}
}

func TestLiveReloadConfig(t *testing.T) {
	for _, cfg := range []Config{{LiveReload: true}, {LiveReload: true, PackedContent: true, SurvivalMode: true}, {LiveReload: true, PackedContent: true, ScalarBundle: "/tmp/scalar.js"}} {
		if ValidatePackage(cfg) == nil {
			t.Fatal("accepted incompatible live reload", cfg)
		}
	}
}
