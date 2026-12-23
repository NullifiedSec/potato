// Package site assembles the reusable route contracts and HTTP delivery policy.
package site

import (
	"bytes"
	"compress/gzip"
	"context"
	"embed"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"sync/atomic"
	"time"

	"fmt"
	"github.com/NullifiedSec/potato/internal/admission"
	"github.com/NullifiedSec/potato/internal/api"
	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/assets"
	"github.com/NullifiedSec/potato/internal/config"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	documentation "github.com/NullifiedSec/potato/internal/documentation"
	"github.com/NullifiedSec/potato/internal/hotcache"
	"github.com/NullifiedSec/potato/internal/observability"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/routing"
	"github.com/NullifiedSec/potato/internal/site/catalog"
	"github.com/NullifiedSec/potato/internal/views"
	"github.com/a-h/templ"
	"io/fs"
)

//go:embed generated/*-*.html generated/*-*.html.gz generated/intro.html generated/*.css generated/*.css.gz generated/*.html.br generated/*.css.br generated/content.json generated/documentation.json
var artifacts embed.FS

type representation struct{ identity, gzip, br []byte }

func load(name string) representation {
	identity, err := artifacts.ReadFile("generated/" + name)
	if err != nil {
		panic(err)
	}
	compressed, err := artifacts.ReadFile("generated/" + name + ".gz")
	if err != nil {
		panic(err)
	}
	br, err := artifacts.ReadFile("generated/" + name + ".br")
	if err != nil {
		panic(err)
	}
	return representation{identity, compressed, br}
}

func fragment(name string) templ.Component {
	data, err := artifacts.ReadFile("generated/" + catalog.FragmentArtifact(name))
	if err != nil {
		panic(err)
	}
	// Only trusted build-generated templ output enters this component.
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error { _, err := w.Write(data); return err })
}

func New(logger *slog.Logger, definition application.Definition) http.Handler {
	return newHandler(logger, time.Now, definition)
}

type Service struct {
	http.Handler
	Metrics    *observability.Collector
	Admission  *admission.Controller
	ready      atomic.Bool
	versions   *snapshots
	definition application.Definition
	docs       *documentation.Artifact
}

func (s *Service) RunResources(ctx context.Context, logger *slog.Logger) {
	s.Admission.Run(ctx, logger, s.versions.adapt)
}
func (s *Service) Close() error {
	s.StopAccepting()
	return s.versions.close()
}

func (s *Service) StopAccepting() { s.ready.Store(false) }

// NewService validates embedded artifacts before marking readiness.
// The caller owns the metrics sampling lifecycle.
func NewService(logger *slog.Logger, definition application.Definition) *Service {
	return newService(logger, time.Now, definition)
}
func NewServiceWithOrigin(logger *slog.Logger, origin string, definition application.Definition) *Service {
	return newServiceWithOrigin(logger, time.Now, origin, definition)
}

func newHandler(logger *slog.Logger, now func() time.Time, definition application.Definition) http.Handler {
	return newService(logger, now, definition)
}

func newService(logger *slog.Logger, now func() time.Time, definition application.Definition) *Service {
	return newServiceWithOrigin(logger, now, "", definition)
}
func newServiceWithOrigin(logger *slog.Logger, now func() time.Time, origin string, definition application.Definition) *Service {
	return newServiceWithBundle(logger, now, origin, compiledContent(), false, nil, definition)
}

// NewConfiguredService validates the independently supplied package before
// opening the listener. An invalid package never silently falls back.
func NewConfiguredService(logger *slog.Logger, cfg config.Config, definition application.Definition) (*Service, error) {
	return NewConfiguredApplicationService(logger, cfg, definition)
}
func NewConfiguredApplicationService(logger *slog.Logger, cfg config.Config, definition application.Definition) (*Service, error) {
	definition, err := definition.Freeze()
	if err != nil {
		return nil, err
	}
	if err = checkApplicationArtifacts(definition); err != nil {
		return nil, err
	}
	if err := config.ValidateOrigin(cfg.PublicOrigin); err != nil {
		return nil, err
	}
	if err := config.ValidatePackage(cfg); err != nil {
		return nil, err
	}
	if err := config.ValidateScalar(cfg); err != nil {
		return nil, err
	}
	var js []byte
	if cfg.ScalarBundle != "" {
		var err error
		js, err = api.LoadScalar(cfg.ScalarBundle, cfg.ScalarSHA256)
		if err != nil {
			return nil, err
		}
	}
	if cfg.PackedContent {
		p, err := content.LoadPacked(cfg.ContentPackage, cfg.ContentSHA256)
		if err != nil {
			return nil, err
		}
		var cache *hotcache.Cache
		if cfg.PackedCacheMiB > 0 {
			cache = hotcache.New(int64(cfg.PackedCacheMiB) * admission.MiB)
		}
		service := newApplicationService(logger, time.Now, cfg.PublicOrigin, p.Bundle, cfg.APIEnabled, js, p, admission.New(cfg.SurvivalMode, cfg.AdaptiveMode), definition, cache)
		service.versions.cfg = cfg
		return service, nil
	}
	if cfg.ContentPackage != "" {
		b, err := content.LoadPackage(cfg.ContentPackage, cfg.ContentSHA256)
		if err != nil {
			return nil, err
		}
		return newApplicationService(logger, time.Now, cfg.PublicOrigin, b, cfg.APIEnabled, js, nil, admission.New(cfg.SurvivalMode, cfg.AdaptiveMode), definition), nil
	}
	return newApplicationService(logger, time.Now, cfg.PublicOrigin, compiledContent(), cfg.APIEnabled, js, nil, admission.New(cfg.SurvivalMode, cfg.AdaptiveMode), definition), nil
}
func newServiceWithBundle(logger *slog.Logger, now func() time.Time, origin string, bundle *content.Bundle, enableAPI bool, scalarJS []byte, definition application.Definition) *Service {
	return newServiceWithStorage(logger, now, origin, bundle, enableAPI, scalarJS, nil, false, definition)
}
func newServiceWithStorage(logger *slog.Logger, now func() time.Time, origin string, bundle *content.Bundle, enableAPI bool, scalarJS []byte, packed *content.Packed, survival bool, definition application.Definition) *Service {
	return newServiceWithAdmission(logger, now, origin, bundle, enableAPI, scalarJS, packed, admission.New(survival, false), definition)
}
func newServiceWithAdmission(logger *slog.Logger, now func() time.Time, origin string, bundle *content.Bundle, enableAPI bool, scalarJS []byte, packed *content.Packed, budget *admission.Controller, definition application.Definition, caches ...*hotcache.Cache) *Service {
	frozen, err := definition.Freeze()
	if err != nil {
		panic(err)
	}
	return newApplicationService(logger, now, origin, bundle, enableAPI, scalarJS, packed, budget, frozen, caches...)
}
func newApplicationService(logger *slog.Logger, now func() time.Time, origin string, bundle *content.Bundle, enableAPI bool, scalarJS []byte, packed *content.Packed, budget *admission.Controller, definition application.Definition, caches ...*hotcache.Cache) *Service {
	if err := config.ValidateOrigin(origin); err != nil {
		panic(err)
	}
	var docs *documentation.Artifact
	if definition.Documentation {
		docs = compiledDocumentation()
	}
	service := &Service{Metrics: observability.New(time.Now()), Admission: budget, definition: definition, docs: docs}
	g := &generation{packed: packed, serial: 1}
	if len(caches) > 0 {
		g.cache = caches[0]
	}
	g.handler, g.routes = service.buildGeneration(logger, now, origin, bundle, enableAPI, scalarJS, packed, g.cache)
	service.versions = &snapshots{current: g, now: now, logger: logger}
	service.Handler = observe(policyWithAdmission(service.versions, budget), service.Metrics)
	budget.Initialize(logger, service.versions.adapt)
	service.ready.Store(true)
	return service
}
func (service *Service) buildGeneration(logger *slog.Logger, now func() time.Time, origin string, bundle *content.Bundle, enableAPI bool, scalarJS []byte, packed *content.Packed, cache *hotcache.Cache) (http.Handler, []routing.Contract) {
	seo := discovery{origin: origin}
	mux := routing.New(false)
	for _, page := range service.definition.Pages {
		switch page.Mode {
		case catalog.SSG:
			variants := make(map[string]representation, 9)
			for _, mode := range privacy.Modes() {
				for _, p := range delivery.Profiles() {
					variants[privacy.VariantKey(mode, string(p))] = load(catalog.PrivacyArtifact(page.ID, p, mode))
				}
			}
			mux.Must(page.Contract(), func(w http.ResponseWriter, r *http.Request) {
				if page.ID == "home" {
					w.Header().Add("Vary", "Accept-Language")
					locale, ok := requestedLocale(r)
					if !ok {
						http.Error(w, "Unsupported locale", 400)
						return
					}
					if locale != "en" || r.URL.Query().Has("lang") {
						redirectLocale(w, r, locale, "/")
						return
					}
					w.Header().Set("Content-Language", "en")
				}
				p := presentation(w, r)
				serveStatic(w, r, "text/html; charset=utf-8", variants[privacy.VariantKey(privacy.FromContext(r.Context()), string(p))])
			})
		case catalog.SSR, catalog.Hybrid:
			var f templ.Component
			if page.Mode == catalog.Hybrid {
				f = fragment(page.Fragment)
			}
			mux.Must(page.Contract(), func(w http.ResponseWriter, r *http.Request) {
				p := presentation(w, r)
				render(logger, w, r, page.Dynamic(r, p, now(), f))
			})
		default:
			panic("unknown render mode: " + string(page.Mode))
		}
	}
	for _, name := range assets.Names() {
		asset := load(name)
		mux.Must(routing.Contract{ID: "asset.fingerprint." + name, Pattern: "GET " + assets.URL(name), Kind: routing.Asset, Cache: routing.FingerprintedCSS, Scope: routing.AllPrivacy}, stylesheet(asset, true))
		mux.Must(route("asset.alias."+name, "GET /assets/"+name, routing.Asset, false), stylesheet(asset, false))
	}
	mux.Must(route("engine.healthz", "GET /healthz", routing.Probe, false), func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if r.Method != "HEAD" {
			_, _ = io.WriteString(w, "ok\n")
		}
	})
	registerContent(mux, logger, now, seo, bundle, packed, cache)
	if service.definition.Documentation {
		registerDocumentation(mux, logger, service.docs)
	}
	mux.Must(route("engine.readyz", "GET /readyz", routing.Probe, false), func(w http.ResponseWriter, r *http.Request) {
		if !service.ready.Load() {
			http.Error(w, "Not ready", http.StatusServiceUnavailable)
			return
		}
		writeResponse(w, r, "text/plain; charset=utf-8", []byte("ready\n"))
	})
	mux.Must(route("engine.status", "GET /status", routing.SSR, false), func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex")
		render(logger, w, r, views.Status(presentation(w, r), service.Metrics.Snapshot()))
	})
	var apiHandler *api.Registered
	if enableAPI {
		apiHandler = api.NewWithDocs(bundle, now, scalarJS)
	}
	contracts := mux.Contracts()
	if apiHandler != nil {
		contracts = append(contracts, apiHandler.Contracts()...)
	}
	sort.Slice(contracts, func(i, j int) bool { return contracts[i].ID < contracts[j].ID })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex")
		if apiHandler != nil && api.IsPath(r.URL.Path) {
			apiHandler.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	}), contracts
}

func presentation(w http.ResponseWriter, r *http.Request) delivery.Profile {
	w.Header().Add("Vary", "User-Agent, Save-Data, Sec-CH-Prefers-Reduced-Data")
	d := delivery.Negotiate(r)
	w.Header().Set("X-Presentation", string(d.Profile))
	return d.Profile
}

func encoding(w http.ResponseWriter, r *http.Request, preferGzip bool) (delivery.Encoding, bool) {
	w.Header().Add("Vary", "Accept-Encoding")
	e, ok := delivery.EncodingFor(r.Header, true, preferGzip)
	if !ok {
		w.WriteHeader(http.StatusNotAcceptable)
	}
	return e, ok
}

// Build-time byte sizes decide ties, not HTTP request order.
func (d representation) order() [3]delivery.Encoding {
	choices := [3]delivery.Encoding{delivery.Identity, delivery.Gzip, delivery.Brotli}
	for i := 1; i < len(choices); i++ {
		for j := i; j > 0 && len(d.body(choices[j])) < len(d.body(choices[j-1])); j-- {
			choices[j], choices[j-1] = choices[j-1], choices[j]
		}
	}
	return choices
}
func (d representation) body(e delivery.Encoding) []byte {
	switch e {
	case delivery.Gzip:
		return d.gzip
	case delivery.Brotli:
		return d.br
	default:
		return d.identity
	}
}
func serveStatic(w http.ResponseWriter, r *http.Request, contentType string, data representation) {
	w.Header().Add("Vary", "Accept-Encoding")
	order := data.order()
	e, ok := delivery.SelectEncoding(r.Header, order[:])
	if !ok {
		w.WriteHeader(http.StatusNotAcceptable)
		return
	}
	if e != delivery.Identity {
		w.Header().Set("Content-Encoding", string(e))
	}
	writeResponse(w, r, contentType, data.body(e))
}

func render(logger *slog.Logger, w http.ResponseWriter, r *http.Request, c templ.Component) {
	e, ok := encoding(w, r, false)
	if !ok {
		return
	}
	var b bytes.Buffer
	// Buffer before committing headers so render failures cannot expose partial HTML.
	if err := c.Render(r.Context(), &b); err != nil {
		logger.Error("render failed")
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	body := b.Bytes()
	if e == delivery.Gzip {
		var compressed bytes.Buffer
		z := gzip.NewWriter(&compressed)
		_, err := z.Write(body)
		closeErr := z.Close()
		if err != nil || closeErr != nil {
			http.Error(w, "Internal Server Error", 500)
			return
		}
		body = compressed.Bytes()
		w.Header().Set("Content-Encoding", "gzip")
	}
	writeResponse(w, r, "text/html; charset=utf-8", body)
}

func writeResponse(w http.ResponseWriter, r *http.Request, contentType string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", delivery.Length(len(body)))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(body)
}

// Engine defaults are explicit. Publication/cache exceptions remain enforced
// by the specialized handlers, not an untrusted route declaration.
func route(id, pattern string, kind routing.Kind, dependent bool) routing.Contract {
	return routing.Contract{ID: id, Pattern: pattern, Kind: kind, Cache: routing.NoStore, Scope: routing.AllPrivacy, Content: dependent}
}

// RouteContracts returns an independent, sorted inventory of registered
// routes, including the API only when enabled. No request data is retained.
func (s *Service) RouteContracts() []routing.Contract {
	s.versions.mu.Lock()
	defer s.versions.mu.Unlock()
	if s.versions.closed {
		return nil
	}
	return append([]routing.Contract(nil), s.versions.current.routes...)
}

// Missing application artifacts are a configuration/build error before
// opening a listener. The normal build generates all privacy variants.
func checkApplicationArtifacts(d application.Definition) error {
	check := func(name string) error {
		if _, err := fs.Stat(artifacts, "generated/"+name); err != nil {
			return fmt.Errorf("missing application artifact %s; regenerate and rebuild: %w", name, err)
		}
		return nil
	}
	for _, p := range d.Pages {
		if p.Mode == application.SSG {
			for _, m := range privacy.Modes() {
				for _, profile := range delivery.Profiles() {
					name := application.PrivacyArtifact(p.ID, profile, m)
					for _, ext := range []string{"", ".gz", ".br"} {
						if err := check(name + ext); err != nil {
							return err
						}
					}
				}
			}
		}
	}
	for name := range d.Fragments {
		if err := check(application.FragmentArtifact(name)); err != nil {
			return err
		}
	}
	if d.Documentation {
		if err := check("documentation.json"); err != nil {
			return err
		}
	}
	return nil
}
