package ssg

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"path"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/NullifiedSec/potato/delivery"
	"github.com/a-h/templ"
)

const (
	// ContentType is the packed HTML media type.
	ContentType = "text/html; charset=utf-8"
	// DefaultCacheControl is the safe revalidation policy used when no
	// Cache-Control option is supplied.
	DefaultCacheControl = "public, max-age=0, must-revalidate"
)

// RenderFunc produces a templ component for one build. The returned
// component is rendered once during [Site.Build].
type RenderFunc func(context.Context) (templ.Component, error)

// Option configures a [Site] or [Packer].
type Option func(*Site)

// WithCacheControl sets the Cache-Control header written by
// [Bundle.Handler]. An empty value restores [DefaultCacheControl].
func WithCacheControl(value string) Option {
	return func(s *Site) {
		s.cacheControl = value
	}
}

// WithGzipSidecars controls whether [Bundle.WriteDir] writes .gz files
// next to each HTML document. Sidecars are enabled by default.
func WithGzipSidecars(enabled bool) Option {
	return func(s *Site) {
		s.gzipSidecars = enabled
	}
}

// Site registers static pages and packs them into an immutable [Bundle].
type Site struct {
	mu           sync.Mutex
	cacheControl string
	gzipSidecars bool
	pages        []page
	index        map[string]int
}

// Packer is the historical name for [Site].
type Packer = Site

// New returns an empty site. Options apply to every bundle built from it.
func New(opts ...Option) *Site {
	s := &Site{
		cacheControl: DefaultCacheControl,
		gzipSidecars: true,
		index:        make(map[string]int),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if strings.TrimSpace(s.cacheControl) == "" {
		s.cacheControl = DefaultCacheControl
	}
	return s
}

// NewPacker is an alias for [New].
func NewPacker(opts ...Option) *Packer { return New(opts...) }

type page struct {
	path      string
	component templ.Component
	render    RenderFunc
	html      []byte
}

// Page registers a templ component at a literal route.
func (s *Site) Page(route string, component templ.Component) error {
	if component == nil {
		return fmt.Errorf("ssg: nil component for %q", route)
	}
	return s.add(page{path: route, component: component})
}

// PageFunc registers a render callback at a literal route.
func (s *Site) PageFunc(route string, render RenderFunc) error {
	if render == nil {
		return fmt.Errorf("ssg: nil render function for %q", route)
	}
	return s.add(page{path: route, render: render})
}

// Bytes registers already-rendered HTML at a literal route. The slice is
// copied so later caller mutation cannot change the packed output.
func (s *Site) Bytes(route string, html []byte) error {
	if html == nil {
		return fmt.Errorf("ssg: nil HTML for %q", route)
	}
	copied := append([]byte(nil), html...)
	return s.add(page{path: route, html: copied})
}

func (s *Site) add(p page) error {
	route, err := normalizeRoute(p.path)
	if err != nil {
		return err
	}
	p.path = route
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.index[route]; exists {
		return fmt.Errorf("ssg: duplicate route %q", route)
	}
	s.index[route] = len(s.pages)
	s.pages = append(s.pages, p)
	return nil
}

// Build renders every registered route once and returns an immutable bundle.
func (s *Site) Build(ctx context.Context) (*Bundle, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	pages := append([]page(nil), s.pages...)
	cacheControl := s.cacheControl
	gzipSidecars := s.gzipSidecars
	s.mu.Unlock()

	entries := make(map[string]Entry, len(pages))
	routes := make([]string, 0, len(pages))
	for _, p := range pages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		html, err := renderPage(ctx, p)
		if err != nil {
			return nil, err
		}
		entry, err := pack(p.path, html)
		if err != nil {
			return nil, err
		}
		entries[p.path] = entry
		routes = append(routes, p.path)
	}
	return &Bundle{
		entries:      entries,
		routes:       routes,
		cacheControl: cacheControl,
		gzipSidecars: gzipSidecars,
	}, nil
}

func renderPage(ctx context.Context, p page) ([]byte, error) {
	switch {
	case p.html != nil:
		return append([]byte(nil), p.html...), nil
	case p.render != nil:
		component, err := p.render(ctx)
		if err != nil {
			return nil, fmt.Errorf("ssg: render %s: %w", p.path, err)
		}
		if component == nil {
			return nil, fmt.Errorf("ssg: nil component for %q", p.path)
		}
		return renderComponent(ctx, p.path, component)
	case p.component != nil:
		return renderComponent(ctx, p.path, p.component)
	default:
		return nil, fmt.Errorf("ssg: nil component for %q", p.path)
	}
}

func renderComponent(ctx context.Context, route string, component templ.Component) ([]byte, error) {
	var buf bytes.Buffer
	if err := component.Render(ctx, &buf); err != nil {
		return nil, fmt.Errorf("ssg: render %s: %w", route, err)
	}
	return buf.Bytes(), nil
}

func pack(route string, html []byte) (Entry, error) {
	gz, err := gzipBytes(html)
	if err != nil {
		return Entry{}, fmt.Errorf("ssg: gzip %s: %w", route, err)
	}
	return Entry{
		Path:        route,
		ContentType: ContentType,
		ETag:        strongETag(html),
		GzipETag:    strongETag(gz),
		HTML:        html,
		Gzip:        gz,
	}, nil
}

func gzipBytes(html []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(html); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func strongETag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

// Entry is one immutable packed route. Callers must not mutate HTML or Gzip.
type Entry struct {
	Path        string
	ContentType string
	ETag        string
	GzipETag    string
	HTML        []byte
	Gzip        []byte
}

func (e Entry) clone() Entry {
	e.HTML = append([]byte(nil), e.HTML...)
	e.Gzip = append([]byte(nil), e.Gzip...)
	return e
}

// Bundle is the immutable result of [Site.Build].
type Bundle struct {
	entries      map[string]Entry
	routes       []string
	cacheControl string
	gzipSidecars bool
}

// Page returns a copy of the packed entry for route.
func (b *Bundle) Page(route string) (Entry, bool) {
	if b == nil {
		return Entry{}, false
	}
	normalized, err := normalizeRoute(route)
	if err != nil {
		normalized = route
	}
	entry, ok := b.entries[normalized]
	if !ok {
		return Entry{}, false
	}
	return entry.clone(), true
}

// Routes returns the registered paths in registration order.
func (b *Bundle) Routes() []string {
	if b == nil {
		return nil
	}
	return append([]string(nil), b.routes...)
}

// Handler serves packed HTML with no per-request template rendering.
func (b *Bundle) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.serveHTTP(w, r)
	})
}

func (b *Bundle) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if b == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	route, err := requestRoute(r.URL.Path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	entry, ok := b.entries[route]
	if !ok {
		http.NotFound(w, r)
		return
	}

	w.Header().Add("Vary", "Accept-Encoding")
	// Prefer the precompressed representation whenever the client accepts
	// gzip at equal quality. Tiny documents can gzip larger than identity;
	// negotiation still honors explicit client quality.
	encoding, acceptable := delivery.EncodingFor(r.Header, true, true)
	if !acceptable {
		w.WriteHeader(http.StatusNotAcceptable)
		return
	}

	body := entry.HTML
	etag := entry.ETag
	if encoding == delivery.Gzip {
		body = entry.Gzip
		etag = entry.GzipETag
		w.Header().Set("Content-Encoding", "gzip")
	}

	h := w.Header()
	h.Set("Content-Type", entry.ContentType)
	h.Set("Cache-Control", b.cacheControl)
	h.Set("ETag", etag)
	h.Set("Content-Length", delivery.Length(len(body)))
	if etagMatch(r.Header.Get("If-None-Match"), etag) {
		h.Del("Content-Length")
		h.Del("Content-Encoding")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func requestRoute(raw string) (string, error) {
	if raw == "" {
		raw = "/"
	}
	return normalizeRoute(raw)
}

func normalizeRoute(route string) (string, error) {
	if route == "" {
		return "", fmt.Errorf("ssg: empty route")
	}
	if !strings.HasPrefix(route, "/") {
		return "", fmt.Errorf("ssg: route %q must start with /", route)
	}
	if !utf8.ValidString(route) {
		return "", fmt.Errorf("ssg: route %q is not valid UTF-8", route)
	}
	if strings.ContainsAny(route, "?#\\") || strings.ContainsRune(route, 0) {
		return "", fmt.Errorf("ssg: route %q contains a forbidden character", route)
	}
	if strings.Contains(route, "..") {
		return "", fmt.Errorf("ssg: route %q contains ..", route)
	}
	if strings.Contains(route, "%") {
		return "", fmt.Errorf("ssg: route %q contains a percent escape", route)
	}
	if strings.Contains(route, "//") {
		return "", fmt.Errorf("ssg: route %q contains an empty segment", route)
	}
	if strings.ContainsAny(route, "{}*") {
		return "", fmt.Errorf("ssg: route %q must be a literal path", route)
	}
	if route != "/" {
		route = strings.TrimSuffix(route, "/")
	}
	if path.Clean(route) != route {
		return "", fmt.Errorf("ssg: route %q is not canonical", route)
	}
	for _, segment := range strings.Split(strings.TrimPrefix(route, "/"), "/") {
		if segment == "." || segment == ".." {
			return "", fmt.Errorf("ssg: route %q contains a relative segment", route)
		}
	}
	return route, nil
}

func etagMatch(header, etag string) bool {
	header = strings.TrimSpace(header)
	if header == "" || etag == "" {
		return false
	}
	if header == "*" {
		return true
	}
	for _, part := range strings.Split(header, ",") {
		candidate := strings.TrimSpace(part)
		candidate = strings.TrimPrefix(candidate, "W/")
		candidate = strings.TrimSpace(candidate)
		if candidate == etag {
			return true
		}
	}
	return false
}
