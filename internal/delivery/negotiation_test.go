package delivery

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNegotiation(t *testing.T) {
	for _, tc := range []struct {
		name, query, ua, save, hint string
		want                        Profile
		explicit                    bool
	}{
		{"unknown", "", "", "", "", Lightweight, false},
		{"lynx", "", "Lynx/2.9.2", "", "", Terminal, false},
		{"w3m", "", "w3m/0.5.3", "", "", Terminal, false},
		{"modern UA insufficient", "", "Mozilla/5.0 Chrome/140.0", "", "", Lightweight, false},
		{"enhanced evidence", "", "Mozilla/5.0 Chrome/140.0", "", "no-preference", Enhanced, false},
		{"data saving", "", "Mozilla/5.0 Chrome/140.0", "on", "no-preference", Lightweight, false},
		{"explicit", "?view=enhanced", "Mozilla/5.0", "on", "", Enhanced, true},
		{"explicit terminal", "?view=terminal", "Mozilla/5.0 Chrome/140.0", "", "", Terminal, true},
		{"invalid", "?view=invalid", "", "", "", Lightweight, false},
		{"explicit enhanced on text client", "?view=enhanced", "Lynx/2.9", "", "", Enhanced, true},
		{"reduced data hint", "", "Mozilla/5.0 Chrome/140.0", "", "reduce", Lightweight, false},
		{"explicit lightweight", "?view=lightweight", "Lynx/2.9", "", "", Lightweight, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/"+tc.query, nil)
			r.Header.Set("User-Agent", tc.ua)
			r.Header.Set("Save-Data", tc.save)
			r.Header.Set("Sec-CH-Prefers-Reduced-Data", tc.hint)
			d := Negotiate(r)
			if d.Profile != tc.want || d.Explicit != tc.explicit || d.Score < 0 || d.Score > 100 {
				t.Fatalf("got %+v want %s explicit=%t", d, tc.want, tc.explicit)
			}
		})
	}
}

func TestEncoding(t *testing.T) {
	for _, tc := range []struct {
		name              string
		header            []string
		available, prefer bool
		want              Encoding
		ok                bool
	}{
		{"absent", nil, true, true, Identity, true},
		{"empty", []string{""}, true, true, Identity, true},
		{"gzip", []string{"gzip"}, true, true, Gzip, true},
		{"dynamic equal", []string{"gzip"}, true, false, Identity, true},
		{"gzip lower", []string{"gzip;q=0.5"}, true, true, Identity, true},
		{"gzip higher", []string{"gzip;q=0.9, identity;q=0.1"}, true, false, Gzip, true},
		{"excluded", []string{"gzip;q=0"}, true, true, Identity, true},
		{"wildcard", []string{"*;q=1"}, true, true, Gzip, true},
		{"explicit exclusion", []string{"*;q=1, gzip;q=0"}, true, true, Identity, true},
		{"identity excluded", []string{"identity;q=0, gzip"}, true, false, Gzip, true},
		{"none", []string{"*;q=0"}, true, true, "", false},
		{"explicit identity", []string{"*;q=0, identity;q=1"}, true, true, Identity, true},
		{"unsupported", []string{"br, identity;q=0"}, true, true, "", false},
		{"gzip unavailable", []string{"gzip, identity;q=0"}, false, true, "", false},
		{"malformed", []string{"gzip;q=1.001"}, true, true, Identity, true},
		{"multiple", []string{"gzip;q=0", "identity;q=0"}, true, true, "", false},
		{"duplicates", []string{"gzip, gzip;q=0"}, true, true, Identity, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := make(http.Header)
			for _, v := range tc.header {
				h.Add("Accept-Encoding", v)
			}
			got, ok := EncodingFor(h, tc.available, tc.prefer)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("got %s %t", got, ok)
			}
		})
	}
}

func TestBrotliNegotiation(t *testing.T) {
	order := []Encoding{Brotli, Gzip, Identity}
	for _, tc := range []struct {
		h    string
		want Encoding
		ok   bool
	}{
		{"br,gzip", Brotli, true},
		{"br;q=0,gzip", Gzip, true},
		{"br;q=0.5,gzip;q=0.8,identity;q=0.1", Gzip, true},
		{"br;q=0.8", Identity, true},
		{"*;q=1,br;q=0", Gzip, true},
		{"*;q=0,br", Brotli, true},
		{"br,br;q=0,identity;q=0,gzip;q=0", "", false},
		{"br;q=1.001,identity;q=0", "", false},
	} {
		h := make(http.Header)
		h.Set("Accept-Encoding", tc.h)
		got, ok := SelectEncoding(h, order)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("%s: got %s %t", tc.h, got, ok)
		}
	}
}
