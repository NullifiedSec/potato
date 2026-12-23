# Potato — native web engine

See [ARCHITECTURE.md](ARCHITECTURE.md) for accepted direction and qualification requirements, and [PROGRESS.md](PROGRESS.md) for implemented slices and remaining work.

External Go modules can import the public framework API (`App`, `Server`, `Config`) plus `delivery`, `privacy` and `strictjson`. See [public Go API](docs/PUBLIC-API.md) and `examples/hello`. The bundled `cmd/server` / `cmd/site` tools remain the default site engine.

Potato is a Go-native web framework with a self-rendered documentation portal. Its default app is a framework reference fixture, not a production certification. Go 1.26+, Node/npm for build-time math, and access to pinned Go/npm dependencies are needed for a fresh build. Production needs only the compiled executable. The default listener is loopback-only.

```sh
make math-tools
make generate
make check
make dev
# or:
make build
./bin/site
```

Use `./bin/site -config /path/to/config.json` to override the embedded server config (see internal/config/default.json). Configuration rejects unknown/duplicate fields, oversized documents and invalid ports.

Routes: / (precompiled SSG), /demo/ssr (request-time templ), /demo/hybrid (embedded templ fragment plus request-time content), /healthz. The default reference definition owns the demo pages and opts into `/docs`; injected consumer definitions do not inherit those routes or the demo navigation. The shared route catalog drives static builds and runtime registration. All three profiles preserve content and links without JS or CSS. Terminal omits stylesheets, lightweight loads base CSS, enhanced adds a second stylesheet. Select the current page with ?view=terminal|lightweight|enhanced or the footer. The preference is not persisted across ordinary navigation yet; search forms and presentation switches preserve explicit choices and queries. Unknown clients get lightweight; recognized text clients get terminal. Modern UA alone is insufficient for enhanced. Reduced-data signals and explicit choices influence negotiation; no hint solicitation, tracking, cookies or storage.

Static HTML and CSS have build-generated Gzip and Brotli representations. Dynamic rendering defaults to identity on equal quality to avoid runtime compression work; explicitly preferred Gzip is supported. No-store remains the default; exact fingerprinted CSS has browser-only caching in standard/private namespaces. CSS is now referenced through SHA-256 fingerprinted URLs; the initial unversioned CSS routes remain as compatibility aliases.

Generated templ Go and static artifacts must stay synchronized with source using make generate. Generation preserves unchanged artifact timestamps, but is not yet dependency-graph incremental compilation. Three privacy modes, initial localization, release packaging and initial POTATOTEST++ are implemented; SCSS, broader dialect support, deployment qualification and full architecture coverage remain pending. No production performance claims are established.

## Content infrastructure

The developer command compiles content/blogs/{slug}/metadata.json and locale Markdown files (en.md, bn.md or ar.md) using Goldmark v1.8.7. Articles are rendered in all three presentation profiles, precompressed, and embedded in a single generated content.json bundle. Goldmark is a build-only dependency; the server loads precompiled bytes and an inverted search index at startup. The bundle uses JSON/base64 for simplicity; its startup memory cost needs qualification as the corpus grows.

Routes: /{locale}/, /{locale}/blog, /{locale}/blog/{id}, /{locale}/search for en, bn and ar. Search uses a native HTML form and Unicode exact-word AND matching with bounded query length and at most 50 results. Locale-aware Unicode normalization and regional language negotiation are implemented. Search remains exact-word AND matching, with normalized title-term ranking and stable ties; no stemming. HTML listings are not paginated; the API has bounded pagination. JSON catalogs cover common navigation and content controls, but demos/status and some rich content remain English. These are engine fixtures, not final site content.

Metadata requires a matching lowercase directory slug, supported status, localized title and exact locale filename. Optional author, tags, render (ssg only for articles), dialect (commonmark, gfm, extended, rich), indexable, publication.publishAt/expireAt and per-locale publishAt/expireAt. Dates are RFC3339 with timezone offsets. Locale windows can narrow, not widen, global visibility. Scheduled posts require a global start time. Start is inclusive; expiry is exclusive. Draft, preview, archived and expired states are excluded from the bundle; local private previews and archive CLI commands are implemented; hosted authenticated previews remain pending. Unlisted content is direct-access only and noindex; indexable=false excludes search and marks the article noindex but permits public listings. Public routes apply the same time policy, and responses remain no-store. Never deploy confidential embargoed bytes early.

Supported initial Markdown profiles: CommonMark (with heading IDs), GFM, and extended (GFM, footnotes, definition lists, typographer). Raw HTML is omitted and dangerous URLs are blocked by Goldmark. Local PNG/JPEG images and build-time code highlighting are supported as described below. The rich profile adds initial MathML, native flow diagrams and typed components; broader dialect compatibility remains pending. Unknown metadata fields, invalid windows, unsupported locales/dialects, path traversal, non-regular sources and oversized sources fail the build. The source files are trusted repository inputs, not a public upload interface.

POTATOTEST++ dedication: [Technoblade](docs/POTATOTEST.md).

## Advanced content and media

Use fenced code blocks with a language identifier to enable Chroma v2.27.0 highlighting at build time. Lightweight/enhanced variants use class-based markup and a small local stylesheet palette; terminal mode uses plain code blocks. Unknown languages, large fences, or lexer errors fall back to escaped code. No runtime highlighting or JavaScript. The initial CSS palette covers common token classes, not every Chroma style.

Article Markdown can use local images, for example ![Description](assets/potato.png). Only a single regular PNG/JPEG file under the article's real assets directory is allowed (no symlinks, remote URLs, SVG, or traversal). Inputs are capped at 8 MiB, 4096 pixels per dimension, 12 million pixels, 32 unique files and 32 MiB of compiled image bytes per locale entry. Files are decoded and re-encoded (PNG best compression, JPEG quality 82) to remove source metadata and produce canonical delivery bytes; JPEG re-encoding is lossy and may discard orientation metadata. Responsive variants and orientation handling are pending.

Each media URL is scoped to locale, article, SHA-256 of delivered bytes, and filename. The same publication policy gates direct GET and HEAD as gates the article. Draft sources/media are not read; scheduled and expired content is hidden over HTTP. Media is embedded alongside compiled articles; confidential embargoed bytes must not be deployed early. Terminal images become escaped alt text; graphical profiles receive dimensions, lazy loading and a responsive CSS rule. Images are served without extra Gzip compression. CSS is build-precompressed; HTML links use fingerprinted stylesheet URLs. Article/media responses still use no-store.

No AVIF/WebP conversion, general SVG upload support, attachment pipeline, SCSS compilation or full asset deduplication yet. Source CSS is currently embedded to derive stable URLs and duplicated in generated artifacts; optimize if representative profiling justifies it. The bundle format still needs large-corpus qualification.

## Privacy and HTTP cache policy

Standard uses the root namespace; private and strict use /private/ and /strict/. Footer mode links deliberately navigate to the selected mode homepage. All compiled pages and articles include mode-scoped internal navigation and assets; search forms preserve mode, and relative Markdown links are scoped at build time. External links are explicit navigation away from this site, not automatic requests. Mode and presentation are independent; presentation override is page-local except for search controls. No cookies, client storage or application access logging are implemented in any mode. Browser history, pre-existing cookies, browser extensions, hosting/proxy logging, and external sites remain outside server guarantees.

All responses start with no-store. Only successful exact fingerprinted CSS requests in standard/private mode without Cookie or Authorization may opt into private browser caching for one year, with separate ETags for identity, Gzip and Brotli. Standard conditional requests are handled by net/http; strict mode and unversioned CSS aliases bypass caching and validators. No public/shared CDN cache, HTML cache, content media cache or persistent cache yet. Private/strict URLs are noindex. Strict mode must not be inferred from an ordinary URL or Referer; use the strict namespace consistently.

A global 64-request in-flight limit rejects overload with 503 and Retry-After. Request targets are capped at 4096 bytes; noncanonical/ambiguously escaped paths and bodies on all current routes are rejected; the listener independently caps accepted sockets at 128. These controls supplement existing server deadlines and header limits, not a complete abuse-defense or security audit. No authenticated/write endpoints, TLS termination, proxy trust configuration, or per-client rate limiting yet.

## Observability and release groundwork

Use /healthz for liveness, /readyz for initialized readiness, and /status for a native HTML aggregate process snapshot (all available under private/strict namespaces too). /status is no-store/noindex and is not an availability monitor. A fixed-size histogram counts handler outcomes and durations, including private/strict traffic without individual records or mode labels. A 60-second timer publishes completed intervals; fewer than 20 observations suppress traffic statistics. Handler p95 is a bucket upper bound, not network latency. RSS and process CPU are Linux process measurements; Go heap and file size are separate metrics. Browser cache hits and errors before HTTP middleware are not observed. Panic recovery returns a generic 500 before commitment, or aborts a partially committed response without logging panic details. No raw profiling endpoint.

Run make release to stage a checksum-verified local release under .build/releases/<manifest-digest>. See [deployment groundwork](docs/DEPLOYMENT.md) for native systemd, Caddy, rootless Podman and Docker examples and activation/rollback contracts. The release workflow never deploys or uploads. GitHub Actions workflow Engine qualification (`.github/workflows/ci.yml`) is active and verifies modules, race tests, vet, generation, and local origin/ingress smoke. TLS, Caddy/Docker runtime validation, signed provenance, and rollback drills remain pending.

## POTATOTEST++

Initial runnable qualification toolkit in potatotest/runner.py with site.json workload and standard-library unit tests. See [POTATOTEST++](docs/POTATOTEST.md) for exact gates, local commands, resource isolation, scope and limitations. Results live in .build/potatotest; the progress ledger records measured evidence, including failed attempts. Initial actual terminal/browser and CDP network-emulation checks are implemented; physical client constraints and complete accessibility certification remain pending.

## Incremental generation and Brotli

The generator now tracks two coarse stages in .build/generation.json: content (validated public-capable source tree plus developer-tool executable digest) and static (developer-tool executable digest, including compiled templates and embedded CSS). Every expected output is checked against its stored SHA-256 before reuse. Draft-like entries contribute validated metadata, not their bodies or media. Changes in the build tool invalidate both stages conservatively. A content-only edit invalidates content; it does not invalidate static. Missing/corrupt outputs rebuild the corresponding stage. Run go run ./cmd/site generate --force to regenerate both stages; run templ generation first after modifying templates (make generate does that automatically). The cache is local trusted build state, not a security boundary. It is not yet a per-article/transitive dependency graph, parallel scheduler, or atomic multi-file generation transaction; do not edit sources concurrently with release builds.

Brotli v1.3.0 at quality 11 and Gzip best compression are build-only for static pages, articles and CSS. Identity, Gzip and Brotli are selected by client quality and available sizes; ties favor smaller representations. Dynamic pages retain Gzip/identity only; image resources retain identity. CSS validators are encoding-specific; strict mode and scheduled media/article access policy are unchanged. The current content bundle version is 6; independent package contract is article-v3. No runtime Brotli compressor is linked into the server.

## Rich Markdown

The opt-in rich dialect adds fenced display math (build-time KaTeX to native allowlisted MathML), heading-linked TOC, typed callouts, collapsibles, benchmark tables and safe native sequential SVG flowcharts. Terminal output retains escaped math source and readable text/list/table fallbacks. Run make math-tools before generation on a new build machine. See [rich Markdown syntax and limits](docs/RICH-MARKDOWN.md). No client-side KaTeX or runtime Node dependency.

## Localization

English, Bengali and Arabic catalogs with regional language negotiation, RTL, CLDR plurals, localized numbers/dates and normalized exact-word search. See [localization contract](docs/LOCALIZATION.md) for supported routes, fallback and limitations.

## SEO and discovery

Opt-in publicOrigin enables publication-aware sitemaps, localized RSS/Atom, canonical and hreflang headers. Precompiled standard article metadata includes optional description, Open Graph fields and inert JSON-LD. Local development is noindex by default; see [discovery contract](docs/DISCOVERY.md) before enabling public crawling.

## Publishing

The developer CLI now supports draft creation, translation scaffolding, explicit publication windows, validation, local private previews and independently versioned content packages. A verified package can replace embedded content at startup without rebuilding the server. See [publishing commands and contract](docs/PUBLISHING.md). Opt-in Linux packed content can be activated live via operator SIGHUP; no automatic deployment is performed.

## REST API

Enable apiEnabled in server configuration for read-only content access, typed JSON, pagination, RFC 9457 errors and OpenAPI. Optional checksum-pinned local Scalar UI via make scalar-tools. See [API contract](docs/API.md). Disabled by default.

## Security qualification

See [security threat model and repeatable tests](docs/SECURITY.md). Bounded connection and request concurrency, canonical routes, bodyless request policy, fuzz tests and isolated local security smoke are implemented. No claim of full security certification.

## Foundation revision

See [revision 1 findings and architecture disposition](docs/REVISION-001.md) for the focused consolidation, client qualification and remaining scope.

## File-backed content and survival mode

POTPACK1 packages stream immutable precompiled representations from disk, with resumable Linux article checkpoints and optional one-request survival mode. See [packed content contract](docs/PACKED-CONTENT.md) for commands, trust assumptions, qualification and limits. Existing JSON packages remain supported.

The typed route registry and local `go run ./cmd/server -routes` inspection command are described in [route contracts](docs/ROUTING.md).

Declare application pages, fragments and startup/shutdown hooks in `internal/app/default.go`; see [application composition and lifecycle](docs/APPLICATION.md).

For dependency-aware generation, graph inspection, prerequisite diagnostics and the automatic loopback development server, see [development workflow](docs/DEVELOPMENT.md).

Optional responsive article media and local SCSS/raster/SVG/font staging are described in [asset optimization](docs/ASSETS.md).

Optional private runtime profiling and bounded operational history: [runtime diagnostics](docs/OBSERVABILITY.md).

The default reference app documents the engine at /docs when its definition opts in. Author guides using documentation/navigation.json and Markdown; see [native documentation](docs/NATIVE-DOCUMENTATION.md).
