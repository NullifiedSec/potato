# Potato

Potato is a resource-conscious, stdlib-first native Go web framework. It serves typed SSG, SSR, and hybrid pages, applies strict privacy and cache headers by default, bounds admission, and treats route contracts as something tests can check.

The importable API lives at `github.com/NullifiedSec/potato`. The bundled `cmd/server` and `cmd/site` tools still run the reference site engine in this repository.

**Status:** pre-`v0.1.0`, active development. There is no tagged release yet. The public API can change. This tree is a framework and a reference fixture; it is not a production certification.

## Quickstart

Requires Go 1.26+. The default listener is loopback `127.0.0.1:8080`.

```sh
go get github.com/NullifiedSec/potato@bootstrap/framework
```

Until a tag exists, pin the default branch or a commit. `templ` (`github.com/a-h/templ`) is the runtime component library used by `potato.Page`.

Runnable fixture in this repository:

```sh
git clone https://github.com/NullifiedSec/potato.git
cd potato
go run ./examples/hello
```

Then, in another terminal:

```sh
curl -sS http://127.0.0.1:8080/hello/potato
curl -sS -X POST -H 'Origin: http://127.0.0.1:8080' \
  --data 'ping' http://127.0.0.1:8080/echo/potato
```

Minimal `main.go` using the exported API (same surface as `examples/hello`):

```go
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/NullifiedSec/potato"
	"github.com/NullifiedSec/potato/delivery"
	"github.com/a-h/templ"
)

func main() {
	app, err := potato.New(potato.DefaultConfig())
	if err != nil {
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

`Hello` is a `templ` component. See `examples/hello/page.templ`. After editing `.templ` files, generate Go with the pinned templ version from this module (`v0.3.1118`):

```sh
go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate
```

`potato.New` validates `potato.Config`. `DefaultConfig` listens on `127.0.0.1:8080` and bounds mutating bodies at 64 KiB. `App.Page` registers a GET/HEAD templ route. Patterns may be literal or Go ServeMux wildcards such as `/hello/{name}` and `/files/{path...}`. `App.Handle` registers an explicit method contract (`GET`, `POST`, `PUT`, `PATCH`, `DELETE`). `App.Handler` freezes registration for `httptest`. `App.ListenAndServe` binds, runs process hooks, and shuts down when the context is canceled.

The framework registers `GET /healthz` and `GET /readyz`. Privacy prefixes `/private` and `/strict` are reserved. Full contracts: [public Go API](docs/PUBLIC-API.md).

External apps currently render `templ` at request time. The content compiler, SSG generator, packed packages, and `cmd/site` are not a public SDK yet.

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
