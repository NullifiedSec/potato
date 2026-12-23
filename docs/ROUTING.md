# Typed route contracts

Milestone 23 establishes the internal registry shared by the server and its build catalog. The public framework App now consumes the same contract rules; see [public Go API](PUBLIC-API.md).

## Registration and validation

- internal/routing.Contract declares a stable ID, Go ServeMux pattern, route kind, cache policy, privacy scope, content dependency and optional OpenAPI operation ID.
- internal/application.Page pairs SSG, SSR or hybrid rendering with the applicable typed callbacks. internal/site/catalog remains a compatibility alias over the application definition. Catalog validation runs before generation and runtime construction; missing callbacks, unsafe artifact IDs, conflicting patterns and unknown hybrid fragments fail before serving.
- Site routes declare an explicit method. GET patterns keep implicit HEAD handling. `POST`, `PUT`, `PATCH` and `DELETE` are accepted only with kind `action` and a bounded `maxBodyBytes`. API routes intentionally use path-only patterns so their existing dispatcher retains method errors and RFC 9457 responses. Explicit API and privacy-prefix namespaces are reserved for the engine.
- Registry registration validates the declaration and delegates wildcard/conflict checks to Go ServeMux, including `{name}` and `{path...}` parameters. Duplicate IDs, duplicate operation IDs, nil handlers and invalid policy combinations fail at construction. Register during initialization only; no mutation after dispatch begins.
- Runtime dispatch uses the existing native router and existing admission/privacy/observability wrappers. There is no route-inventory lookup in the request path. Content generation swaps preserve the same route contracts, with each inventory owned by its generation.

The cache, privacy and content-dependency fields document current policy; they are not an authorization mechanism, a cache invalidation scheduler, or an automatic middleware generator. Existing handlers enforce publication windows, no-store, fingerprinted CSS exceptions, standard-only discovery/docs and API dispatch. The default site engine still registers only bodyless GET routes. The public App enforces body bounds, no-store, privacy scope and same-origin checks on mutating routes. Application composition and process hooks are now available; see [application composition](APPLICATION.md). Authenticated routes and explicit content dependency graphs remain future work.

## Inspect actual configured routes

From the project root:

    go run ./cmd/server -routes
    go run ./cmd/server -config /path/to/config.json -routes

The command validates the actual configured service and prints a sorted JSON inventory before opening a listener. It does not deploy or activate a service. An external package must still pass its normal checksum and compatibility checks; the API and optional Scalar routes appear only when configured. The inventory contains route patterns and policy classifications, not article contents or request records. A standard-only discovery route may be registered but still return 404 under its normal origin/privacy policy.

The default configuration currently registers 39 route patterns (including 10 native documentation routes); API-enabled configuration registers 44, including the OpenAPI endpoint. Scalar adds its three optional docs routes. Counts exclude implicit HEAD and privacy namespace transformations.

## Verification

Tests cover invalid route declarations, duplicate/conflicting patterns, nil handlers, API operation IDs, catalog render modes and missing fragments, inventory ordering and copy isolation, and opt-in API visibility. Existing full race suite passes, including generation reload, content/privacy, publication and API behavior. OpenAPI CLI output is byte-identical before and after the change. A rebuilt server passed 38 live rejection checks, 128 accepted-socket cap, readiness recovery and graceful shutdown. Evidence: .build/route-registry-001/{default-routes.json,api-routes.json,openapi-before.json,openapi-after.json}. No new browser or high-throughput qualification was run; no production deployment.
