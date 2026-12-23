GO ?= go
TEMPL_VERSION := v0.3.1118

.PHONY: generate check bench build dev release math-tools scalar-tools client-tools asset-tools
generate:
	$(GO) run github.com/a-h/templ/cmd/templ@$(TEMPL_VERSION) generate
	$(GO) run ./cmd/site generate

check: generate
	$(GO) test -race ./...
	$(GO) vet ./...

bench:
	$(GO) test -run=^$$ -bench=. -benchmem ./...

build: check
	$(GO) build -trimpath -o bin/site ./cmd/server

dev:
	GO="$(GO)" python3 scripts/dev.py

release: check
	GO="$(GO)" sh scripts/release.sh

math-tools:
	npm ci --prefix tools/math --ignore-scripts --no-audit --no-fund

scalar-tools:
	sh scripts/scalar-tools.sh

client-tools:
	PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm ci --prefix tools/client --ignore-scripts --no-audit --no-fund

asset-tools:
	npm ci --prefix tools/assets --ignore-scripts --no-audit --no-fund
