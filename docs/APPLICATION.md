# Application composition and lifecycle

The application-owned composition root is internal/app/default.go. The
default `cmd/server` and `cmd/site` binaries inject that definition. Engine
runtime, generation and catalog helpers accept an injected
application.Definition and do not import the reference app. Catalog helpers
remain type and artifact aliases; no duplicate route declarations are
required. This remains the bundled site-engine composition path: a
compile-time, trusted, internal Go interface, not a sandbox for untrusted
plugins. External modules should use the public `potato.App` API in
[public Go API](PUBLIC-API.md) rather than importing `internal/`.

The shared document shell does not include `/demo/ssr`, `/demo/hybrid` or
`/docs` navigation. The reference pages add those links themselves. Native
documentation routes register only when Definition.Documentation is true.
Consumer definitions that leave the flag false do not inherit `/docs`.

## Declare pages

Add a Page to Definition().Pages, with a unique lowercase slug ID and a
literal GET path. SSG uses Static(profile), SSR uses Dynamic(request,
profile, instant, fragment), and hybrid uses Dynamic with a declared
fragment from Definition().Fragments. The existing templ components are
examples. New fragments use fragment-<id>.html; the original intro.html name
is preserved. Page IDs in the fragment namespace are reserved.

Application paths are literal lowercase slug paths (or exact root /{$}).
Engine, locale, API, assets, privacy and content route namespaces are
reserved. A second path segment of blog or search is reserved even for
unknown locales to prevent shadowing engine wildcard routes. There are no
custom wildcard or mutating routes yet. Existing home SSG negotiation
requires ID home at the root.

Run make generate and rebuild after declaration changes. The same definition
drives build and runtime; generated artifacts must correspond to that
definition. The generator rejects unexpected stale generated files instead
of silently deleting them; inspect and explicitly retire stale outputs
when removing pages. Missing required artifacts fail configured startup.
An alternate definition injected for tests does not regenerate embedded
artifacts. Do not use it to substitute different SSG content under an
existing artifact ID without rebuilding.

Engine policy remains in place (admission, request validation, privacy,
compression, no-store and observability). Trusted application components
must escape untrusted input and respect the privacy context; arbitrary Go
code is not isolated. The definition is copied at construction, including
page slices and fragment maps; callback-owned state must be concurrency
safe. Content-only reload reuses the same definition.

## Process lifecycle

Add named application.Hook entries to Definition().Hooks. A Start callback
receives a startup-only context and returns an optional Cleanup callback
and error. The startup context is canceled after initialization, so do
not use it as the lifetime of a background worker. A worker should own a
separate context and stop/join it in Cleanup. No hook runs during generation,
route inventory or handler-only service construction.

The server validates configuration and artifacts, binds the listener,
starts hooks sequentially, and only then begins HTTP serving. Duplicate or
invalid hook IDs fail validation before side effects. Startup errors roll
back successful earlier hooks in reverse order using a fresh context.
A failing hook owns cleanup of its partially initialized resources.

On shutdown, readiness is lowered, HTTP requests drain within the existing
10-second deadline, then cleanups run in reverse order. Cleanup errors are
joined rather than stopping remaining cleanup. Stop is idempotent even
with concurrent callers. Startup and cleanup each receive a 10-second
cooperative context; arbitrary callbacks that ignore cancellation cannot
be forcibly stopped, and a forced HTTP shutdown is not proof every
application goroutine has exited. Hook panics are not recovered. Do not
put sensitive data in errors. Content activation does not rerun process
hooks. No generation hooks, plugin discovery, automatic worker restart,
authentication extension or external SDK yet.

## Verification

The test fixture declares a custom SSR page and process hook without
changing engine routes. Live HTTP tests prove no serving before startup,
strict-mode rendering, cleanup after an in-flight response drains,
startup rollback, listener release and no lifecycle side effects from
inventory. Other tests cover concurrent idempotent Stop, cleanup errors,
cancellation, duplicate hooks, hybrid rendering, frozen declarations,
reserved paths, missing artifacts and custom SSG generation across all
nine privacy/profile combinations. Default generated files (36), route
inventory and OpenAPI output are byte-identical to before the change.
Go race tests, vet, module verification and live security smoke pass.
Evidence in .build/application-001/. No production deployment, browser
regression or throughput rerun.
