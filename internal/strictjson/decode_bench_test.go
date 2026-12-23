package strictjson

import (
	"encoding/json"
	"testing"
)

type benchConfig struct {
	DiagnosticsDir string `json:"diagnosticsDir,omitempty"`
	LiveReload     bool   `json:"liveReload,omitempty"`
	PackedCacheMiB int    `json:"packedCacheMiB,omitempty"`
	AdaptiveMode   bool   `json:"adaptiveMode,omitempty"`
	PackedContent  bool   `json:"packedContent,omitempty"`
	SurvivalMode   bool   `json:"survivalMode,omitempty"`
	ScalarBundle   string `json:"scalarBundle,omitempty"`
	ScalarSHA256   string `json:"scalarSHA256,omitempty"`
	APIEnabled     bool   `json:"apiEnabled,omitempty"`
	Listen         string `json:"listen"`
	PublicOrigin   string `json:"publicOrigin,omitempty"`
	ContentPackage string `json:"contentPackage,omitempty"`
	ContentSHA256  string `json:"contentSHA256,omitempty"`
}

type benchMetadata struct {
	Slug        string            `json:"slug"`
	Status      string            `json:"status"`
	Title       string            `json:"title"`
	Author      string            `json:"author"`
	Tags        []string          `json:"tags"`
	Indexable   bool              `json:"indexable"`
	Publication map[string]string `json:"publication"`
}

var (
	benchCfg  benchConfig
	benchMeta benchMetadata
	benchErr  error
)

var (
	smallConfig = []byte(`{"listen":"127.0.0.1:8080"}`)
	fullConfig  = []byte(`{
  "listen": "127.0.0.1:8080",
  "publicOrigin": "https://example.test",
  "apiEnabled": true,
  "packedCacheMiB": 8,
  "adaptiveMode": true,
  "diagnosticsDir": "/var/lib/potato/diagnostics",
  "contentPackage": "content.potato",
  "contentSHA256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
}`)
	articleMeta = []byte(`{
  "slug": "engine-fixture",
  "status": "published",
  "title": "Engine fixture article",
  "author": "Potato",
  "tags": ["engine", "fixture", "benchmark"],
  "indexable": true,
  "publication": {"publishAt": "2026-01-01T00:00:00Z", "expireAt": "2027-01-01T00:00:00Z"}
}`)
)

func BenchmarkDecode(b *testing.B) {
	cases := []struct {
		name string
		data []byte
		dst  func() any
	}{
		{"small-config", smallConfig, func() any { return new(benchConfig) }},
		{"full-config", fullConfig, func() any { return new(benchConfig) }},
		{"article-metadata", articleMeta, func() any { return new(benchMetadata) }},
	}
	for _, tc := range cases {
		b.Run("strictjson/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				dst := tc.dst()
				benchErr = Decode(tc.data, dst)
				if cfg, ok := dst.(*benchConfig); ok {
					benchCfg = *cfg
				} else {
					benchMeta = *dst.(*benchMetadata)
				}
			}
			if benchErr != nil {
				b.Fatal(benchErr)
			}
		})
		b.Run("encoding-json/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				dst := tc.dst()
				benchErr = json.Unmarshal(tc.data, dst)
				if cfg, ok := dst.(*benchConfig); ok {
					benchCfg = *cfg
				} else {
					benchMeta = *dst.(*benchMetadata)
				}
			}
			if benchErr != nil {
				b.Fatal(benchErr)
			}
		})
	}
}

func BenchmarkDecodeParallel(b *testing.B) {
	b.Run("strictjson", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				var cfg benchConfig
				if err := Decode(fullConfig, &cfg); err != nil || cfg.Listen == "" {
					b.Error(err, cfg)
					return
				}
			}
		})
	})
	b.Run("encoding-json", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				var cfg benchConfig
				if err := json.Unmarshal(fullConfig, &cfg); err != nil || cfg.Listen == "" {
					b.Error(err, cfg)
					return
				}
			}
		})
	})
}
