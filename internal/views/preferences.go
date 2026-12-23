package views

import (
	"context"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/a-h/templ"
	"net/url"
)

type searchPreferences struct{ query, view string }
type searchPreferencesKey struct{}

// Search context is request-local; static pages retain their original URLs.
func WithSearchPreferences(ctx context.Context, query string, view delivery.Profile) context.Context {
	switch view {
	case delivery.Terminal, delivery.Lightweight, delivery.Enhanced:
	default:
		view = ""
	}
	return context.WithValue(ctx, searchPreferencesKey{}, searchPreferences{query, string(view)})
}
func searchPrefs(ctx context.Context) searchPreferences {
	p, _ := ctx.Value(searchPreferencesKey{}).(searchPreferences)
	return p
}
func SearchView(ctx context.Context) string { return searchPrefs(ctx).view }
func PresentationURL(ctx context.Context, view string) templ.SafeURL {
	q := url.Values{}
	if p := searchPrefs(ctx); p.query != "" {
		q.Set("q", p.query)
	}
	if view != "" {
		q.Set("view", view)
	}
	return templ.URL("?" + q.Encode())
}
