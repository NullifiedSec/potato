package site

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NullifiedSec/potato/internal/app"
	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/config"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/a-h/templ"
)

func TestApplicationDefinition(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := app.Definition()
	page := application.Page{ID: "example", Pattern: "GET /app/example", Mode: application.Hybrid, Fragment: "intro", Dynamic: func(_ *http.Request, p delivery.Profile, _ time.Time, f templ.Component) templ.Component {
		return f
	}}
	d.Pages = append(d.Pages, page)
	s, err := NewConfiguredApplicationService(logger, config.Config{}, d)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	d.Pages[len(d.Pages)-1].Pattern = "GET /changed"
	delete(d.Fragments, "intro")
	for _, mode := range privacy.Modes() {
		path := privacy.Path(mode, "/app/example")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Header().Get("X-Privacy-Mode") != string(mode) || w.Header().Get("Cache-Control") != "no-store" || w.Body.Len() == 0 {
			t.Fatal(mode, w.Code, w.Header(), w.Body.String())
		}
		head := httptest.NewRecorder()
		s.ServeHTTP(head, httptest.NewRequest("HEAD", path, nil))
		if head.Code != 200 || head.Body.Len() != 0 {
			t.Fatal("HEAD regression")
		}
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", "/changed", nil))
	if w.Code != 404 {
		t.Fatal("definition not frozen")
	}
	for _, pattern := range []string{"GET /healthz", "GET /en/blog/hidden", "GET /foo/blog/hidden", "GET /{name}", "GET /api/v1/x", "GET /strict/app/example"} {
		bad := app.Definition()
		page.Pattern = pattern
		bad.Pages = append(bad.Pages, page)
		if _, err := NewConfiguredApplicationService(logger, config.Config{}, bad); err == nil {
			t.Fatal("reserved route accepted", pattern)
		}
	}
	missing := app.Definition()
	missing.Pages = append(missing.Pages, application.Page{ID: "missing-test", Pattern: "GET /missing-test", Mode: application.SSG, Static: func(delivery.Profile) templ.Component { return missing.Fragments["intro"] }})
	if _, err := NewConfiguredApplicationService(logger, config.Config{}, missing); err == nil || !strings.Contains(err.Error(), "missing application artifact") {
		t.Fatal(err)
	}
}

func TestInjectedDefinitionOmitsReferenceDemosAndDocs(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ref := app.Definition()
	custom := application.Definition{
		Pages: []application.Page{
			ref.Pages[0],
			{ID: "consumer", Pattern: "GET /app/consumer", Mode: application.SSR, Dynamic: func(_ *http.Request, p delivery.Profile, _ time.Time, _ templ.Component) templ.Component {
				return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
					_, err := io.WriteString(w, "consumer-"+string(p))
					return err
				})
			}},
		},
	}
	s, err := NewConfiguredApplicationService(logger, config.Config{}, custom)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if w := get("/?view=terminal"); w.Code != 200 {
		t.Fatal("injected home", w.Code, w.Body.String())
	}
	if w := get("/app/consumer?view=terminal"); w.Code != 200 || w.Body.String() != "consumer-terminal" {
		t.Fatal("injected consumer route", w.Code, w.Body.String())
	}
	for _, path := range []string{"/demo/ssr", "/demo/hybrid", "/docs", "/docs/search", "/docs/introduction"} {
		if w := get(path); w.Code != 404 {
			t.Fatal("reference route inherited", path, w.Code)
		}
	}
	ids := map[string]bool{}
	for _, c := range s.RouteContracts() {
		ids[c.ID] = true
	}
	for _, id := range []string{"page.ssr", "page.hybrid", "documentation.index", "documentation.search"} {
		if ids[id] {
			t.Fatal("reference contract inherited", id)
		}
	}
	if !ids["page.home"] || !ids["page.consumer"] {
		t.Fatal("injected contracts missing", ids)
	}
}

func TestReferenceDefinitionOptsIntoDemosAndDocs(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := NewConfiguredApplicationService(logger, config.Config{}, app.Definition())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, path := range []string{"/demo/ssr?view=terminal", "/demo/hybrid?view=terminal", "/docs?view=terminal"} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
}
