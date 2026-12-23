// Package application defines the internal application extension contract.
package application

import (
	"fmt"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/routing"
	"github.com/a-h/templ"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type Mode = routing.Kind

const (
	SSG    = routing.SSG
	SSR    = routing.SSR
	Hybrid = routing.Hybrid
)

type Page struct {
	Pattern  string
	ID       string // trusted build artifact identifier
	Mode     Mode
	Static   func(delivery.Profile) templ.Component
	Dynamic  func(*http.Request, delivery.Profile, time.Time, templ.Component) templ.Component
	Fragment string
}

func Artifact(id string, p delivery.Profile) string { return id + "-" + string(p) + ".html" }

func PrivacyArtifact(id string, p delivery.Profile, mode privacy.Mode) string {
	return id + "-" + privacy.VariantKey(mode, string(p)) + ".html"
}

// Validate is shared by the generator and every runtime generation.
var safeID = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
var literalPath = regexp.MustCompile(`^/[a-z0-9][a-z0-9-]*(/[a-z0-9][a-z0-9-]*)*$`)

type Definition struct {
	Pages     []Page
	Fragments map[string]templ.Component
	Hooks     []Hook
	// Documentation opts into the native /docs portal. Consumer applications
	// leave this false unless they explicitly want those engine routes.
	Documentation bool
}

// Freeze copies declarations; callbacks remain trusted, immutable code.
func (d Definition) Freeze() (Definition, error) {
	if err := Validate(d.Pages, d.Fragments); err != nil {
		return Definition{}, err
	}
	if err := validateHooks(d.Hooks); err != nil {
		return Definition{}, err
	}
	out := Definition{Pages: append([]Page(nil), d.Pages...), Hooks: append([]Hook(nil), d.Hooks...), Fragments: make(map[string]templ.Component, len(d.Fragments)), Documentation: d.Documentation}
	for k, v := range d.Fragments {
		out.Fragments[k] = v
	}
	return out, nil
}

// Literal application pages cannot shadow engine wildcard routes.
func validPagePath(pattern string) bool {
	if pattern == "GET /{$}" {
		return true
	}
	path := strings.TrimPrefix(pattern, "GET ")
	if pattern == path || !literalPath.MatchString(path) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	switch parts[0] {
	case "docs", "api", "assets", "blog", "healthz", "readyz", "status", "robots", "sitemap", "private", "strict", "preferences":
		return false
	}
	for _, locale := range content.Locales() {
		if parts[0] == locale {
			return false
		}
	}
	if len(parts) > 1 && (parts[1] == "blog" || parts[1] == "search") {
		return false
	}
	return true
}
func FragmentArtifact(id string) string {
	if id == "intro" {
		return "intro.html"
	}
	return "fragment-" + id + ".html"
}
func Validate(pages []Page, fragments map[string]templ.Component) error {
	registry := routing.New(false)
	for name, c := range fragments {
		if !safeID.MatchString(name) || c == nil {
			return fmt.Errorf("invalid fragment %q", name)
		}
	}
	for _, p := range pages {
		if !safeID.MatchString(p.ID) || (p.ID == "fragment" || strings.HasPrefix(p.ID, "fragment-")) {
			return fmt.Errorf("invalid page artifact ID %q", p.ID)
		}
		if !validPagePath(p.Pattern) {
			return fmt.Errorf("application page %s uses unsupported or reserved path", p.ID)
		}
		if p.ID == "home" && (p.Pattern != "GET /{$}" || p.Mode != SSG) {
			return fmt.Errorf("home artifact requires root SSG")
		}
		switch p.Mode {
		case SSG:
			if p.Static == nil || p.Dynamic != nil || p.Fragment != "" {
				return fmt.Errorf("invalid SSG declaration %s", p.ID)
			}
		case SSR:
			if p.Static != nil || p.Dynamic == nil || p.Fragment != "" {
				return fmt.Errorf("invalid SSR declaration %s", p.ID)
			}
		case Hybrid:
			if p.Static != nil || p.Dynamic == nil || fragments[p.Fragment] == nil {
				return fmt.Errorf("invalid hybrid declaration %s", p.ID)
			}
		default:
			return fmt.Errorf("unknown render mode %q", p.Mode)
		}
		if err := registry.Register(p.Contract(), func(http.ResponseWriter, *http.Request) {}); err != nil {
			return err
		}
	}
	return nil
}
func (p Page) Contract() routing.Contract {
	return routing.Contract{ID: "page." + p.ID, Pattern: p.Pattern, Kind: p.Mode, Cache: routing.NoStore, Scope: routing.AllPrivacy}
}
