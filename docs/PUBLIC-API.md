# Public Go API

Potato now exposes a minimal importable framework surface so an external
module can `go get github.com/NullifiedSec/potato` and run its own
`main.go`. The bundled `cmd/server` and `cmd/site` tools still run the
internal site engine; they are unchanged.

## Packages

| Package | Role |
| --- | --- |
| `github.com/NullifiedSec/potato` | `App`, `Server`, `Config`, page/route/hook registration, lifecycle |
| `github.com/NullifiedSec/potato/delivery` | Presentation and encoding negotiation |
| `github.com/NullifiedSec/potato/privacy` | Cookie-free standard/private/strict namespaces |
| `github.com/NullifiedSec/potato/strictjson` | Duplicate-key rejecting JSON decode |

All other implementation stays under `internal/`. External modules must
not import those packages.

## Compose and serve

```go
app, err := potato.New(potato.DefaultConfig())
if err != nil {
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

A runnable fixture lives in `examples/hello`.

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

## Configuration

`Config` accepts `listen`, optional `publicOrigin`, and optional
`maxBodyBytes`. `LoadConfig` and `DecodeConfig` use `strictjson`. The
default listener is loopback `127.0.0.1:8080`.

## Limits

This slice does not publish the content compiler, SSG generator, packed
packages, or `cmd/site` as a public SDK. External apps render templ at
request time. Authentication, cookies and per-client rate limits remain
unimplemented. `templ` remains the only direct runtime dependency.
