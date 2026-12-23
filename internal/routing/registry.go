// Package routing validates and inventories route contracts at construction.
// Dispatch remains net/http's ServeMux; no extra request-path lookup.
package routing

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

type Kind string

const (
	SSG       Kind = "ssg"
	SSR       Kind = "ssr"
	Hybrid    Kind = "hybrid"
	Article   Kind = "article"
	Media     Kind = "media"
	Redirect  Kind = "redirect"
	Asset     Kind = "asset"
	Discovery Kind = "discovery"
	Probe     Kind = "probe"
	API       Kind = "api"
	Docs      Kind = "docs"
	Action    Kind = "action"
)

const (
	DefaultMaxBodyBytes int64 = 64 << 10
	MaxBodyBytes        int64 = 1 << 20
)

type Cache string

const (
	NoStore          Cache = "no-store"
	FingerprintedCSS Cache = "fingerprinted-css"
)

type Scope string

const (
	AllPrivacy   Scope = "all"
	StandardOnly Scope = "standard-only"
)

type Contract struct {
	ID           string `json:"id"`
	Pattern      string `json:"pattern"`
	Kind         Kind   `json:"kind"`
	Cache        Cache  `json:"cache"`
	Scope        Scope  `json:"privacy"`
	Content      bool   `json:"contentDependent"`
	Operation    string `json:"operationId,omitempty"`
	MaxBodyBytes int64  `json:"maxBodyBytes,omitempty"`
}

var idPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]*$`)

// API dispatch intentionally owns method errors and RFC9457 responses, so
// API patterns are path-only. Site routes declare an explicit method.
// GET implies HEAD. Mutating methods require a bounded body contract.
type Registry struct {
	mux    *http.ServeMux
	api    bool
	ids    map[string]bool
	routes []Contract
}

func New(api bool) *Registry {
	return &Registry{mux: http.NewServeMux(), api: api, ids: make(map[string]bool)}
}
func (c Contract) validate(api bool) error {
	if !idPattern.MatchString(c.ID) {
		return fmt.Errorf("invalid route ID %q", c.ID)
	}
	method, path, err := SplitPattern(c.Pattern)
	if api {
		path = c.Pattern
		if !strings.HasPrefix(c.Pattern, "/api/v1/") || (c.Kind != API && c.Kind != Docs) {
			return fmt.Errorf("invalid API route namespace or kind")
		}
		if c.MaxBodyBytes != 0 {
			return fmt.Errorf("API routes keep dispatcher-owned body policy")
		}
	} else {
		if err != nil || !AllowedMethod(method) || path == "/api/v1" || strings.HasPrefix(path, "/api/v1/") || path == "/private" || strings.HasPrefix(path, "/private/") || path == "/strict" || strings.HasPrefix(path, "/strict/") {
			return fmt.Errorf("invalid site route namespace or method")
		}
		if c.Kind == API || c.Kind == Docs {
			return fmt.Errorf("API route in site registry")
		}
		if method == http.MethodGet {
			if c.MaxBodyBytes != 0 || c.Kind == Action {
				return fmt.Errorf("GET routes cannot accept a request body")
			}
		} else if c.Kind != Action || c.MaxBodyBytes <= 0 || c.MaxBodyBytes > MaxBodyBytes {
			return fmt.Errorf("mutating routes require an action kind and bounded body")
		}
	}
	if strings.ContainsAny(path, " \t\r\n?#%") || strings.HasPrefix(path, "//") || !strings.HasPrefix(path, "/") {
		return fmt.Errorf("noncanonical route pattern")
	}
	switch c.Kind {
	case SSG, SSR, Hybrid, Article, Media, Redirect, Asset, Discovery, Probe, API, Docs, Action:
	default:
		return fmt.Errorf("unknown route kind %q", c.Kind)
	}
	if c.Cache != NoStore && (c.Cache != FingerprintedCSS || c.Kind != Asset) {
		return fmt.Errorf("unsupported cache policy")
	}
	if c.Scope != AllPrivacy && c.Scope != StandardOnly {
		return fmt.Errorf("invalid privacy scope")
	}
	if c.Operation != "" && (c.Kind != API || !idPattern.MatchString(c.Operation)) {
		return fmt.Errorf("invalid operation ID")
	}
	return nil
}
func (r *Registry) Register(c Contract, h http.HandlerFunc) (err error) {
	if err = c.validate(r.api); err != nil {
		return fmt.Errorf("%s: %w", c.ID, err)
	}
	if h == nil || r.ids[c.ID] {
		return fmt.Errorf("nil handler or duplicate route ID %q", c.ID)
	}
	for _, old := range r.routes {
		if c.Operation != "" && old.Operation == c.Operation {
			return fmt.Errorf("duplicate operation ID %q", c.Operation)
		}
	}
	// ServeMux validates wildcard syntax and ambiguous overlapping patterns.
	// Convert its construction-time panic into a useful developer error.
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("route %s: %v", c.ID, p)
		}
	}()
	r.mux.HandleFunc(c.Pattern, h)
	r.ids[c.ID] = true
	r.routes = append(r.routes, c)
	return nil
}
func (r *Registry) Must(c Contract, h http.HandlerFunc) {
	if err := r.Register(c, h); err != nil {
		panic(err)
	}
}
func (r *Registry) ServeHTTP(w http.ResponseWriter, req *http.Request) { r.mux.ServeHTTP(w, req) }
func (r *Registry) Handler(req *http.Request) (http.Handler, string)   { return r.mux.Handler(req) }

func AllowedMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func Mutating(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

// SplitPattern parses a Go ServeMux pattern of the form "METHOD /path".
func SplitPattern(pattern string) (string, string, error) {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok || method == "" || path == "" || strings.Contains(path, " ") {
		return "", "", fmt.Errorf("route pattern must be METHOD /path")
	}
	return method, path, nil
}

func Pattern(method, path string) string {
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return method + " " + path
}
func (r *Registry) Contracts() []Contract {
	out := append([]Contract(nil), r.routes...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
