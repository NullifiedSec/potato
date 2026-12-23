# Public Go API

Potato exposes an importable framework surface so an external module can
`go get github.com/NullifiedSec/potato` and run its own `main.go`. The
bundled `cmd/server` and `cmd/site` tools still run the internal site
engine.

## Packages

| Package | Role |
| --- | --- |
| `github.com/NullifiedSec/potato` | `App`, `Server`, `Config`, page/route/hook registration, middleware, bind/errors/cookies, lifecycle |
| `github.com/NullifiedSec/potato/delivery` | Presentation and encoding negotiation |
| `github.com/NullifiedSec/potato/privacy` | Cookie-free standard/private/strict namespaces |
| `github.com/NullifiedSec/potato/strictjson` | Duplicate-key rejecting JSON decode |
| `github.com/NullifiedSec/potato/assets` | Fingerprinted static file bundle |
| `github.com/NullifiedSec/potato/content` | Markdown frontmatter compiler |
| `github.com/NullifiedSec/potato/ssg` | Pre-packed HTML bundle |

All other implementation stays under `internal/`. External modules must
not import those packages.

## Compose and serve

```go
app, err := potato.New(potato.DefaultConfig())
if err != nil {
    log.Fatal(err)
}
if err := app.Use(potato.RequestID(), potato.Recover(nil), potato.AccessLog(nil), potato.Compress()); err != nil {
    log.Fatal(err)
}
if err := app.Page(potato.Page{
    ID: "hello",
    Pattern: "/hello/{name}",
    Render: func(r *http.Request, _ delivery.Profile) templ.Component {
        return Hello(r.PathValue("name"))
    },
}); err != nil {
    log.Fatal(err)
}
if err := app.Handle(potato.Route{
    ID: "echo",
    Method: http.MethodPost,
    Pattern: "/echo/{name}",
    Handler: echo,
}); err != nil {
    log.Fatal(err)
}
log.Fatal(app.ListenAndServe(ctx))
```

`Handler()` freezes registration and is the `httptest` entrypoint. Process
hooks run only when a `Server` binds a listener. `GET /healthz` and
`GET /readyz` are registered by the framework. Privacy prefixes `/private`
and `/strict` are reserved and applied by request policy.

Runnable fixtures live in `examples/hello` and `examples/blog`.

## Route contracts

- Pages are `GET` (implicit `HEAD`) templ routes. Patterns may be literal
  or Go 1.22+ ServeMux wildcards such as `/hello/{name}` and
  `/files/{path...}`.
- Explicit routes may use `GET`, `POST`, `PUT`, `PATCH` or `DELETE`.
- `GET`/`HEAD` remain bodyless. Unexpected bodies are rejected.
- Mutating routes require a positive `MaxBodyBytes` (default 64 KiB, hard
  cap 1 MiB), `no-store` caching, and privacy-scope enforcement.
- Mutating requests with `Origin`, `Referer` or `Sec-Fetch-Site` must be
  same-origin. Cross-site browser requests are rejected. Requests with
  none of those headers remain available to non-browser clients.
- `StandardOnly` routes 404 in private and strict namespaces.

The default site engine remains bodyless and GET-only. This public App is
the supported path for parameterized and mutating application routes.

## Middleware

`Middleware` is `func(http.Handler) http.Handler`. `App.Use` registers
app-level middleware. `Page.Middleware` and `Route.Middleware` wrap one
handler. The first registered middleware is the outermost. App middleware
runs after privacy, admission, body-bound, and CSRF policy.

- `RequestID()` sanitizes inbound `X-Request-Id` or generates one, stores
  it on the request context (`RequestIDFromContext`), and sets the
  response header.
- `Recover(logger)` converts panics into a generic 500. A nil logger uses
  the logger installed with `App.SetLogger` when the request is served
  through the App, otherwise `slog.Default`. An explicit non-nil logger
  still wins. The App also recovers panics that escape middleware and
  returns a generic 500.
- `AccessLog(logger)` writes a structured `slog` record after each
  request. A nil logger follows the same App logger, then `slog.Default`,
  fallback as `Recover(nil)`.
- `Compress()` negotiates gzip or Brotli. Equal qualities prefer Brotli.
  Default `MinBytes` is 1024. `CompressWithConfig(CompressConfig)` sets
  `MinBytes`, gzip `Level`, `BrotliLevel` (negative disables Brotli), and
  `ContentTypes`.

Register `RequestID()` before `Recover()` so panic logs include
`request_id`.

## Binding, errors, and cookies

- `DecodeJSON[T](r, maxBytes)` reads a bounded JSON body with `strictjson`
  rules.
- `ParseForm(r, maxBytes)` reads a bounded
  `application/x-www-form-urlencoded` body. `FormString` and `FormInt`
  read posted values.
- Decode failures are `*BindError` (400 or 413). Field problems collect as
  `ValidationErrors`.
- `HTTPError` helpers: `BadRequest`, `UnprocessableEntity`, `NotFound`,
  `InternalError`. `WriteError` writes JSON or escaped HTML from `Accept`
  and redacts 5xx bodies.
- `NewCookieCodec(primary, previous...)` builds an HMAC-SHA256
  `CookieCodec`. Keys must be at least 32 bytes. `SetSigned` writes an
  HttpOnly cookie; `ReadSigned` verifies it. Errors:
  `ErrCookieNotFound`, `ErrCookieInvalid`, `ErrCookieTooLarge`.

## Configuration

`Config` accepts `listen`, optional `publicOrigin`, and optional
`maxBodyBytes`. `LoadConfig` and `DecodeConfig` use `strictjson`. The
default listener is loopback `127.0.0.1:8080`.

## delivery

`Profile` values: `Terminal`, `Lightweight`, `Enhanced`. `Encoding`
values: `Identity`, `Gzip`, `Brotli`.

- `Profiles() []Profile`
- `Negotiate(r *http.Request) Decision`
- `EncodingFor(h http.Header, gzipAvailable, preferGzip bool) (Encoding, bool)`
- `SelectEncoding(h http.Header, order []Encoding) (Encoding, bool)`
- `Length(n int) string`

## privacy

`Mode` values: `Standard`, `Private`, `Strict`.

- `Modes() []Mode`
- `WithMode(ctx context.Context, mode Mode) context.Context`
- `FromContext(ctx context.Context) Mode`
- `Path(mode Mode, local string) string`
- `Link(ctx context.Context, local string) string`
- `Split(path string) (Mode, string)`
- `VariantKey(mode Mode, profile string) string`

## strictjson

- `Decode(data []byte, dst any) error`

## assets

`New(fsys fs.FS, opts ...Option) (*Bundle, error)` walks regular files,
hashes each body with SHA-256, and assigns URLs under `DefaultPrefix`
(`/assets/`) using a 16-hex `HashLength` prefix.

Options: `WithPrefix`, `WithGzip`, `WithUnhashed`, `WithMaxFileBytes`,
`WithCacheControl`, `WithSubDir`.

- `WithCacheControl(value)` overrides Cache-Control on fingerprinted
  responses. Empty keeps `public, max-age=31536000, immutable`. Unhashed
  aliases stay `no-store` unless this option sets a non-empty value,
  which then applies to both. `WithCacheControl("no-store")` writes
  `no-store` on fingerprinted and unhashed responses. CR or LF in
  `value` is rejected by `New`.
- `WithSubDir(dir)` applies `fs.Sub(fsys, dir)` inside `New`. Empty dir
  and `"."` are no-ops. Invalid, missing, or traversal paths fail.

- `(*Bundle).URL(logicalPath string) string`
- `(*Bundle).Lookup(logicalPath string) (Asset, bool)`
- `(*Bundle).Hash(logicalPath string) (string, bool)`
- `(*Bundle).Handler() http.Handler` — GET/HEAD, strong ETag, optional
  gzip, `If-None-Match` 304. Range requests are ignored; the full body is
  served.

`Asset` fields: `Path`, `URL`, `Hash`, `ContentType`, `Size`.

## content

`LoadFS(fsys fs.FS, opts ...Option) (*Collection, error)` and
`CompileFS` compile `.md` files with `---` frontmatter. `IncludeDrafts()`
keeps drafts visible.

`Document` fields: `Slug`, `Title`, `Summary`, `Description`, `Date`,
`Tags`, `Locale`, `Draft`, `Author`, `WordCount`, `ReadingTime`, `HTML`,
`Hash`, `ETag`.

- `(*Collection).Len() int`
- `(*Collection).List() []Document`
- `(*Collection).BySlug(slug string) (Document, bool)` — unique slug, or
  locale `en` when several locales share it, otherwise the
  lexicographically first locale
- `(*Collection).ByLocaleSlug(locale, slug string) (Document, bool)`
- `(*Collection).ByLocale(locale string) []Document`
- `(*Collection).ByTag(tag string) []Document`

Slugs are unique per `(locale, slug)`. Duplicate slugs in the same locale
fail compilation. Literal `javascript:` in prose or fenced code is kept;
`javascript:` in URL attributes is rejected.

## ssg

`New(opts ...Option) *Site` (`NewPacker` is an alias). Options:
`WithCacheControl`, `WithGzipSidecars`.

- `(*Site).Page(route string, component templ.Component) error`
- `(*Site).PageFunc(route string, render RenderFunc) error`
- `(*Site).Bytes(route string, html []byte) error`
- `(*Site).Build(ctx context.Context) (*Bundle, error)`
- `(*Bundle).Page(route string) (Entry, bool)`
- `(*Bundle).Routes() []string`
- `(*Bundle).Handler() http.Handler` — packed GET/HEAD, gzip, ETag, 304
- `(*Bundle).WriteDir(dir string) error`

`ContentType` is `text/html; charset=utf-8`. `DefaultCacheControl` is
`public, max-age=0, must-revalidate`. A nil `*Bundle` handler returns 404.
`WriteDir` rejects path escape and leaf-file symlinks.

## Limits

`cmd/site` is not a public SDK. Authentication, unsigned application
cookies, and per-client rate limits remain unimplemented on the public
App. Runtime dependencies are `templ` plus modules already required by
this repository (`goldmark` for `content`, `brotli` for `Compress`).
