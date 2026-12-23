# Potato

Potato is a resource-conscious, stdlib-first native Go web framework. It serves typed SSG, SSR, and hybrid pages, applies strict privacy and cache headers by default, bounds admission, and treats route contracts as something tests can check.

The importable API lives at `github.com/NullifiedSec/potato`. The bundled `cmd/server` and `cmd/site` tools still run the reference site engine in this repository.

**Status:** `v0.1.0` is published. Active development continues. The public API can change. This tree is a framework and a reference fixture; it is not a production certification.

## Quickstart

Requires Go 1.26+. The default listener is loopback `127.0.0.1:8080`.

```sh
go get github.com/NullifiedSec/potato@v0.1.0
```

Pin `v0.1.0` or a commit. `templ` (`github.com/a-h/templ`) is the runtime component library used by `potato.Page`.

Runnable fixtures in this repository:

```sh
git clone https://github.com/NullifiedSec/potato.git
cd potato
go run ./examples/hello
go run ./examples/blog
go run ./examples/blog --export-dir ./dist
```

Then, in another terminal:

```sh
curl -sS -D - http://127.0.0.1:8080/hello/potato
curl -sS -D - http://127.0.0.1:8080/healthz
curl -sS -X POST -H 'Origin: http://127.0.0.1:8080' \
  -H 'Content-Type: application/json' \
  --data '{"message":"ping"}' http://127.0.0.1:8080/echo/potato
curl -sS -X POST -H 'Origin: http://127.0.0.1:8080' \
  -H 'Content-Type: application/json' -H 'Accept: application/json' \
  --data '{' http://127.0.0.1:8080/echo/potato
```

The last POST is invalid JSON. `examples/hello` answers it with `WriteError`. Send `Accept: application/json` for a JSON error body; the default `Accept` from curl yields escaped HTML.

Minimal `main.go` using the exported API:

```go
package main

import (
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/NullifiedSec/potato"
	"github.com/NullifiedSec/potato/delivery"
	"github.com/a-h/templ"
)

func Hello(name string) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		_, err := io.WriteString(w, "<p>hello "+templ.EscapeString(name)+"</p>")
		return err
	})
}

func main() {
	app, err := potato.New(potato.DefaultConfig())
	if err != nil {
		log.Fatal(err)
	}
	if err := app.Use(potato.RequestID(), potato.Recover(nil), potato.AccessLog(nil)); err != nil {
		log.Fatal(err)
	}
	if err := app.Page(potato.Page{
		ID:      "hello",
		Pattern: "/hello/{name}",
		Render: func(r *http.Request, _ delivery.Profile) templ.Component {
			return Hello(r.PathValue("name"))
		},
	}); err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.ListenAndServe(ctx); err != nil {
		log.Fatal(err)
	}
}
```

`examples/hello` uses a `templ` component from `page.templ` and a JSON `POST /echo/{name}` handler. `examples/blog` is a complete server-rendered blog: embedded Markdown, fingerprinted CSS, templ pages, `/api/posts`, and `--export-dir` static packing. After editing `.templ` files, generate Go with the pinned templ version from this module (`v0.3.1118`):

```sh
go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate
```

`potato.New` validates `potato.Config`. `DefaultConfig` listens on `127.0.0.1:8080` and bounds mutating bodies at 64 KiB. `App.Page` registers a GET/HEAD templ route. Patterns may be literal or Go ServeMux wildcards such as `/hello/{name}` and `/files/{path...}`. `App.Handle` registers an explicit method contract (`GET`, `POST`, `PUT`, `PATCH`, `DELETE`). `App.Use` registers app-level middleware. `App.Handler` freezes registration for `httptest`. `App.ListenAndServe` binds, runs process hooks, and shuts down when the context is canceled.

The framework registers `GET /healthz` and `GET /readyz`. Privacy prefixes `/private` and `/strict` are reserved. Full contracts: [public Go API](docs/PUBLIC-API.md).

External apps can render `templ` at request time, pack HTML with `ssg`, serve fingerprinted files with `assets`, and compile Markdown collections with `content`. `cmd/site` remains the reference-site developer tool, not a public SDK.

## Public API on this tree

These capabilities are exported from `github.com/NullifiedSec/potato` today.

### Middleware

`Middleware` is `func(http.Handler) http.Handler`. `App.Use` registers app-level middleware. `Page.Middleware` and `Route.Middleware` wrap one handler. The first registered middleware is the outermost. App middleware runs after Potato's privacy, admission, body-bound, and CSRF policy.

Built-ins:

- `RequestID()` sanitizes an inbound `X-Request-Id` or generates one, stores it on the request context (`RequestIDFromContext`), and sets the response header.
- `Recover(logger)` converts panics into a generic 500 and logs the panic value and stack. A nil logger uses the logger installed with `App.SetLogger` when the request is served through the App, otherwise `slog.Default`. An explicit non-nil logger still wins. The App also recovers panics that escape middleware and returns a generic 500.
- `AccessLog(logger)` writes a structured `slog` record after each request, including `request_id` when `RequestID` ran first. A nil logger follows the same App logger, then `slog.Default`, fallback as `Recover(nil)`.
- `Compress()` compresses eligible responses with gzip or Brotli according to `Accept-Encoding`. Equal qualities prefer Brotli. Bodies smaller than 1024 bytes stay identity. `CompressWithConfig(CompressConfig)` overrides `MinBytes`, gzip `Level`, `BrotliLevel`, and `ContentTypes`.

Register `RequestID()` **before** `Recover()` so panic logs include `request_id`. `examples/hello` uses that order:

```go
app.Use(potato.RequestID(), potato.Recover(nil), potato.AccessLog(nil))
```

### Binding and validation

- `DecodeJSON[T](r, maxBytes)` reads a bounded body and decodes it with Potato's `strictjson` rules: unknown fields, duplicate keys, trailing data, and invalid UTF-8 are rejected.
- `ParseForm(r, maxBytes)` reads a bounded `application/x-www-form-urlencoded` body. Query parameters are not mixed into the result.
- `FormString` and `FormInt` read posted values.
- Decode failures are `*BindError` with status 400 or 413. Field problems can be collected as `ValidationErrors`, which `WriteError` maps to 422.

### Errors

`HTTPError` is the client-safe failure shape (`status`, `code`, `message`, optional `fields`). Helpers: `BadRequest`, `UnprocessableEntity`, `NotFound`, `InternalError`. `WriteError` writes JSON or escaped HTML from `Accept`, sets `no-store`, and redacts 5xx bodies so internal details stay off the wire.

### Signed cookies

`NewCookieCodec(primary, previous...)` builds an HMAC-SHA256 `CookieCodec`. Each key must be at least 32 bytes. Previous keys are accepted so a rotation can still read cookies signed with the old key. `SetSigned` writes an HttpOnly cookie; `ReadSigned` verifies it. Zero `CookieOptions` keep Path `/`, HttpOnly, and SameSite Lax.

### Subpackages

- `github.com/NullifiedSec/potato/delivery` — `Negotiate`, `EncodingFor`, `SelectEncoding`, presentation profiles, and encoding names.
- `github.com/NullifiedSec/potato/privacy` — cookie-free `standard` / `private` / `strict` namespaces: `Split`, `Path`, `Link`, `WithMode`, `FromContext`.
- `github.com/NullifiedSec/potato/strictjson` — `Decode` rejects duplicate keys, trailing data, and invalid UTF-8.
- `github.com/NullifiedSec/potato/assets` — `New(fsys, opts...)` fingerprints files; `Bundle.URL`, `Lookup`, `Hash`, and `Handler` serve immutable GET/HEAD responses with ETags. Options: `WithPrefix`, `WithGzip`, `WithUnhashed`, `WithMaxFileBytes`, `WithCacheControl`, `WithSubDir`.
- `github.com/NullifiedSec/potato/content` — `LoadFS` / `CompileFS` compile Markdown frontmatter. `Collection.List`, `BySlug`, `ByLocaleSlug`, `ByLocale`, `ByTag`, and `Len` query the result. Slugs are unique per locale.
- `github.com/NullifiedSec/potato/ssg` — `New` / `Page` / `PageFunc` / `Bytes` / `Build` pack HTML once. `Bundle.Handler` serves identity or gzip with ETags; `Bundle.WriteDir` exports files. Options: `WithCacheControl`, `WithGzipSidecars`.

## What you get by default

On the public `App` path:

- Cookie-free privacy namespaces: standard `/`, `/private/`, `/strict/`
- Response headers including `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, a restrictive Content-Security-Policy, and `X-Robots-Tag: noindex`
- GET/HEAD requests stay bodyless
- Mutating routes need a positive body bound (default 64 KiB, hard cap 1 MiB), `no-store`, privacy-scope checks, and same-origin checks when `Origin`, `Referer`, or `Sec-Fetch-Site` is present
- 64 in-flight handlers; overload returns `503` and `Retry-After: 1`
- Request targets capped at 4096 bytes; non-canonical paths rejected
- Panic recovery returns a generic 500 before the response is committed

The bundled site engine adds SSG/SSR/hybrid delivery, presentation profiles (`terminal`, `lightweight`, `enhanced`), encoding negotiation, content compilation, and the rest of the reference portal. That engine is documented under [Documentation](#documentation).

## Why Potato vs stdlib `net/http` + `templ`, Chi, Echo, or Fiber

Use Potato when you want `net/http` plus the defaults above, typed page/route registration, and a contract-tested handler. Use plain `net/http` plus `templ` when you want the smallest handler and will add policy yourself. Chi is a thin router on `net/http`. Echo is a fuller `net/http` framework. Fiber is a separate stack on fasthttp.

This repository has **verified in-process numbers only for Potato vs plain `net/http` + `templ`**. There are no measured Potato vs Chi, Echo, or Fiber results here. Do not treat the table below as a ranking against those projects.

The figures come from [`docs/BENCHMARKS.md`](docs/BENCHMARKS.md): median of three `go test -bench` runs on 2026-12-23, `go1.26.12 linux/amd64`, 4-core KVM guest. Handlers ran under `httptest.ResponseRecorder`. That scope excludes TCP, TLS, kernel sockets, reverse proxies, and disk. These are regression comparisons, not live origin throughput.

The Potato handler in that suite is the **bundled site stack** (observability, privacy/admission policy, routing registry, negotiation, representation selection), not a claim about every public `App` route.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkHTTPDispatch/stdlib-static-home` | 1269 | 2388 | 11 |
| `BenchmarkHTTPDispatch/potato-static-home` | 5193 | 4348 | 37 |
| `BenchmarkHTTPDispatch/stdlib-healthz` | 835.5 | 1008 | 9 |
| `BenchmarkHTTPDispatch/potato-healthz` | 1972 | 1264 | 18 |
| `BenchmarkHTTPDispatch/stdlib-templ-ssr` | 9180 | 5590 | 109 |
| `BenchmarkHTTPDispatch/potato-templ-ssr` | 13426 | 7470 | 136 |

On that machine, stdlib static home was about 4.1× faster than Potato’s full handler (1269 vs 5193 ns/op). Stdlib `/healthz` was about 2.4× faster (835.5 vs 1972 ns/op). Stdlib `templ` SSR was about 1.5× faster (9180 vs 13426 ns/op); rendering dominates that path, so the relative gap is smaller than for static HTML.

Potato’s static-home path measured about 5.2 µs/op. The extra ~3.9 µs versus stdlib static home (5193 − 1269 ns) is the policy work the baseline skips: privacy namespace split, presentation and encoding negotiation, baseline security headers, default `no-store`, a 64-request admission gate, panic-safe observability, and canonical path rejection. Routing registry dispatch itself measured in the same range as raw `http.ServeMux` on the four-route microbenchmarks in the same document.

Reproduce with `make bench` or the commands in [`docs/BENCHMARKS.md`](docs/BENCHMARKS.md). Re-run on the target machine before using the numbers for a release decision.

## Bundled reference site

The default app is a framework reference fixture. Go 1.26+, Node/npm for build-time math, and the pinned Go/npm dependencies are needed for a fresh site build. Production of that binary needs only the compiled executable.

```sh
make math-tools
make generate
make check
make dev
# or:
make build
./bin/site
```

`./bin/site -config /path/to/config.json` overrides the embedded server config. The reference routes include `/` (SSG), `/demo/ssr`, `/demo/hybrid`, and `/healthz`. Details live in the docs index below.

## Documentation

Public framework:

- [Public Go API](docs/PUBLIC-API.md)
- [Reproducible benchmarks](docs/BENCHMARKS.md)
- [`examples/hello`](examples/hello)
- [`examples/blog`](examples/blog)
- [Contributing](CONTRIBUTING.md)
- [Security reports](SECURITY.md)

Reference site engine:

- [Application composition](docs/APPLICATION.md)
- [Route contracts](docs/ROUTING.md)
- [Development workflow](docs/DEVELOPMENT.md)
- [Native documentation](docs/NATIVE-DOCUMENTATION.md)
- [Rich Markdown](docs/RICH-MARKDOWN.md)
- [Localization](docs/LOCALIZATION.md)
- [Discovery / SEO](docs/DISCOVERY.md)
- [Publishing](docs/PUBLISHING.md)
- [Packed content](docs/PACKED-CONTENT.md)
- [REST API](docs/API.md)
- [Assets](docs/ASSETS.md)
- [Deployment groundwork](docs/DEPLOYMENT.md)
- [Observability](docs/OBSERVABILITY.md)
- [Security threat model](docs/SECURITY.md)

## Internals

These files are engineering logs and qualification records. They are useful context. They are not the getting-started path.

- [Architecture](ARCHITECTURE.md)
- [Progress ledger](PROGRESS.md)
- [Launch gates](docs/LAUNCH-GATES.md)
- [POTATOTEST++](docs/POTATOTEST.md)
- [Foundation revision](docs/REVISION-001.md)
- [Corpus qualification](docs/CORPUS-QUALIFICATION.md)
- [Heavy corpus](docs/HEAVY-CORPUS.md)
- [Ingress hardening](docs/INGRESS-HARDENING.md)
- [Proxy qualification](docs/PROXY-QUALIFICATION.md)
- [Recovery drill](docs/RECOVERY-DRILL.md)

## License

Potato is licensed under the Mozilla Public License 2.0 (`MPL-2.0`). See [LICENSE](LICENSE). Modifications to Potato's files stay open source. Applications that import Potato can use any license.
