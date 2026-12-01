package site

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"time"
	"unicode/utf8"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/hotcache"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/routing"
	"github.com/NullifiedSec/potato/internal/site/views"
)

func compiledContent() *content.Bundle {
	data, err := artifacts.ReadFile("generated/content.json")
	if err != nil {
		panic(err)
	}
	var bundle content.Bundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		panic(err)
	}
	if bundle.Version != content.BundleVersion {
		panic("unsupported content bundle version")
	}
	bundle.PrepareSearch()
	return &bundle
}

func registerContent(mux *routing.Registry, logger *slog.Logger, now func() time.Time, seo discovery, bundle *content.Bundle, packed *content.Packed, cache *hotcache.Cache) {
	seo.register(mux, bundle, now)
	mux.Must(route("content.redirect", "GET /blog", routing.Redirect, false), func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Accept-Language")
		locale, ok := requestedLocale(r)
		if !ok {
			http.Error(w, "Unsupported locale", 400)
			return
		}
		redirectLocale(w, r, locale, "/blog")
	})
	for _, locale := range content.Locales() {
		// Explicit exact route prevents the mux from emitting an unscoped slash redirect.
		mux.Must(route("locale.redirect"+"."+locale, "GET /"+locale, routing.Redirect, false), func(w http.ResponseWriter, r *http.Request) {
			redirectLocale(w, r, locale, "/")
		})
		mux.Must(route("locale.home"+"."+locale, "GET /"+locale+"/{$}", routing.SSR, false), func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Language", locale)
			seo.page(w, r, "/"+locale+"/", localizedPaths("/"))
			render(logger, w, r, views.LocalizedHome(presentation(w, r), locale, content.LabelsFor(locale)))
		})
	}

	mux.Must(route("content.media", "GET /{locale}/blog/{id}/assets/{hash}/{name}", routing.Media, true), func(w http.ResponseWriter, r *http.Request) {
		entry, ok := bundle.Find(r.PathValue("locale"), r.PathValue("id"), now())
		if !ok {
			http.NotFound(w, r)
			return
		}
		asset, ok := entry.Media[r.PathValue("hash")+"/"+r.PathValue("name")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Add("Vary", "Accept-Encoding")
		if _, ok := delivery.EncodingFor(r.Header, false, false); !ok {
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
		w.Header().Set("X-Robots-Tag", "noindex")
		if packed != nil {
			span, ok := packed.Media(entry, r.PathValue("hash")+"/"+r.PathValue("name"))
			if !ok {
				http.Error(w, "Internal Server Error", 500)
				return
			}
			servePacked(logger, w, r, packed, cache, span, asset.Type)
			return
		}
		writeResponse(w, r, asset.Type, asset.Data)
	})

	mux.Must(route("content.article", "GET /{locale}/blog/{id}", routing.Article, true), func(w http.ResponseWriter, r *http.Request) {
		locale := r.PathValue("locale")
		instant := now()
		entry, ok := bundle.Find(locale, r.PathValue("id"), instant)
		if !ok {
			http.NotFound(w, r)
			return
		}
		p := presentation(w, r)
		variant, ok := entry.Variants[privacy.VariantKey(privacy.FromContext(r.Context()), string(p))]
		if !ok {
			http.Error(w, "Internal Server Error", 500)
			return
		}
		w.Header().Set("Content-Language", locale)
		if !entry.Indexable || entry.Status == content.Unlisted {
			w.Header().Set("X-Robots-Tag", "noindex")
		}
		if packed != nil {
			spans, ok := packed.Variant(entry, privacy.VariantKey(privacy.FromContext(r.Context()), string(p)))
			if !ok {
				http.Error(w, "Internal Server Error", 500)
				return
			}
			w.Header().Add("Vary", "Accept-Encoding")
			enc, span, ok := packedEncoding(r, spans)
			if !ok {
				w.WriteHeader(406)
				return
			}
			seo.article(w, r, bundle, entry, instant)
			if enc != delivery.Identity {
				w.Header().Set("Content-Encoding", string(enc))
			}
			servePacked(logger, w, r, packed, cache, span, "text/html; charset=utf-8")
			return
		}
		data := representation{identity: variant.HTML, gzip: variant.Gzip, br: variant.Brotli}
		order := data.order()
		if _, ok := delivery.SelectEncoding(r.Header, order[:]); ok {
			seo.article(w, r, bundle, entry, instant)
		}
		serveStatic(w, r, "text/html; charset=utf-8", data)
	})
	mux.Must(route("content.list", "GET /{locale}/blog", routing.SSR, true), func(w http.ResponseWriter, r *http.Request) {
		locale := r.PathValue("locale")
		labels, ok := content.Locale(locale)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Language", locale)
		seo.page(w, r, "/"+locale+"/blog", localizedPaths("/blog"))
		seo.feeds(w, r, locale)
		r = r.WithContext(views.WithSearchPreferences(r.Context(), "", delivery.Profile(r.URL.Query().Get("view"))))
		render(logger, w, r, views.ContentList(presentation(w, r), locale, labels, bundle.List(locale, now()), false, ""))
	})
	mux.Must(route("content.search", "GET /{locale}/search", routing.SSR, true), func(w http.ResponseWriter, r *http.Request) {
		locale := r.PathValue("locale")
		labels, ok := content.Locale(locale)
		if !ok {
			http.NotFound(w, r)
			return
		}
		values, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(values["q"]) > 1 {
			http.Error(w, "Invalid search query", 400)
			return
		}
		query := values.Get("q")
		if !utf8.ValidString(query) {
			http.Error(w, "Invalid search query", 400)
			return
		}
		r = r.WithContext(views.WithSearchPreferences(r.Context(), query, delivery.Profile(values.Get("view"))))
		if len(query) > content.MaxQueryBytes || len(content.TokensFor(locale, query)) > content.MaxQueryTerms {
			http.Error(w, "Search query too long", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Language", locale)
		w.Header().Set("X-Robots-Tag", "noindex")
		render(logger, w, r, views.ContentList(presentation(w, r), locale, labels, bundle.Search(locale, query, now()), true, query))
	})
}
