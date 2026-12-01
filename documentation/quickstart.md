## Prerequisites

Go 1.26 or compatible, Node for build-time math, npm, make and Python 3 for optional qualification tools. The runtime does not require Node.

```bash
make math-tools
make build
./bin/site
```

The default listener is loopback on port 8080. Open the documentation at /docs, or inspect the route contracts:

```bash
go run ./cmd/server -routes
go run ./cmd/site doctor
```

## Development

Run the native watcher with `make dev`. Use `make check` for generation, Go tests and vet. The generated representations are build artifacts; update them when changing source.

Next: [rendering and privacy](rendering).
