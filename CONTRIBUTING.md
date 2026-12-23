# Contributing

Potato is pre-`v0.1.0` and under active development. Small, reviewable changes are easier to land than broad rewrites.

## Before you start

- Default branch: `bootstrap/framework`
- Go 1.26+
- Read [README.md](README.md) and [docs/PUBLIC-API.md](docs/PUBLIC-API.md)
- External modules import `github.com/NullifiedSec/potato`, `delivery`, `privacy`, and `strictjson` only. Do not import `internal/`
- Security reports go through [SECURITY.md](SECURITY.md), not a public issue

Potato is licensed under `MPL-2.0`. See [LICENSE](LICENSE). Modifications to Potato's files stay open source; applications that import Potato can use any license.

## Development

```sh
git clone https://github.com/NullifiedSec/potato.git
cd potato
go test -race ./...
go vet ./...
```

Reference-site generation and the full engine check:

```sh
make math-tools   # once, for build-time math
make check        # templ generate, site generate, race tests, vet
```

`examples/hello` is the public API fixture. After editing `.templ` files:

```sh
go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate
```

Keep generated templ Go and committed site artifacts in sync with source. CI regenerates and diffs those outputs.

## Pull requests

1. Branch from current `bootstrap/framework`.
2. Keep the change scoped. Docs, tests, and API work can move separately from engine internals.
3. Add or update tests when behavior changes.
4. Run `go test -race ./...` and `go vet ./...`. Run `make check` if you touch generation, templates, or the reference site.
5. Describe what changed, how you verified it, and any remaining limits.

Public API changes need a matching note in `docs/PUBLIC-API.md` and, when the exported surface changes, `doc.go`.

## Benchmarks

Use the commands in [docs/BENCHMARKS.md](docs/BENCHMARKS.md). Report medians, machine details, and whether the run was in-process `httptest` or a live listener. Do not present unverified comparisons.

## Conduct

Be precise. Keep qualification claims tied to evidence in the tree. Failed trials stay in the record.
