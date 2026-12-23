package delivery

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

var (
	benchDecision Decision
	benchEncoding Encoding
	benchOK       bool
)

func benchRequest(path, ua, save, hint, accept string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if ua != "" {
		r.Header.Set("User-Agent", ua)
	}
	if save != "" {
		r.Header.Set("Save-Data", save)
	}
	if hint != "" {
		r.Header.Set("Sec-CH-Prefers-Reduced-Data", hint)
	}
	if accept != "" {
		r.Header.Set("Accept-Encoding", accept)
	}
	return r
}

func BenchmarkNegotiate(b *testing.B) {
	cases := []struct {
		name string
		req  *http.Request
	}{
		{"unknown", benchRequest("/", "", "", "", "")},
		{"lynx", benchRequest("/", "Lynx/2.9.2 libwww-FM/2.14", "", "", "")},
		{"chrome-no-hint", benchRequest("/", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140.0.0.0 Safari/537.36", "", "", "")},
		{"chrome-enhanced", benchRequest("/", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140.0.0.0 Safari/537.36", "", "no-preference", "")},
		{"save-data", benchRequest("/", "Mozilla/5.0 Chrome/140.0", "on", "no-preference", "")},
		{"explicit-view", benchRequest("/?view=enhanced", "Mozilla/5.0 Chrome/140.0", "on", "", "")},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				benchDecision = Negotiate(tc.req)
			}
			if benchDecision.Profile == "" {
				b.Fatal("empty profile")
			}
		})
	}
}

func BenchmarkNegotiateParallel(b *testing.B) {
	req := benchRequest("/", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140.0.0.0 Safari/537.36", "", "no-preference", "")
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if d := Negotiate(req); d.Profile != Enhanced {
				b.Errorf("got %s", d.Profile)
				return
			}
		}
	})
}

func BenchmarkEncodingFor(b *testing.B) {
	cases := []struct {
		name   string
		header http.Header
		gzip   bool
		prefer bool
	}{
		{"missing", http.Header{}, true, false},
		{"gzip-identity", http.Header{"Accept-Encoding": []string{"gzip, deflate, br"}}, true, false},
		{"prefer-gzip", http.Header{"Accept-Encoding": []string{"gzip, br"}}, true, true},
		{"identity-only", http.Header{"Accept-Encoding": []string{"identity"}}, true, false},
		{"reject-all", http.Header{"Accept-Encoding": []string{"*;q=0"}}, true, false},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				benchEncoding, benchOK = EncodingFor(tc.header, tc.gzip, tc.prefer)
			}
		})
	}
}

func BenchmarkSelectEncoding(b *testing.B) {
	header := http.Header{"Accept-Encoding": []string{"br;q=1.0, gzip;q=0.8, identity;q=0.5"}}
	order := []Encoding{Brotli, Gzip, Identity}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchEncoding, benchOK = SelectEncoding(header, order)
	}
	if !benchOK || benchEncoding != Brotli {
		b.Fatalf("got %s ok=%t", benchEncoding, benchOK)
	}
}
