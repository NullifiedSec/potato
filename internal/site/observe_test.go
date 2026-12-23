package site

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NullifiedSec/potato/internal/observability"
)

func TestStatusAndReadiness(t *testing.T) {
	service := NewService(slog.New(slog.NewTextHandler(io.Discard, nil)), testApp())
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		service.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	for _, prefix := range []string{"", "/private", "/strict"} {
		for _, p := range []string{"terminal", "lightweight", "enhanced"} {
			w := get(prefix + "/status?view=" + p)
			body := w.Body.String()
			if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Robots-Tag") != "noindex" || w.Header().Get("X-Presentation") != p || !strings.Contains(body, "Engine status") || !strings.Contains(body, "Traffic aggregates withheld") || !strings.Contains(body, `href="`+prefix+`/status"`) {
				t.Fatalf("bad status response %s: %d", prefix, w.Code)
			}
		}
		if get(prefix+"/readyz").Code != 200 || get(prefix+"/healthz").Code != 200 {
			t.Fatal("initial health/readiness")
		}
	}
	// Ensure the sample threshold is actually met before testing publication.
	for i := 0; i < observability.MinPublicSamples; i++ {
		get("/healthz")
	}
	// No sampling occurs during requests, even after the threshold is met.
	if !strings.Contains(get("/status").Body.String(), "Traffic aggregates withheld") {
		t.Fatal("early publication")
	}
	service.Metrics.Sample(time.Now().Add(observability.Interval))
	if !strings.Contains(get("/status").Body.String(), "Observed requests") {
		t.Fatal("snapshot not published")
	}
	service.StopAccepting()
	if get("/readyz").Code != 503 || get("/healthz").Code != 200 {
		t.Fatal("readiness must differ from liveness")
	}
	if get("/debug/pprof/").Code != 404 {
		t.Fatal("public profiler exposed")
	}
}

func TestPanicRecovery(t *testing.T) {
	c := observability.New(time.Now())
	h := observe(baselinePolicy(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("ETag", "secret")
		w.Header().Set("Cache-Control", "public")
		w.Header().Set("Set-Cookie", "secret=1")
		panic("request-specific secret")
	})), c)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/strict/", nil))
	if w.Code != 500 || strings.Contains(w.Body.String(), "secret") || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Privacy-Mode") != "strict" || w.Header().Get("ETag") != "" || w.Header().Get("Content-Encoding") != "" || w.Header().Get("Set-Cookie") != "" {
		t.Fatalf("unsafe panic response: %d %+v %s", w.Code, w.Header(), w.Body.String())
	}
}
func TestCommittedPanicAborts(t *testing.T) {
	c := observability.New(time.Now())
	h := observe(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "partial")
		panic([]string{"secret"})
	}), c)
	w := httptest.NewRecorder()
	defer func() {
		if recover() != http.ErrAbortHandler {
			t.Error("committed panic did not abort")
		}
		if w.Body.String() != "partial" {
			t.Error("error appended to committed response")
		}
	}()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
}
