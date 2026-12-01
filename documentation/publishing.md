Article metadata defines a global publication state, locale-specific source and optional visibility windows. Draft and preview bodies are excluded from public compilation.

```bash
go run ./cmd/site content new example en "Example"
go run ./cmd/site content translate-draft example bn "বাংলা"
go run ./cmd/site content locale-release example bn
go run ./cmd/site content plan 2027-01-01T00:00:00Z
```

## Publication boundaries

A translation hold may narrow but never widen the article state. Publish time is inclusive and expiration time is exclusive. A new verified package must be activated to withdraw previously published data.

Protected previews use a separate loopback TLS listener with authentication, not a public route.

## Documentation sources

The documentation navigation manifest explicitly lists public guides. They compile separately from blog packages and are updated with the executable. Unlisted files and engineering reports are not automatically published.

See [native component examples](components).
