package site

import (
	"net/http/httptest"
	"net/url"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"strings"
	"testing"
)

func TestLocaleHTTP(t *testing.T) {
	h := testHandler()
	get := func(path, lang string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Accept-Language", lang)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Set-Cookie") != "" {
			t.Fatal("locale policy regression")
		}
		return w
	}
	for _, mode := range privacy.Modes() {
		prefix := privacy.Path(mode, "/")
		for _, tc := range []struct {
			path, header, target string
			code                 int
		}{
			{"/", "ar-SA", "/ar/", 302}, {"/?lang=bn&view=terminal&extra=secret", "ar", "/bn/?view=terminal", 302},
			{"/blog", "bn-BD", "/bn/blog", 302}, {"/ar?view=enhanced", "en", "/ar/?view=enhanced", 302},
			{"/?lang=xx", "ar", "", 400}, {"/unknown", "ar", "", 404},
		} {
			w := get(privacy.Path(mode, tc.path), tc.header)
			if w.Code != tc.code {
				t.Fatalf("%s%s: %d want %d", prefix, tc.path, w.Code, tc.code)
			}
			if tc.target != "" && w.Header().Get("Location") != privacy.Path(mode, tc.target) {
				t.Fatalf("wrong redirect: %s", w.Header().Get("Location"))
			}
		}
		w := get(prefix, "en")
		if w.Code != 200 || !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "Accept-Language") {
			t.Fatal("root negotiation missing Vary")
		}
		landing := get(privacy.Path(mode, "/ar/?view=enhanced"), "bn")
		if landing.Code != 200 || landing.Header().Get("Content-Language") != "ar" || !strings.Contains(landing.Body.String(), "أساس المحرك") {
			t.Fatal("localized landing missing")
		}
		for _, p := range delivery.Profiles() {
			w = get(privacy.Path(mode, "/ar/blog/engine-fixture?view="+string(p)), "bn")
			body := w.Body.String()
			if w.Code != 200 || w.Header().Get("Content-Language") != "ar" || !strings.Contains(body, `<html lang="ar" dir="rtl">`) || !strings.Contains(body, "مقال تجريبي للمحرك") {
				t.Fatal("explicit Arabic route not authoritative")
			}
			if !strings.Contains(body, `href="`+privacy.Path(mode, "/ar/blog")+`"`) {
				t.Fatal("language navigation escaped mode")
			}
			w = get(privacy.Path(mode, "/ar/search?q="+url.QueryEscape("الترجمة 123")), "en")
			if w.Code != 200 || !strings.Contains(w.Body.String(), privacy.Path(mode, "/ar/blog/engine-fixture")) {
				t.Fatal("Arabic normalized search failed")
			}
		}
		if get(privacy.Path(mode, "/ar/blog/scheduled-fixture"), "en").Code != 404 || get(privacy.Path(mode, "/ar/blog/rich-fixture"), "en").Code != 404 {
			t.Fatal("missing translation fell back or leaked")
		}
	}
}
