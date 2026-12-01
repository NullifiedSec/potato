package site

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	documentation "github.com/NullifiedSec/potato/internal/documentation"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/routing"
	"github.com/NullifiedSec/potato/internal/site/views"
	"github.com/NullifiedSec/potato/internal/strictjson"
)

func compiledDocumentation() *documentation.Artifact {
	raw, err := artifacts.ReadFile("generated/documentation.json")
	if err != nil {
		panic(err)
	}
	if len(raw) > documentation.MaxBytes {
		panic("documentation artifact exceeds limit")
	}
	var doc documentation.Artifact
	if err = strictjson.Decode(raw, &doc); err != nil {
		panic(err)
	}
	if err = doc.Validate(); err != nil {
		panic(err)
	}
	doc.Package.Bundle.PrepareSearch()
	return &doc
}

func registerDocumentation(mux *routing.Registry, logger *slog.Logger, doc *documentation.Artifact) {
	b := &doc.Package.Bundle
	index := func(search bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			values, err := url.ParseQuery(r.URL.RawQuery)
			if err != nil || len(values["q"]) > 1 {
				http.Error(w, "Invalid documentation query", 400)
				return
			}
			query := values.Get("q")
			if !utf8.ValidString(query) || len(query) > content.MaxQueryBytes || len(content.Tokens(query)) > content.MaxQueryTerms {
				http.Error(w, "Invalid documentation query", 400)
				return
			}
			var results []views.DocResult
			if search {
				for _, summary := range b.Search("en", query, time.Time{}) {
					results = append(results, views.DocResult{Title: summary.Title, ID: strings.TrimPrefix(summary.URL, "/en/blog/")})
				}
			}
			w.Header().Set("Content-Language", "en")
			w.Header().Set("X-Robots-Tag", "noindex")
			r = r.WithContext(views.WithSearchPreferences(r.Context(), query, delivery.Profile(values.Get("view"))))
			render(logger, w, r, views.DocumentationIndex(presentation(w, r), doc.Catalog, results, query, search))
		}
	}
	mux.Must(route("documentation.index", "GET /docs", routing.SSR, false), index(false))
	mux.Must(route("documentation.search", "GET /docs/search", routing.SSR, false), index(true))
	// Literal routes avoid overlapping the existing /{locale}/blog pattern.
	for i := range b.Entries {
		entry := &b.Entries[i]
		mux.Must(route("documentation.page."+entry.ID, "GET /docs/"+entry.ID, routing.SSG, false), func(w http.ResponseWriter, r *http.Request) {
			profile := presentation(w, r)
			variant := entry.Variants[privacy.VariantKey(privacy.FromContext(r.Context()), string(profile))]
			w.Header().Set("Content-Language", "en")
			w.Header().Set("X-Robots-Tag", "noindex")
			serveStatic(w, r, "text/html; charset=utf-8", representation{identity: variant.HTML, gzip: variant.Gzip, br: variant.Brotli})
		})
	}
}
