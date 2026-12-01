package site

import (
	"encoding/xml"
	"fmt"
	"html"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/routing"
)

type discovery struct{ origin string }

func (d discovery) enabled(r *http.Request) bool {
	return d.origin != "" && privacy.FromContext(r.Context()) == privacy.Standard
}

// Canonical and alternate URLs never depend on request Host or forwarded headers.
func (d discovery) page(w http.ResponseWriter, r *http.Request, path string, alternates map[string]string) {
	if !d.enabled(r) {
		return
	}
	h := w.Header()
	h.Del("X-Robots-Tag")
	h.Add("Link", fmt.Sprintf("<%s%s>; rel=\"canonical\"", d.origin, path))
	for _, locale := range content.Locales() {
		if p, ok := alternates[locale]; ok {
			h.Add("Link", fmt.Sprintf("<%s%s>; rel=\"alternate\"; hreflang=\"%s\"", d.origin, p, locale))
		}
	}
}
func (d discovery) article(w http.ResponseWriter, r *http.Request, b *content.Bundle, e *content.Entry, now time.Time) {
	if !d.enabled(r) || !e.Searchable(now) {
		return
	}
	alternates := map[string]string{}
	for _, candidate := range b.Entries {
		if candidate.ID == e.ID && candidate.Searchable(now) {
			alternates[candidate.Locale] = candidate.URL()
		}
	}
	d.page(w, r, e.URL(), alternates)
}
func localizedPaths(suffix string) map[string]string {
	out := map[string]string{}
	for _, code := range content.Locales() {
		out[code] = "/" + code + suffix
	}
	return out
}
func (d discovery) feeds(w http.ResponseWriter, r *http.Request, locale string) {
	if !d.enabled(r) {
		return
	}
	for _, f := range []struct{ path, mime string }{{"/rss.xml", "application/rss+xml"}, {"/feed.xml", "application/atom+xml"}} {
		w.Header().Add("Link", fmt.Sprintf("<%s/%s%s>; rel=\"alternate\"; type=\"%s\"", d.origin, locale, f.path, f.mime))
	}
}

type sitemap struct {
	XMLName xml.Name     `xml:"urlset"`
	NS      string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}
type sitemapURL struct {
	Loc string `xml:"loc"`
}
type rssDocument struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}
type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Language    string    `xml:"language"`
	Items       []rssItem `xml:"item"`
}
type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Description string `xml:"description,omitempty"`
	PubDate     string `xml:"pubDate,omitempty"`
}
type atomDocument struct {
	XMLName xml.Name    `xml:"feed"`
	NS      string      `xml:"xmlns,attr"`
	Lang    string      `xml:"xml:lang,attr"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Author  atomAuthor  `xml:"author"`
	Links   []atomLink  `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}
type atomAuthor struct {
	Name string `xml:"name"`
}
type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}
type atomEntry struct {
	ID        string      `xml:"id"`
	Title     string      `xml:"title"`
	Updated   string      `xml:"updated"`
	Published string      `xml:"published"`
	Link      atomLink    `xml:"link"`
	Summary   string      `xml:"summary,omitempty"`
	Author    *atomAuthor `xml:"author,omitempty"`
}

func discoveryBody(w http.ResponseWriter, r *http.Request, kind string, body []byte) {
	w.Header().Add("Vary", "Accept-Encoding")
	if _, ok := delivery.EncodingFor(r.Header, false, false); !ok {
		w.WriteHeader(http.StatusNotAcceptable)
		return
	}
	writeResponse(w, r, kind, body)
}
func discoveryXML(w http.ResponseWriter, r *http.Request, kind string, v any) {
	body, err := xml.Marshal(v)
	if err != nil {
		http.Error(w, "Discovery generation failed", 500)
		return
	}
	discoveryBody(w, r, kind, append([]byte(xml.Header), body...))
}

func (d discovery) register(mux *routing.Registry, b *content.Bundle, clock func() time.Time) {
	var cached *sitemapCache
	if d.origin != "" {
		cached = newSitemapCache(b)
	}
	mux.Must(routing.Contract{ID: "discovery.robots", Pattern: "GET /robots.txt", Kind: routing.Discovery, Cache: routing.NoStore, Scope: routing.StandardOnly, Content: false}, func(w http.ResponseWriter, r *http.Request) {
		if privacy.FromContext(r.Context()) != privacy.Standard {
			http.NotFound(w, r)
			return
		}
		body := "User-agent: *\nDisallow: /\n"
		if d.enabled(r) {
			// Allow crawling noindex pages so crawlers can actually see that directive.
			body = "User-agent: *\nAllow: /\nSitemap: " + d.origin + "/sitemap.xml\n"
		}
		discoveryBody(w, r, "text/plain; charset=utf-8", []byte(body))
	})
	mux.Must(routing.Contract{ID: "discovery.sitemap", Pattern: "GET /sitemap.xml", Kind: routing.Discovery, Cache: routing.NoStore, Scope: routing.StandardOnly, Content: true}, func(w http.ResponseWriter, r *http.Request) {
		if !d.enabled(r) {
			http.NotFound(w, r)
			return
		}
		now := clock()
		// Negotiate before building or retaining any bytes.
		w.Header().Add("Vary", "Accept-Encoding")
		if _, ok := delivery.EncodingFor(r.Header, false, false); !ok {
			w.WriteHeader(406)
			return
		}
		// Credential-bearing requests never consult this shared snapshot.
		build := func() ([]byte, error) { return sitemapBytes(d.origin, b, now) }
		var body []byte
		var err error
		if len(r.Header.Values("Cookie")) != 0 || len(r.Header.Values("Authorization")) != 0 || len(r.Header.Values("Proxy-Authorization")) != 0 {
			body, err = build()
		} else {
			body, err = cached.get(now, build)
		}
		if err == errSitemapCapacity {
			http.Error(w, "Sitemap capacity exceeded", 503)
			return
		}
		if err != nil {
			http.Error(w, "Discovery generation failed", 500)
			return
		}
		writeResponse(w, r, "application/xml; charset=utf-8", body)
	})
	for _, code := range content.Locales() {
		for _, kind := range []string{"rss.xml", "feed.xml"} {
			mux.Must(routing.Contract{ID: "discovery." + code + "." + kind, Pattern: "GET /" + code + "/" + kind, Kind: routing.Discovery, Cache: routing.NoStore, Scope: routing.StandardOnly, Content: true}, func(w http.ResponseWriter, r *http.Request) {
				if !d.enabled(r) {
					http.NotFound(w, r)
					return
				}
				now := clock().UTC()
				entries := feedEntries(b, code, now)
				label := content.LabelsFor(code)
				blog := d.origin + "/" + code + "/blog"
				w.Header().Set("Content-Language", code)
				if kind == "rss.xml" {
					doc := rssDocument{Version: "2.0", Channel: rssChannel{Title: label.Blog, Link: blog, Description: label.HomeDescription, Language: code}}
					for _, e := range entries {
						link := d.origin + e.URL()
						doc.Channel.Items = append(doc.Channel.Items, rssItem{Title: e.Title, Link: link, GUID: link, Description: html.EscapeString(e.Description), PubDate: e.Window.PublishAt.UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT")})
					}
					discoveryXML(w, r, "application/rss+xml; charset=utf-8", doc)
				} else {
					self := d.origin + "/" + code + "/feed.xml"
					// Entry timestamps use declared publication instants, not inferred source modification dates.
					doc := atomDocument{NS: "http://www.w3.org/2005/Atom", Lang: code, ID: self, Title: label.Blog, Updated: feedUpdated(b, code, now).Format(time.RFC3339), Author: atomAuthor{Name: strings.TrimPrefix(d.origin, "https://")}, Links: []atomLink{{self, "self"}, {blog, "alternate"}}}
					for _, e := range entries {
						link := d.origin + e.URL()
						date := e.Window.PublishAt.UTC().Format(time.RFC3339)
						item := atomEntry{ID: link, Title: e.Title, Updated: date, Published: date, Link: atomLink{link, "alternate"}, Summary: e.Description}
						if e.Author != "" {
							item.Author = &atomAuthor{Name: e.Author}
						}
						doc.Entries = append(doc.Entries, item)
					}
					discoveryXML(w, r, "application/atom+xml; charset=utf-8", doc)
				}
			})
		}
	}
}

// Only dated and currently indexable entries enter feeds. Keep at most 50
// entries with bounded selection storage, sorted newest first.
func feedEntries(b *content.Bundle, locale string, now time.Time) []*content.Entry {
	const capEntries = 50
	out := make([]*content.Entry, 0, capEntries)
	newer := func(a, b *content.Entry) bool {
		if a.Window.PublishAt.Equal(*b.Window.PublishAt) {
			return a.ID < b.ID
		}
		return a.Window.PublishAt.After(*b.Window.PublishAt)
	}
	for i := range b.Entries {
		e := &b.Entries[i]
		if e.Locale != locale || !e.Searchable(now) || e.Window.PublishAt == nil {
			continue
		}
		j := sort.Search(len(out), func(j int) bool { return newer(e, out[j]) })
		if j == capEntries {
			continue
		}
		if len(out) < capEntries {
			out = append(out, nil)
		}
		copy(out[j+1:], out[j:])
		out[j] = e
	}
	return out
}

func feedUpdated(b *content.Bundle, locale string, now time.Time) time.Time {
	var latest time.Time
	for _, e := range b.Entries {
		if e.Locale != locale || !e.Indexable || (e.Status != content.Published && e.Status != content.Scheduled) || e.Window.PublishAt == nil {
			continue
		}
		for _, event := range []*time.Time{e.Window.PublishAt, e.Window.ExpireAt} {
			if event != nil && !event.After(now) && event.After(latest) {
				latest = event.UTC()
			}
		}
	}
	// No declared feed transition exists for an empty initial feed.
	if latest.IsZero() {
		return now.UTC()
	}
	return latest
}
