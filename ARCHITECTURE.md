# Architecture Plan and Engineering Direction

Date: 2026-11-25
Status: Architecture decisions accepted; implementation and qualification pending.
Reference application: nullifiedsec.com
Engine name: Potato.

## 1. Purpose and scope

Build a reusable, efficient native web application engine, its developer tooling, and a resource-constrained testing suite (POTATOTEST++). nullifiedsec.com will be the first real application and reference implementation, not the limit of the engine's capabilities. The portfolio's branding, design, actual pages, content, and commercial features are deliberately deferred.

The infrastructure itself should demonstrate credible engineering competence: useful functionality, accessible delivery, privacy, security, measurable performance, and maintainable abstractions. Avoid a framework-building detour that delays a useful reference application indefinitely.

## 2. Non-negotiable direction

- Requirements dictate technology, not vice versa. Do not silently drop requirements to fit a framework; document genuine protocol limitations and provide workable alternatives.
- Correctness, security, privacy, complete core functionality, accessibility, and compatibility come before performance; performance and resource efficiency come before development convenience. Maintainability remains essential.
- Accept reasonable implementation complexity where it yields measurable resource savings without losing functionality. Hide that complexity behind clear, reusable developer interfaces.
- Standard-library-first, build-time-first, progressive-enhancement-first. Dependencies must earn their place through reliable functionality or demonstrated maintenance/performance benefit. Never reinvent security-sensitive primitives merely to avoid dependencies.
- All essential content and workflows must work on weak servers and weak clients, including terminal browsers and clients without JavaScript or CSS. Optional enhancements must degrade gracefully.
- Prefer precomputation, bounded resources, explicit contracts, reproducibility, and measured results. Avoid speculative optimization, gratuitous abstractions, and vanity zero-dependency targets.
- Self-hostable and portable; no mandatory proprietary service, CDN, database, container runtime, or frontend runtime.

## 3. Accepted technology stack

| Concern | Selection |
| --- | --- |
| Server | Go, standard library net/http |
| Components | templ (generated Go components) |
| Rendering | SSG, SSR, hybrid; static-first |
| Styling | Native CSS and build-time compiled SCSS (standalone Dart Sass candidate) |
| Interactivity | Native HTML first, optional feature-specific vanilla JavaScript |
| Content | Markdown, Goldmark primary parser, extension/dialect adapters |
| Configuration and metadata | Typed JSON |
| Internationalization | JSON catalogs, golang.org/x/text, locale-aware pluralization library where needed |
| Persistence | File-first; optional SQLite for mutable data |
| Search | Build-time inverted index, Go search endpoint, native HTML forms |
| Assets | Build-time optimization, fingerprinting, precompression, embed; optional external large media |
| Build | Incremental, content-addressed, dependency-aware, bounded parallelism; Go compiler/cache |
| Developer tooling | Custom Go CLI, optional thin Makefile |
| API | REST-first, JSON, OpenAPI, Scalar |
| Deployment | Go + systemd, Go + Caddy, Podman, Docker |
| Observability | slog, runtime metrics, private pprof, health checks, custom counters |
| Testing | Go testing, integration, E2E, fuzz, security, accessibility, performance and POTATOTEST++ |

Exact dependency versions, drivers, extension packages, compiler implementations, and resource thresholds must be verified before adoption. Advanced interactivity can evaluate Web Components, HTMX, Preact, Svelte or WASM per demonstrated need; never force a runtime onto unrelated pages.

## 4. Engine organization

A modular monolith: initially one repository, one Go module, one production application process. Explicit packages and dependency direction, not independent network services. No internal HTTP calls between modules, unnecessary message brokers, or interface for every function. Use typed configuration, small cohesive packages and clear boundaries; extract reusable libraries only after actual use cases establish stable contracts.

Current repository layout:

    cmd/site/                  developer CLI, generation, packaging, and previews
    cmd/server/                application entrypoint
    cmd/pack-supervisor/       Linux packed-build recovery supervisor
    internal/app/              default application composition root
    internal/application/      application definition, pages, and lifecycle hooks
    internal/site/             built-in site runtime, views, assets, and generated artifacts
    internal/site/catalog/     compatibility aliases over the application definition
    internal/routing/          typed route registry
    internal/delivery/         negotiation and representation selection
    internal/content/          content model, locales, packages, and search
    internal/content/compiler/ build-only Markdown, media, and documentation compiler
    internal/privacy/          privacy namespaces
    internal/admission/        request/socket admission and adaptive limits
    internal/hotcache/         optional packed-content hot cache
    internal/api/              opt-in read-only REST API and OpenAPI
    internal/config/           typed JSON server configuration
    internal/observability/    metrics, health, and process sampling
    internal/documentation/    native documentation model
    internal/buildcompress/    build-time Gzip and Brotli helpers
    internal/strictjson/       bounded JSON decoding
    content/                   Markdown, JSON metadata, and media fixtures
    documentation/             native framework documentation sources
    deploy/                    supported deployment examples
    docs/                      contracts and engineering documentation
    potatotest/                POTATOTEST++ qualification toolkit
    scripts/                   local development, release, and smoke helpers
    tools/                     pinned math, asset, client, and API tooling

The built-in reference site still lives under internal/site and internal/app. There is no importable public Go API yet; extracting one is the next scoped phase.

The application layer registers pages, APIs, components, and content collections. The engine provides safe defaults and explicit overrides for rendering, localization, cache policy, privacy, security, metrics and metadata. Register extensions and lifecycle hooks through typed interfaces; avoid dynamic plugin infrastructure until justified. Site-specific design and business logic stay outside engine internals.

## 5. Rendering and build pipeline

- SSG: generate full known public representations at build time. Embed or package their optimized bytes and manifest.
- SSR: support request-specific rendering through the same templ components. Precompile static layouts and reusable fragments where possible; do not pretend request-dependent output can be precomputed.
- Hybrid: combine precompiled static fragments/shells and dynamic server-rendered sections without mandatory client hydration.
- Every known page should have its eligible static content precompiled; choose rendering strategy per route. Avoid buffering/copying unnecessarily, but preserve error handling and response integrity.
- Native semantic HTML is the baseline. CSS and JS enhance it, not replace it. Native links and forms remain usable without JS.
- Build SCSS to CSS; optimize/fingerprint CSS, JS, media, fonts and generated artifacts; precompress eligible assets (Gzip and optionally Brotli). Serve identity and compatible fallback formats.
- Responsive images, AVIF/WebP and PNG/JPEG fallback as appropriate; optimize SVG safely, subset fonts with language coverage intact. No production image transformation by default.
- Embed essentials into the Go executable with embed; support external content packages and large assets when useful.
- Content-addressed incremental builds: explicit dependency graph and hashes of inputs, transitive dependencies, configuration, target, and tool versions. Reuse artifacts, invalidate affected outputs, parallelize within configurable CPU/RAM limits. Preserve deterministic/reproducible builds and Go's own compilation cache.
- Build outside production. Validate generated artifacts, exclude drafts and protected content, check links and manifests, profile build stages and report why artifacts rebuilt. Watch files and reload efficiently during development.

## 6. Content engine and advanced Markdown

Target broad, documented support for original Markdown, CommonMark and GFM, GitHub extensions, PHP Markdown Extra, MultiMarkdown, Pandoc Markdown, Obsidian-style constructs and advanced extensions. Dialect-specific syntax can conflict; use explicit compatibility profiles and test fixtures, not claims of universal compatibility without evidence.

Goldmark is the primary Go AST/parser. Evaluate extensions, Chroma for highlighting, KaTeX-generated HTML/MathML for math, Mermaid/Graphviz/PlantUML static diagrams, and optional dialect-specific build-time converters such as Pandoc or remark/rehype. Actual MDX/JSX is a separate trusted build-time compilation path, not arbitrary JS execution on production. Treat these tools as candidates until dependency and compatibility checks pass.

Feature targets: tables, task lists, footnotes, citations/bibliographies, definition lists, abbreviations, callouts, heading anchors, TOC, wikilinks, embeds, superscripts/subscripts, emoji, captions, keyboard notation, code highlighting, math, diagrams, native collapsibles, attachments, media, and registered templ components for charts/benchmarks and other rich content. Rich features must have appropriate semantic/text fallbacks; terminal readers must retain essential meaning. Prefer build-time rendering; interactive demos load only their necessary enhancements.

Explicit trust policy: escape ordinary content, sanitize untrusted HTML and generated SVG/HTML, validate links and component arguments, sandbox or isolate trusted build-time executable content where appropriate. No arbitrary code in runtime Markdown or public submissions. Restrict remote fetches, paths and build resources.

## 7. Content lifecycle and publishing

Git is source of truth for authored content, metadata, history and review. Support all three publication models:
- A (production default): immutable executable releases containing precompiled content.
- B (optional): independently built, versioned content packages, compatible with the executable; manifest/integrity validation, atomic activation and rollback without server restart.
- C (primarily development): live filesystem sources with controlled rebuilds; production use requires explicit validation and safe activation. Do not parse Markdown for every request.

Each content item has a stable ID, JSON metadata, locale-specific Markdown, and media. Example:

    content/blogs/engineering-for-potatoes/
      metadata.json
      en.md
      bn.md
      assets/

Example metadata (illustrative schema, not implemented):

    {
      "id": "engineering-for-potatoes",
      "author": "NullifiedSec",
      "status": "scheduled",
      "publication": {
        "publishAt": "2026-12-01T12:00:00+06:00",
        "expireAt": null
      },
      "locales": {
        "en": {"source": "en.md"},
        "bn": {"source": "bn.md", "publishAt": "2026-12-03T12:00:00+06:00"}
      },
      "tags": ["go", "performance"],
      "render": "ssg",
      "dialect": "extended",
      "indexable": true
    }

Publication states: draft (excluded from production), protected preview, scheduled, published, unlisted (not secret), archived, expired. Derive effective visibility from state and server time, using explicit time offsets and UTC internally. Do not mutate source metadata at activation. Locale-specific publication windows must be respected. Define precedence and valid state transitions before implementing the schema.

Ordinary scheduled posts can be compiled/deployed early and gated by activation/expiry timestamps; no redeploy or mandatory scheduler required for ordinary request-time visibility. Also support scheduled CI releases and independent content package activation, scheduled versions/translations, time-limited notices, seasonal configuration, and recurrence as justified. Precompute transition boundaries and invalidate affected listings. Confidential/embargoed content must not be deployed early (embedded bytes are extractable by someone with artifact access). Drafts/secrets must not enter public source repositories, previews, release artifacts, or public indexes.

Enforce publication policy for article routes, representations, attached assets, search results, listings, feeds, sitemaps, metadata, alternate locales, cached 404s and redirects. Cache freshness cannot extend across the next relevant transition; purge or bypass caches where exact visibility cannot be guaranteed. Protected previews require access control and no-store, not merely robots directives. Support content validation, preview, publication inspection and history through CLI commands editing source files; no mandatory CMS or admin UI.

## 8. Localization and routing

- JSON translation catalogs, typed helpers, BCP 47 language matching via x/text, appropriate pluralization, locale-aware dates/numbers, translated metadata and independent article translations. Support RTL, direction attributes, fonts and layout. Define fallback rules and avoid claiming untranslated content is translated.
- Support major languages through extensible catalogs; actual language list and translation quality are application decisions.
- Central typed route registry owns rendering, permissions, caching, content dependencies, metadata, localization and API documentation.
- Explicit localized URLs: /en/, /bn/, /en/blog/{slug}, /en/search, etc. Root can negotiate locale; explicit locale and user preference take precedence. Stable canonical URLs, redirects and localized alternate links.
- /status, /preferences, /api/v1/, /assets/{hash}/{file}, /sitemap.xml, /robots.txt and localized feeds as engine conventions where enabled. The actual website's page list remains undecided.
- Presentation changes should not create uncontrolled SEO duplicates. Provide explicit URL-based preferences that work without cookies or JS, propagate as needed and canonicalize presentation variants.

## 9. Adaptive delivery and confidence negotiation

Independent dimensions: presentation (terminal/lightweight/enhanced), privacy (standard/private/strict), locale, encoding, and optional theme or media preferences. Do not conflate device power, browser support, and privacy. Select from bounded profiles; no unbounded per-user-agent variant explosion.

Combine user agent, recognized terminal clients, client hints, available browser capability information, client-side feature detection, network/device signals and explicit user preference. Evaluate hard compatibility constraints before scoring. Explicit compatible preference takes precedence; otherwise select highest confidence eligible representation, falling back to lightweight for unknown or conflicting evidence. Scores are heuristics, not calibrated probabilities. Expose an unobtrusive preference control (e.g. footer/preferences), not an intrusive prompt. Use feature detection for optional client enhancements; first HTTP request cannot reveal arbitrary client capabilities reliably.

Terminal: semantic HTML, text equivalents, native navigation/forms, no required CSS or JS.
Lightweight: minimal optimized CSS/media, optional JS.
Enhanced: richer styling and feature-specific enhancements, same core content and actions.

Limit collected signals to delivery necessities; no persistent fingerprinting, especially in privacy modes. Do not store capability history when prohibited. Establish deterministic scoring rules, tie-breaks, confidence thresholds, compatibility fixtures and negotiation tests before shipping.

## 10. Caching and asset delivery

Combine:
- Precompiled embedded representations for all eligible pages and static fragments.
- Bounded in-memory cache for frequently accessed outputs or expensive results, only where profiling justifies it.
- Optional bounded filesystem cache for expensive generated artifacts, with atomic writes, versioning, permissions, eviction and invalidation.
- Browser/HTTP caching with correct ETag, Last-Modified where meaningful, Cache-Control, conditional requests, Vary and encoding selection.
- Optional Cloudflare edge caching; the origin works independently.

Cache identity must include every relevant representation dimension, content/release version and policy. Never mix locale, presentation, privacy, authentication, content activation, or encodings. Prefer canonical bounded variants; bypass edge HTML caching when safe cache partitioning is unavailable. Cloudflare must not override no-store or visibility rules. Test edge/origin behavior including scheduled activation, stale responses and cached errors. Version assets by content hash; avoid stale redirects/listings. Do not cache personalized or sensitive responses in shared caches.

Bound memory by bytes, avoid unnecessary duplicate copies of embedded data, coordinate concurrent misses, instrument hits/misses and invalidate on release/content transitions. Strict mode bypasses browser/shared response caching but may reuse immutable non-personal internal artifacts safely. Strict-mode asset requests need equivalent policy, not ordinary cacheable asset URLs with no isolation.

## 11. Privacy and security

| Policy | Standard | Private | Strict |
| --- | --- | --- | --- |
| Tracking | None | None | None |
| Essential cookies | Permitted | None | None |
| Client storage | Preferences only | None | None |
| Browser caching | Permitted | Permitted | no-store |
| Third-party requests | Explicitly controlled | None | None |
| Persistent access logs | Minimized | Anonymized/minimized | Disabled where feasible |
| Core public functionality | Full | Full | Full |

Central enforcement across pages, assets, APIs, preferences, search, errors, logging and edge caches. Strict mode must not require cookies, local/session storage, service workers, or client caching. Use explicit preferences without persistence; provide a cookie-free workflow. Clearly document limits: browser history, intermediary/hosting logs and external systems cannot be guaranteed absent by server headers alone. Essential security and abuse controls must remain effective without unnecessary personal-data retention.

Security defaults: contextual escaping, strict input and schema validation, safe URL/path handling, CSRF protection when applicable, secure cookies if permitted, CSP and appropriate response headers, TLS, request size and concurrency limits, timeouts, bounded rate limiting, authorization, safe error handling, content sanitization, dependency/secret scanning, fuzz testing and least privilege. No unprotected debug, pprof, private logs or raw metrics endpoints. Treat reverse proxy headers as trusted only from configured proxies; prevent spoofing, cache poisoning, host injection, traversal and public exposure of drafts. No custom crypto. Secrets never enter Git or embedded public assets. Document threat model and test policy enforcement.

## 12. Persistence, search and APIs

File-first and stateless where possible. Typed JSON configuration and catalogs, immutable precompiled search indexes, ephemeral bounded memory, optional filesystem cache. Optional SQLite for genuinely mutable records (driver to be qualified; database/sql alone is not a driver). Never initialize a database when not required; choose transactions, migrations, backup/restore and concurrency policy before mutable features. Use environment or protected secret files for secrets. Optional bounded persistent metrics snapshots. No Redis or distributed datastore without measured need.

Build locale-aware inverted indexes alongside content; search via Go endpoint and native form, optional JS for instant results. Define tokenization/ranking per language and enforce publication/access policy before returning matches or snippets. No index exposure of drafts or embargoes.

REST-first HTTP-native API, JSON, /api/v1/, typed validation, RFC 9457 Problem Details, OpenAPI contracts and Scalar documentation UI. Generate/validate API spec at build time where practical; serve raw spec independently of JS. Application-specific authentication/authorization; cursor or offset pagination as appropriate, native streaming/SSE, optional WebSockets when justified. UI docs assets isolated from ordinary pages and subject to privacy policy. No public API or write endpoint enabled merely because engine supports it.

## 13. SEO, accessibility and reliability

Generate canonical URLs, localized metadata and hreflang, XML sitemaps, robots policies, RSS/Atom, Open Graph, JSON-LD, redirects and optional machine-readable representations/llms.txt. Correct indexing/publication rules; robots.txt is not authorization. Avoid variant duplication and stale scheduled content. Use build-time generation wherever possible.

WCAG 2.2 AA minimum conformance target, adopt applicable practical AAA criteria; semantic HTML, keyboard/focus, screen-reader/manual checks, contrast, reduced motion, zoom, RTL, resilient typography and error reporting. Test no JS, no CSS, no images/fonts, slow networks and legacy clients. Automated checks supplement, not replace, manual verification. Core user journeys must work in actual terminal browsers such as Lynx and w3m.

Fail safely: invalid production config fails startup; invalid packages retain last valid snapshot; cache failure serves origin; optional external service failure disables only enhancement; overload applies backpressure and controlled rejection; memory pressure evicts caches; graceful shutdown and request cancellation. Recovery middleware, native error pages, health/readiness checks, backup/restoration and rollback tests. Cloudflare outage fallback requires a deliberately secured reachable alternative; do not expose origin or weaken access controls accidentally.

## 14. Deployment and release engineering

Officially support native Go + systemd, Go + Caddy (TLS/reverse proxy), rootless Podman and Docker. Same application behavior across supported deployments. Single executable with configuration and optional data/content packages; no mandatory containers or extra services. Portable builds for selected OS/architecture targets. Keep production resources dedicated to serving, not compiling.

Git-first releases: protected main, reviewed PRs, GitHub Actions, pinned build tools, change classification, incremental build, tests/security/accessibility/performance checks, protected preview, immutable versioned binary or compatible package, checksums/provenance verification, serialized deployment, atomic activation, health verification, previous artifact retention and rollback. Verify exact candidate artifacts; separate build from production activation. No production changes without authorization. Zero-downtime requires a suitable deployment strategy (e.g. proxy handover); a systemd restart alone is not zero-downtime. Plan compatibility for state migrations and rollback, cache invalidation, and failure recovery.

Content-only releases can use A or B; application changes produce an executable release; scheduled activation can occur within a deployed artifact. Rollback must restore compatible content and application versions. Test restoration of mutable data if enabled.

## 15. Observability and public status

Structured slog with redaction and privacy-aware log retention; Go runtime metrics, custom bounded counters/histograms, private pprof, CPU/memory profiling, request timing, health checks, load tests and optional OpenTelemetry when warranted. Distinguish app RSS from heap and total host/container memory; separate origin latency from edge and end-to-end latency.

Public /status should show only safe aggregated, periodically generated snapshots: availability, origin latency percentiles, application RSS, CPU, cache hits, uptime, artifact size, representation/transfer sizes, compression savings, benchmark methodology, historical results and disclosed resource allocation as appropriate. No raw request data, identifying signals, internal topology, secrets, raw profiles or sensitive operational detail. Clearly label real measurements, window, sample counts, environment and simulated benchmarks. Status must not trigger expensive profiling or introduce disproportionate overhead. Use minimal native HTML with optional enhanced graphs.

## 16. Performance budgets and POTATOTEST++

Initial proposed budgets (not measurements or guaranteed capabilities):

| Metric | Initial target |
| --- | --- |
| Production test allocation | 1 shared vCPU, 128 MB RAM |
| Extreme server test allocation | 0.25 vCPU, 64 MB RAM |
| Idle application RSS | under 20 MB |
| Origin SSR p95 | under 10 ms for defined representative workload |
| Compressed baseline HTML | under 15 KB for representative baseline pages |
| Lightweight initial transfer | under 50 KB for representative baseline pages |
| Mandatory JavaScript | 0 KB for core workflows |
| Mandatory third-party requests | 0 |
| LCP | under 1 s in defined baseline test conditions |
| CLS | 0 target for representative pages |

Define units, actual hardware/container constraints, payload fixtures, cold/warm cache, concurrency, request mix, test duration, percentile method, repeatability and tolerated variance before enforcing numeric gates. Large articles/media need explicit budgets, not a dishonest blanket guarantee. Measure allocations, RSS, CPU, GC, latency distribution, throughput, binary size, cold starts, cache efficiency, bandwidth and client responsiveness. Publish raw methodology with safe aggregate results. Do not claim a test passed until executed. Revisit thresholds only transparently with evidence and approval.

POTATOTEST++ is an engine-independent test toolkit developed alongside actual needs, with nullifiedsec.com as its first target. It asks how much can be removed before core functionality fails. Proposed profiles:
- Absolute Potato: 0.25 vCPU/64 MB server, constrained network profile as a separate dimension.
- Server Potato: 1 vCPU/128 MB server.
- Ancient Potato: older/low-end client, representative 512 MB device where feasible, slow 3G; use real hardware or explicitly label emulation.
- Terminal Potato: actual Lynx and w3m, no JS/CSS requirements.
- Independently vary bandwidth (e.g. 128 Kbps), high latency (e.g. 1000 ms), packet loss, blocked cookies/storage/fonts/images, JS/CSS disabled, keyboard-only navigation and accessibility tools.

Define per-site essential journeys and verify semantic content, navigation, form submission, search, publication visibility, privacy, graceful degradation and security in each applicable profile. Test terminal and no-JS paths as real clients, not only screenshots. Resource limits must be enforced, measured and documented; report server and client constraints separately. Certification is only based on defined tests that actually passed. No fabricated performance claims.

Testing: unit, integration via httptest, component rendering, end-to-end browser/terminal, manual visual screenshots and accessibility, fuzzing, security regression, race checks, dependency scanning, contract tests, scheduling/time-boundary and cache-isolation tests, deployment/rollback tests, load and benchmark tests. Include deterministic fixtures, CI regression reports and clean/incremental build equivalence. Production-like configuration must be exercised.

## 17. Developer experience

Custom Go CLI, built incrementally with actual workflows. Proposed commands: site dev, build, check, preview, new page/blog/component, content list/drafts/scheduled/validate/preview/schedule/history, translate, bench, audit, doctor, test (all/accessibility/potato/security), and deployment tooling as authorized. Commands that modify Git sources must make changes transparent. Dev mode supports live reload and useful diagnostics; build reports dependency invalidation. Prefer familiar conventions, typed registration and clear errors. Provide documented escape hatches; no hidden magic for policy changes.

The developer declares a route, component, content collection, rendering mode and necessary overrides. Default engine policies cover validation, negotiation, compression, localization, SEO, security and metrics. Keep a small stable API; introduce abstractions only when their use cases are demonstrated.

## 18. Implementation roadmap and qualification gates

1. Establish project foundation: Go module, architecture contracts, configuration validation, minimal HTTP server and templ, testing baseline.
2. Build one end-to-end vertical slice: one sample page, route registry, SSG/SSR/hybrid, build-time assets, native HTML and adaptive delivery. Qualify on weak hardware early.
3. Add content pipeline: Goldmark, metadata, locale catalogs, search, scheduled visibility, dialect fixtures and advanced processors incrementally.
4. Add centralized security/privacy, bounded cache layers, publication transitions and edge policy verification.
5. Add production deployment, observability, safe /status snapshot contract and release/rollback verification.
6. Develop POTATOTEST++ alongside each milestone; enforce representative regression budgets and verify the four deployment modes.
7. Implement real portfolio design/content/features in separate application decisions, launch incrementally when safe, and expand engine capabilities from demonstrated requirements.

Open implementation details: actual package/API signatures, exact dialect feature matrix and dependency versions, locale list, rendering/asset manifests, negotiation weights and confidence thresholds, cache size and edge keys, SQLite driver if used, publication schema/state precedence, CI and zero-downtime mechanism, public metric disclosure, and benchmark workload/hardware fixtures. These are implementation/qualification questions, not permission to discard accepted requirements.

No functionality, benchmark, security audit, or accessibility conformance has been implemented or verified by this plan. The architecture is the direction; evidence and tests determine readiness.
