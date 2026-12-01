package site

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/NullifiedSec/potato/internal/admission"
	"github.com/NullifiedSec/potato/internal/api"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
)

const maxInFlight = admission.MaxRequests
const maxRequestTarget = 4096

// All responses, including errors and redirects, begin with no-store. Only the
// immutable stylesheet handler may opt into browser caching.
func baselinePolicy(next http.Handler) http.Handler {
	return policyWithBudget(next, false)
}
func policyWithBudget(next http.Handler, survival bool) http.Handler {
	return policyWithAdmission(next, admission.New(survival, false))
}
func policyWithAdmission(next http.Handler, budget *admission.Controller) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode, local := privacy.Split(r.URL.Path)
		h := w.Header()
		h.Set("X-Privacy-Mode", string(mode))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cache-Control", "no-store")
		if mode != privacy.Standard {
			h.Set("X-Robots-Tag", "noindex")
		}
		if len(r.RequestURI) > maxRequestTarget || len(r.URL.RequestURI()) > maxRequestTarget {
			policyError(w, r, "Request target too long", http.StatusRequestURITooLong)
			return
		}
		// Reject ambiguous or noncanonical paths before the mux can redirect
		// outside a privacy namespace. All current routes use ASCII path slugs.
		if r.URL.RawPath != "" || !asciiPath(r.URL.Path) || !strings.HasPrefix(r.URL.Path, "/") ||
			(path.Clean(r.URL.Path) != r.URL.Path && path.Clean(r.URL.Path)+"/" != r.URL.Path) ||
			strings.HasPrefix(r.URL.Path, "//") {
			policyError(w, r, "Invalid request path", http.StatusBadRequest)
			return
		}
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			h.Set("Connection", "close")
			policyError(w, r, "Request body is not supported", http.StatusBadRequest)
			return
		}
		lane := budget.Requests
		if budget.SeparateProbes() && (r.Method == "GET" || r.Method == "HEAD") && (local == "/healthz" || local == "/readyz") {
			lane = budget.Probes
		}
		if !lane.TryAcquire() {
			h.Set("Retry-After", "1")
			policyError(w, r, "Server busy", http.StatusServiceUnavailable)
			return
		}
		defer lane.Release()
		// No per-request access logs, cookies, persistent identifier or
		// untrusted forwarding-header interpretation in any mode.
		if mode != privacy.Standard {
			if r.URL.Path == "/"+string(mode) {
				http.Redirect(w, r, privacy.Path(mode, "/"), http.StatusPermanentRedirect)
				return
			}
			r = r.Clone(privacy.WithMode(r.Context(), mode))
			r.URL.Path = local
		}
		next.ServeHTTP(w, r)
	})
}

type cssVariant struct {
	body []byte
	tag  string
}

func cssRepresentation(data []byte) cssVariant {
	return cssVariant{data, fmt.Sprintf("\"%x\"", sha256.Sum256(data))}
}

// Only exact fingerprinted CSS routes are eligible for browser caching.
// Their standard/private/strict URLs are distinct. Shared caching, including
// Cloudflare, is deliberately disabled until edge policy is qualified.
func stylesheet(data representation, fingerprinted bool) http.HandlerFunc {
	variants := map[delivery.Encoding]cssVariant{delivery.Identity: cssRepresentation(data.identity), delivery.Gzip: cssRepresentation(data.gzip), delivery.Brotli: cssRepresentation(data.br)}
	order := data.order()
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Accept-Encoding")
		e, ok := delivery.SelectEncoding(r.Header, order[:])
		if !ok {
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
		v := variants[e]
		if e != delivery.Identity {
			w.Header().Set("Content-Encoding", string(e))
		}
		if !fingerprinted || privacy.FromContext(r.Context()) == privacy.Strict ||
			len(r.Header.Values("Authorization")) != 0 || len(r.Header.Values("Cookie")) != 0 {
			writeResponse(w, r, "text/css; charset=utf-8", v.body)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "text/css; charset=utf-8")
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
		h.Set("ETag", v.tag)
		h.Set("Content-Length", delivery.Length(len(v.body)))
		// ServeContent implements standard conditional-request semantics.
		// Ignore ranges for tiny CSS resources; encoded bytes are indivisible.
		r = r.Clone(r.Context())
		r.Header.Del("Range")
		r.Header.Del("If-Range")
		http.ServeContent(cacheErrorWriter{w}, r, "asset.css", time.Time{}, bytes.NewReader(v.body))
	}
}

type cacheErrorWriter struct{ http.ResponseWriter }

func (w cacheErrorWriter) WriteHeader(code int) {
	if code >= 400 {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Del("ETag")
		h.Del("Content-Encoding")
		h.Del("Content-Length")
	}
	w.ResponseWriter.WriteHeader(code)
}

func policyError(w http.ResponseWriter, r *http.Request, message string, status int) {
	if api.IsPath(r.URL.Path) {
		api.WriteProblem(w, r, status, message)
		return
	}
	http.Error(w, message, status)
}

// The engine's route and media names are ASCII. Reject decoded controls,
// backslashes, percent escapes and Unicode path aliases, not query values.
func asciiPath(p string) bool {
	for _, c := range p {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '/' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}
