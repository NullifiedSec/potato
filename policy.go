package potato

import (
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/NullifiedSec/potato/internal/admission"
	"github.com/NullifiedSec/potato/internal/routing"
	"github.com/NullifiedSec/potato/privacy"
)

const maxRequestTarget = 4096

func withPolicy(mux *routing.Registry, next http.Handler, contracts map[string]routing.Contract, cfg Config) http.Handler {
	budget := admission.New(false, false)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode, local := privacy.Split(r.URL.Path)
		h := w.Header()
		h.Set("X-Privacy-Mode", string(mode))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Robots-Tag", "noindex")
		if len(r.RequestURI) > maxRequestTarget || len(r.URL.RequestURI()) > maxRequestTarget {
			http.Error(w, "Request target too long", http.StatusRequestURITooLong)
			return
		}
		if r.URL.RawPath != "" || !asciiPath(r.URL.Path) || !strings.HasPrefix(r.URL.Path, "/") ||
			(path.Clean(r.URL.Path) != r.URL.Path && path.Clean(r.URL.Path)+"/" != r.URL.Path) ||
			strings.HasPrefix(r.URL.Path, "//") {
			http.Error(w, "Invalid request path", http.StatusBadRequest)
			return
		}
		if !budget.Requests.TryAcquire() {
			h.Set("Retry-After", "1")
			http.Error(w, "Server busy", http.StatusServiceUnavailable)
			return
		}
		defer budget.Requests.Release()
		if mode != privacy.Standard {
			if r.URL.Path == "/"+string(mode) {
				http.Redirect(w, r, privacy.Path(mode, "/"), http.StatusPermanentRedirect)
				return
			}
			r = r.Clone(privacy.WithMode(r.Context(), mode))
			r.URL.Path = local
		}
		_, pattern := mux.Handler(r)
		contract, matched := contracts[pattern]
		if matched && contract.Scope == routing.StandardOnly && mode != privacy.Standard {
			http.NotFound(w, r)
			return
		}
		if err := enforceBody(w, r, contract, matched); err != nil {
			return
		}
		if routing.Mutating(r.Method) {
			if !matched {
				http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
				return
			}
			if !sameOrigin(r, cfg.PublicOrigin) {
				http.Error(w, "Cross-origin request rejected", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func enforceBody(w http.ResponseWriter, r *http.Request, contract routing.Contract, matched bool) error {
	hasBody := r.ContentLength != 0 || len(r.TransferEncoding) != 0
	if !routing.Mutating(r.Method) {
		if hasBody {
			w.Header().Set("Connection", "close")
			http.Error(w, "Request body is not supported", http.StatusBadRequest)
			return errBody
		}
		return nil
	}
	if !matched {
		if hasBody {
			w.Header().Set("Connection", "close")
			http.Error(w, "Request body is not supported", http.StatusBadRequest)
			return errBody
		}
		return nil
	}
	limit := contract.MaxBodyBytes
	if r.ContentLength > limit {
		w.Header().Set("Connection", "close")
		http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
		return errBody
	}
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, limit)
	}
	return nil
}

var errBody = errString("body rejected")

type errString string

func (e errString) Error() string { return string(e) }

func sameOrigin(r *http.Request, publicOrigin string) bool {
	if site := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	allowed := allowedOrigins(r, publicOrigin)
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		return originAllowed(origin, allowed)
	}
	if referer := strings.TrimSpace(r.Header.Get("Referer")); referer != "" {
		u, err := url.Parse(referer)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return false
		}
		return originAllowed(u.Scheme+"://"+u.Host, allowed)
	}
	return true
}

func allowedOrigins(r *http.Request, publicOrigin string) map[string]bool {
	out := map[string]bool{}
	if r.Host != "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		out[scheme+"://"+r.Host] = true
	}
	if publicOrigin != "" {
		out[publicOrigin] = true
	}
	return out
}

func originAllowed(origin string, allowed map[string]bool) bool {
	if origin == "null" {
		return false
	}
	return allowed[origin]
}

func asciiPath(p string) bool {
	for _, c := range p {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '/' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			if failure := recover(); failure != nil {
				if sw.code != 0 || failure == http.ErrAbortHandler {
					panic(http.ErrAbortHandler)
				}
				h := sw.Header()
				h.Del("Content-Encoding")
				h.Del("Content-Length")
				h.Del("ETag")
				h.Del("Location")
				h.Del("Set-Cookie")
				h.Del("Content-Type")
				h.Set("Cache-Control", "no-store")
				http.Error(sw, "Internal Server Error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(sw, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.code != 0 {
		return
	}
	w.ResponseWriter.WriteHeader(code)
	if code >= 200 {
		w.code = code
	}
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.code == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
