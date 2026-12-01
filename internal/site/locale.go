package site

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
)

func requestedLocale(r *http.Request) (string, bool) {
	if r.URL.Query().Has("lang") {
		code := r.URL.Query().Get("lang")
		_, ok := content.Locale(code)
		return code, ok
	}
	return content.MatchLocale(strings.Join(r.Header.Values("Accept-Language"), ",")), true
}

func redirectLocale(w http.ResponseWriter, r *http.Request, locale, suffix string) {
	target := privacy.Link(r.Context(), "/"+locale+suffix)
	q := url.Values{}
	// Only preserve a validated presentation choice, never arbitrary query data.
	switch p := delivery.Profile(r.URL.Query().Get("view")); p {
	case delivery.Terminal, delivery.Lightweight, delivery.Enhanced:
		q.Set("view", string(p))
	}
	if s := q.Encode(); s != "" {
		target += "?" + s
	}
	w.Header().Set("Content-Language", locale)
	http.Redirect(w, r, target, http.StatusFound)
}
