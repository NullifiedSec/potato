The REST API is optional and read-only. It exposes locales, article lists, article details and search. Privacy namespaces apply to API links, and responses are no-store.

## OpenAPI

```bash
go run ./cmd/site openapi
```

Enable the API with apiEnabled in a local configuration. The OpenAPI document is served at /api/v1/openapi.json when enabled.

## Scalar

The existing optional Scalar API Reference uses a pinned, locally hosted browser bundle. It requires API enablement, numeric loopback listening and a verified bundle digest. It is not enabled on the public documentation portal and must not be publicly proxied.

Use [qualification](qualification) to understand the independent schema checks.
