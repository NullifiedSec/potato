// Package potato is a resource-conscious, stdlib-first Go web framework.
//
// Construct an App, register templ pages and explicit routes, then serve
// through Handler for tests or Server for a real listener. The default
// listener is loopback 127.0.0.1:8080. Implementation details remain under
// internal/. External modules must not import those packages.
//
// The bundled cmd/server and cmd/site tools continue to run the reference
// site engine, including SSG, SSR, and hybrid delivery. The public App
// renders templ at request time. Packed static pages, fingerprinted
// assets, and Markdown collections are available from the ssg, assets,
// and content subpackages. cmd/site is not a public SDK.
//
// Pages are GET/HEAD and bodyless. Parameterized paths use Go ServeMux
// wildcards such as /hello/{name} and /files/{path...}. Mutating methods
// require an explicit body bound, no-store caching, privacy-scope
// enforcement, and same-origin CSRF checks. GET /healthz and GET /readyz
// are registered by the framework. Privacy prefixes /private and /strict
// are reserved.
//
// Middleware is func(http.Handler) http.Handler. App.Use registers
// app-level middleware. Page.Middleware and Route.Middleware wrap one
// handler. The first registered middleware is the outermost. App
// middleware runs after privacy, admission, body-bound, and CSRF policy.
// Built-in constructors are RequestID, Recover, AccessLog, Compress, and
// CompressWithConfig. RequestIDFromContext returns the ID stored by
// RequestID.
//
// Register RequestID before Recover so panic logs include request_id.
// A typical stack is:
//
//	app.Use(RequestID(), Recover(nil), AccessLog(nil), Compress())
//
// Recover(nil) and AccessLog(nil) use the logger installed with
// App.SetLogger when the request is served through the App, then
// slog.Default. An explicit non-nil logger still wins. The App recovers
// panics that escape middleware and returns a generic 500.
//
// Compress negotiates gzip or Brotli from Accept-Encoding. Equal
// qualities prefer Brotli. CompressWithConfig overrides MinBytes, gzip
// level, Brotli quality, and compressible media types.
//
// DecodeJSON and ParseForm read a bounded request body. DecodeJSON uses
// Potato's strictjson rules. FormString and FormInt read posted values.
// Decode failures are *BindError. Field problems can be collected as
// ValidationErrors.
//
// HTTPError is a client-safe failure. WriteError writes JSON or escaped
// HTML according to Accept and redacts 5xx bodies. Helpers are BadRequest,
// UnprocessableEntity, NotFound, and InternalError.
//
// CookieCodec signs and verifies HttpOnly cookies with HMAC-SHA256.
// NewCookieCodec copies a primary key and optional previous rotation
// keys. Each key must be at least 32 bytes. SetSigned and ReadSigned
// write and verify cookies. CookieOptions overrides Path, Domain,
// MaxAge, Expires, Secure, and SameSite. Zero values keep Path "/",
// HttpOnly, and SameSite Lax. Missing or invalid cookies return
// ErrCookieNotFound, ErrCookieInvalid, or ErrCookieTooLarge.
//
// Related packages:
//
//   - github.com/NullifiedSec/potato/delivery — presentation and encoding negotiation
//   - github.com/NullifiedSec/potato/privacy — cookie-free standard/private/strict namespaces
//   - github.com/NullifiedSec/potato/strictjson — duplicate-key rejecting JSON decode
//   - github.com/NullifiedSec/potato/assets — fingerprinted static file bundle
//   - github.com/NullifiedSec/potato/content — Markdown frontmatter compiler
//   - github.com/NullifiedSec/potato/ssg — pre-packed HTML bundle
//
// Potato is pre-v0.1.0. The exported API can change. See the module README
// and docs/PUBLIC-API.md for the current contract.
package potato
