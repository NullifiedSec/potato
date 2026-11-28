package content

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLocaleNegotiation(t *testing.T) {
	for _, tc := range []struct{ header, want string }{
		{"", "en"}, {"bn-BD", "bn"}, {"ar-SA", "ar"}, {"en-GB", "en"}, {"fr-CA,ar;q=0.7", "ar"},
		{"bn;q=0.2,ar;q=0.9", "ar"}, {"ar;q=0,bn;q=0.5", "bn"}, {"ja", "en"}, {"ar;q=invalid", "en"},
		{"*", "en"}, {strings.Repeat("a", 1025), "en"},
	} {
		if got := MatchLocale(tc.header); got != tc.want {
			t.Fatalf("%q: got %s want %s", tc.header, got, tc.want)
		}
	}
	if _, ok := Locale("ar-SA"); ok {
		t.Fatal("noncanonical URL locale accepted")
	}
	if Direction("ar") != "rtl" || Direction("bn") != "ltr" {
		t.Fatal("incorrect direction")
	}
}
func TestLocalizedNumbersAndPlurals(t *testing.T) {
	for _, tc := range []struct {
		locale string
		n      int
		want   string
	}{
		{"en", 1, "1 article"}, {"en", 2, "2 articles"}, {"ar", 0, "لا توجد مقالات"}, {"ar", 1, "مقال واحد"}, {"ar", 2, "مقالان"},
		{"ar", 3, "٣ مقالات"}, {"ar", 11, "١١ مقالًا"}, {"ar", 100, "١٠٠ مقال"}, {"bn", 12, "১২টি নিবন্ধ"},
	} {
		if got := ResultCount(tc.locale, tc.n); got != tc.want {
			t.Fatalf("%s/%d: %q want %q", tc.locale, tc.n, got, tc.want)
		}
	}
	d := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ locale, want string }{{"en", "November 25, 2026"}, {"bn", "২৫ নভেম্বর ২০২৬"}, {"ar", "٢٥ نوفمبر ٢٠٢٦"}} {
		if got := Date(tc.locale, d); got != tc.want {
			t.Fatalf("%s date %q want %q", tc.locale, got, tc.want)
		}
	}
}
func TestNormalizedTokens(t *testing.T) {
	for _, tc := range []struct {
		locale, in string
		want       []string
	}{
		{"en", "CAFÉ cafe\u0301 Straße", []string{"café", "café", "strasse"}},
		{"bn", "বাংলা ১২৩", []string{"বাংলা", "123"}},
		{"ar", "التَّرجمة ١٢٣", []string{"الترجمة", "123"}},
		{"ar", "الـبحث ۱۲۳", []string{"البحث", "123"}},
	} {
		if got := TokensFor(tc.locale, tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%q => %q want %q", tc.in, got, tc.want)
		}
	}
}
