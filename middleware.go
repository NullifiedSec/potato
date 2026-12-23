package potato

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	requestIDHeader    = "X-Request-Id"
	maxRequestIDLength = 128
)

type requestIDKey struct{}
type loggerKey struct{}

var requestIDFallback atomic.Uint64

// Middleware wraps an http.Handler. App and route middleware run in
// registration order: the first registered middleware is the outermost.
type Middleware func(http.Handler) http.Handler

// Use registers app-level middleware. Middleware is frozen with Handler.
func (a *App) Use(mw ...Middleware) error {
	copied, err := copyMiddleware(mw)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.mutable(); err != nil {
		return err
	}
	a.middleware = append(a.middleware, copied...)
	return nil
}

// RequestIDFromContext returns the request ID stored by RequestID, if any.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// RequestID propagates a sanitized inbound X-Request-Id or generates a new
// one, stores it on the request context, and sets the response header.
func RequestID() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, ok := sanitizeRequestID(r.Header.Get(requestIDHeader))
			if !ok {
				id = newRequestID()
			}
			r.Header.Set(requestIDHeader, id)
			w.Header().Set(requestIDHeader, id)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
		})
	}
}

// AccessLog writes a structured slog record after each request. A nil
// logger uses the App logger stored on the request context, then
// slog.Default. The writer preserves Flush and Unwrap so
// http.ResponseController continues to work.
func AccessLog(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			cw := &captureWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(cw, r)
			attrs := []slog.Attr{
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", cw.status),
				slog.Int("bytes", cw.bytes),
				slog.Duration("duration", time.Since(start)),
			}
			if id := RequestIDFromContext(r.Context()); id != "" {
				attrs = append(attrs, slog.String("request_id", id))
			}
			resolveLogger(logger, r).LogAttrs(r.Context(), slog.LevelInfo, "request", attrs...)
		})
	}
}

// Recover converts panics into a generic 500 response and logs the panic
// value plus stack through slog. http.ErrAbortHandler is re-panicked so
// net/http can abort the connection. A nil logger uses the App logger
// stored on the request context, then slog.Default.
func Recover(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cw := &captureWriter{ResponseWriter: w, status: http.StatusOK}
			defer func() {
				failure := recover()
				if failure == nil {
					return
				}
				if failure == http.ErrAbortHandler {
					panic(http.ErrAbortHandler)
				}
				resolveLogger(logger, r).Error("panic recovered",
					"error", fmt.Sprint(failure),
					"stack", string(debug.Stack()),
					"method", r.Method,
					"path", r.URL.Path,
					"request_id", RequestIDFromContext(r.Context()),
				)
				if cw.wrote {
					panic(http.ErrAbortHandler)
				}
				h := cw.Header()
				h.Del("Content-Encoding")
				h.Del("Content-Length")
				h.Del("ETag")
				h.Del("Location")
				h.Del("Set-Cookie")
				h.Del("Content-Type")
				h.Set("Cache-Control", "no-store")
				http.Error(cw, "Internal Server Error", http.StatusInternalServerError)
			}()
			next.ServeHTTP(cw, r)
		})
	}
}

func withAppLogger(logger *slog.Logger, next http.Handler) http.Handler {
	if logger == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), loggerKey{}, logger)))
	})
}

func resolveLogger(explicit *slog.Logger, r *http.Request) *slog.Logger {
	if explicit != nil {
		return explicit
	}
	if r != nil {
		if logger, ok := r.Context().Value(loggerKey{}).(*slog.Logger); ok && logger != nil {
			return logger
		}
	}
	return slog.Default()
}

func copyMiddleware(mw []Middleware) ([]Middleware, error) {
	if len(mw) == 0 {
		return nil, nil
	}
	out := make([]Middleware, len(mw))
	for i, item := range mw {
		if item == nil {
			return nil, fmt.Errorf("nil middleware")
		}
		out[i] = item
	}
	return out, nil
}

func wrapHandler(h http.Handler, stacks ...[]Middleware) http.Handler {
	for i := len(stacks) - 1; i >= 0; i-- {
		mw := stacks[i]
		for j := len(mw) - 1; j >= 0; j-- {
			h = mw[j](h)
		}
	}
	return h
}

func sanitizeRequestID(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > maxRequestIDLength {
		return "", false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' {
			continue
		}
		return "", false
	}
	return v, true
}

func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		n := requestIDFallback.Add(1)
		return strconv.FormatInt(time.Now().UnixNano(), 16) + "-" + strconv.FormatUint(n, 16)
	}
	return hex.EncodeToString(b[:])
}

// captureWriter records status and bytes without buffering the body.
type captureWriter struct {
	http.ResponseWriter
	status int
	bytes  int
	wrote  bool
}

func (w *captureWriter) WriteHeader(code int) {
	if w.wrote {
		return
	}
	w.wrote = true
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *captureWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

func (w *captureWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *captureWriter) Flush() {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}
