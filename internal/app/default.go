// Package app is the application-owned composition root. Declare pages,
// fragments and process hooks here; the engine consumes the same definition
// at build time and runtime.
package app

import (
	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/views"
	"github.com/a-h/templ"
	"net/http"
	"time"
)

func Definition() application.Definition {
	return application.Definition{Pages: []application.Page{
		{Pattern: "GET /{$}", ID: "home", Mode: application.SSG, Static: views.Home},
		{Pattern: "GET /demo/ssr", ID: "ssr", Mode: application.SSR, Dynamic: func(_ *http.Request, p delivery.Profile, t time.Time, _ templ.Component) templ.Component {
			return views.ServerPage(p, t.UTC().Format(time.RFC3339))
		}},
		{Pattern: "GET /demo/hybrid", ID: "hybrid", Mode: application.Hybrid, Fragment: "intro", Dynamic: func(_ *http.Request, p delivery.Profile, t time.Time, f templ.Component) templ.Component {
			return views.HybridPage(p, f, t.UTC().Format(time.RFC3339))
		}},
	}, Fragments: map[string]templ.Component{"intro": views.Intro()}, Documentation: true}
}
