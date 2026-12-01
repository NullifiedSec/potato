package site

import (
	"net/http"
	"time"

	"github.com/NullifiedSec/potato/internal/observability"
)

// statusWriter tracks the final committed status without buffering response
// bodies. Streaming/hijacking are not part of the current route contract.
type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.code != 0 {
		return
	}
	if code >= 400 {
		w.Header().Set("X-Robots-Tag", "noindex")
		w.Header().Del("Link")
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

func observe(next http.Handler, metrics *observability.Collector) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			if failure := recover(); failure != nil {
				metrics.Observe(http.StatusInternalServerError, time.Since(start))
				// Never log panic values or raw request data. Once committed,
				// abort the connection rather than append an error to a partial body.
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
				policyError(sw, r, "Internal Server Error", http.StatusInternalServerError)
				return
			}
			code := sw.code
			if code == 0 {
				code = http.StatusOK
			}
			metrics.Observe(code, time.Since(start))
		}()
		next.ServeHTTP(sw, r)
	})
}
