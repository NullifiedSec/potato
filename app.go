package potato

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/NullifiedSec/potato/delivery"
	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/routing"
	"github.com/a-h/templ"
)

var (
	pageID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]*$`)
	hookID = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
)

// Cleanup stops a started hook. The context is the shutdown deadline.
type Cleanup func(context.Context) error

// Hook is a process-scoped startup callback. Start runs after the listener
// binds and before HTTP serving. Generation and Handler construction skip hooks.
type Hook struct {
	ID    string
	Start func(context.Context) (Cleanup, error)
}

// Page is a GET/HEAD templ route. Pattern may be a literal path or a Go
// ServeMux wildcard such as /hello/{name}. Middleware wraps this page only
// and runs after app-level Use middleware.
type Page struct {
	ID         string
	Pattern    string
	Render     func(*http.Request, delivery.Profile) templ.Component
	Middleware []Middleware
}

// Route is an explicit HTTP contract. Mutating methods require MaxBodyBytes
// or inherit Config.MaxBodyBytes. GET routes remain bodyless. Middleware
// wraps this route only and runs after app-level Use middleware.
type Route struct {
	ID           string
	Method       string
	Pattern      string
	Handler      http.HandlerFunc
	MaxBodyBytes int64
	StandardOnly bool
	Middleware   []Middleware
}

// App is the public composition root. Register pages, routes and hooks
// before Handler or Server freezes the declaration.
type App struct {
	mu         sync.Mutex
	cfg        Config
	logger     *slog.Logger
	pages      []Page
	routes     []Route
	hooks      []Hook
	middleware []Middleware
	frozen     bool
	handler    http.Handler
	ready      bool
}

// New validates cfg and returns an empty application.
func New(cfg Config) (*App, error) {
	if cfg.Listen == "" {
		cfg.Listen = defaultListen
	}
	if cfg.MaxBodyBytes == 0 {
		cfg.MaxBodyBytes = routing.DefaultMaxBodyBytes
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &App{cfg: cfg, logger: slog.New(slog.NewTextHandler(os.Stderr, nil))}, nil
}

// SetLogger replaces the default stderr logger. A nil logger is rejected.
func (a *App) SetLogger(logger *slog.Logger) error {
	if logger == nil {
		return fmt.Errorf("nil logger")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.frozen {
		return fmt.Errorf("application already serving")
	}
	a.logger = logger
	return nil
}

// Page registers a templ GET route.
func (a *App) Page(page Page) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.mutable(); err != nil {
		return err
	}
	if !pageID.MatchString(page.ID) || page.Render == nil {
		return fmt.Errorf("invalid page %q", page.ID)
	}
	pattern, err := normalizeGET(page.Pattern)
	if err != nil {
		return err
	}
	page.Pattern = pattern
	if err := reservedPath(pattern); err != nil {
		return fmt.Errorf("page %s: %w", page.ID, err)
	}
	mw, err := copyMiddleware(page.Middleware)
	if err != nil {
		return fmt.Errorf("page %s: %w", page.ID, err)
	}
	page.Middleware = mw
	a.pages = append(a.pages, page)
	return nil
}

// Handle registers an explicit method/path contract.
func (a *App) Handle(route Route) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.mutable(); err != nil {
		return err
	}
	if !pageID.MatchString(route.ID) || route.Handler == nil {
		return fmt.Errorf("invalid route %q", route.ID)
	}
	if route.Method == "" {
		route.Method = http.MethodGet
	}
	if !routing.AllowedMethod(route.Method) {
		return fmt.Errorf("unsupported method %q", route.Method)
	}
	pattern := routing.Pattern(route.Method, route.Pattern)
	if err := reservedPath(pattern); err != nil {
		return fmt.Errorf("route %s: %w", route.ID, err)
	}
	if routing.Mutating(route.Method) {
		if route.MaxBodyBytes == 0 {
			route.MaxBodyBytes = a.cfg.MaxBodyBytes
		}
		if route.MaxBodyBytes <= 0 || route.MaxBodyBytes > routing.MaxBodyBytes {
			return fmt.Errorf("route %s requires a bounded body", route.ID)
		}
	} else if route.MaxBodyBytes != 0 {
		return fmt.Errorf("GET route %s cannot accept a request body", route.ID)
	}
	route.Pattern = pattern
	mw, err := copyMiddleware(route.Middleware)
	if err != nil {
		return fmt.Errorf("route %s: %w", route.ID, err)
	}
	route.Middleware = mw
	a.routes = append(a.routes, route)
	return nil
}

// Hook registers a named process lifecycle callback.
func (a *App) Hook(hook Hook) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.mutable(); err != nil {
		return err
	}
	if !hookID.MatchString(hook.ID) || hook.Start == nil {
		return fmt.Errorf("invalid hook %q", hook.ID)
	}
	a.hooks = append(a.hooks, hook)
	return nil
}

// Handler freezes registration and returns the HTTP handler for httptest
// or an external server. Process hooks do not run.
func (a *App) Handler() (http.Handler, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.handler != nil {
		return a.handler, nil
	}
	h, err := a.buildLocked()
	if err != nil {
		return nil, err
	}
	a.frozen = true
	a.handler = h
	a.ready = true
	return h, nil
}

func (a *App) mutable() error {
	if a.frozen {
		return fmt.Errorf("application already serving")
	}
	return nil
}

func (a *App) buildLocked() (http.Handler, error) {
	mux := routing.New(false)
	contracts := make(map[string]routing.Contract)
	register := func(c routing.Contract, h http.HandlerFunc) error {
		if err := mux.Register(c, h); err != nil {
			return err
		}
		contracts[c.Pattern] = c
		return nil
	}
	if err := register(routing.Contract{ID: "engine.healthz", Pattern: "GET /healthz", Kind: routing.Probe, Cache: routing.NoStore, Scope: routing.AllPrivacy}, func(w http.ResponseWriter, r *http.Request) {
		writePlain(w, r, "ok\n")
	}); err != nil {
		return nil, err
	}
	if err := register(routing.Contract{ID: "engine.readyz", Pattern: "GET /readyz", Kind: routing.Probe, Cache: routing.NoStore, Scope: routing.AllPrivacy}, func(w http.ResponseWriter, r *http.Request) {
		if !a.ready {
			http.Error(w, "Not ready", http.StatusServiceUnavailable)
			return
		}
		writePlain(w, r, "ready\n")
	}); err != nil {
		return nil, err
	}
	for _, page := range a.pages {
		page := page
		c := routing.Contract{ID: "page." + page.ID, Pattern: page.Pattern, Kind: routing.SSR, Cache: routing.NoStore, Scope: routing.AllPrivacy}
		h := wrapHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			profile := negotiate(w, r)
			renderPage(a.logger, w, r, page.Render(r, profile))
		}), page.Middleware)
		if err := register(c, h.ServeHTTP); err != nil {
			return nil, err
		}
	}
	for _, route := range a.routes {
		route := route
		kind := routing.SSR
		if routing.Mutating(route.Method) {
			kind = routing.Action
		}
		scope := routing.AllPrivacy
		if route.StandardOnly {
			scope = routing.StandardOnly
		}
		c := routing.Contract{ID: "route." + route.ID, Pattern: route.Pattern, Kind: kind, Cache: routing.NoStore, Scope: scope, MaxBodyBytes: route.MaxBodyBytes}
		h := wrapHandler(route.Handler, route.Middleware)
		if err := register(c, h.ServeHTTP); err != nil {
			return nil, err
		}
	}
	return withAppLogger(a.logger, recoverPanics(withPolicy(mux, wrapHandler(mux, a.middleware), contracts, a.cfg))), nil
}

func (a *App) lifecycleHooks() []application.Hook {
	out := make([]application.Hook, len(a.hooks))
	for i, h := range a.hooks {
		h := h
		out[i] = application.Hook{ID: h.ID, Start: func(ctx context.Context) (application.Cleanup, error) {
			cleanup, err := h.Start(ctx)
			if cleanup == nil {
				return nil, err
			}
			return application.Cleanup(cleanup), err
		}}
	}
	return out
}

func normalizeGET(pattern string) (string, error) {
	if pattern == "" {
		return "", fmt.Errorf("empty page pattern")
	}
	if strings.Contains(pattern, " ") {
		method, path, err := routing.SplitPattern(pattern)
		if err != nil || method != http.MethodGet {
			return "", fmt.Errorf("pages must be GET routes")
		}
		return routing.Pattern(http.MethodGet, path), nil
	}
	return routing.Pattern(http.MethodGet, pattern), nil
}

func reservedPath(pattern string) error {
	_, path, err := routing.SplitPattern(pattern)
	if err != nil {
		path = pattern
	}
	switch {
	case path == "/healthz" || path == "/readyz":
		return fmt.Errorf("reserved path %s", path)
	case path == "/private" || strings.HasPrefix(path, "/private/") || path == "/strict" || strings.HasPrefix(path, "/strict/"):
		return fmt.Errorf("reserved privacy path %s", path)
	}
	return nil
}

func negotiate(w http.ResponseWriter, r *http.Request) delivery.Profile {
	w.Header().Add("Vary", "User-Agent, Save-Data, Sec-CH-Prefers-Reduced-Data")
	d := delivery.Negotiate(r)
	w.Header().Set("X-Presentation", string(d.Profile))
	return d.Profile
}

func renderPage(logger *slog.Logger, w http.ResponseWriter, r *http.Request, c templ.Component) {
	if c == nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	var b bytes.Buffer
	if err := c.Render(r.Context(), &b); err != nil {
		logger.Error("render failed")
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", delivery.Length(b.Len()))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(b.Bytes())
}

func writePlain(w http.ResponseWriter, r *http.Request, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Length", delivery.Length(len(body)))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = io.WriteString(w, body)
}
