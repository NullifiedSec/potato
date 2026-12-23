package privacy

import (
	"context"
	"testing"
)

var (
	benchMode Mode
	benchPath string
	benchKey  string
)

func BenchmarkSplit(b *testing.B) {
	cases := []struct {
		name, path string
		want       Mode
	}{
		{"standard", "/en/blog/engine-fixture", Standard},
		{"private", "/private/en/blog/engine-fixture", Private},
		{"strict", "/strict/en/blog/engine-fixture", Strict},
		{"private-root", "/private", Private},
		{"strict-slash", "/strict/", Strict},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				benchMode, benchPath = Split(tc.path)
			}
			if benchMode != tc.want {
				b.Fatalf("got %s want %s", benchMode, tc.want)
			}
		})
	}
}

func BenchmarkPath(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchPath = Path(Private, "/en/blog/engine-fixture")
	}
	if benchPath != "/private/en/blog/engine-fixture" {
		b.Fatal(benchPath)
	}
}

func BenchmarkContextMode(b *testing.B) {
	ctx := WithMode(context.Background(), Strict)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchMode = FromContext(ctx)
	}
	if benchMode != Strict {
		b.Fatal(benchMode)
	}
}

func BenchmarkVariantKey(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchKey = VariantKey(Private, "lightweight")
	}
	if benchKey != "private-lightweight" {
		b.Fatal(benchKey)
	}
}

func BenchmarkSplitParallel(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			mode, local := Split("/strict/en/search")
			if mode != Strict || local != "/en/search" {
				b.Errorf("%s %s", mode, local)
				return
			}
		}
	})
}
