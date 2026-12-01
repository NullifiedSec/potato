package site

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/NullifiedSec/potato/internal/app"
	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/config"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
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
