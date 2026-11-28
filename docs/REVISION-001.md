# Revision 1 — Foundation consolidation (2026-11-26)

Scope: feature freeze after milestones 0–15. Reviewed architecture, configuration, content compiler and publishing, delivery/privacy middleware, templates, API composition, generation and release paths, client and server qualification. This is a focused review, not a line-by-line audit of every module or a production readiness certificate.

## Findings and changes

- Ambiguous duplicate JSON keys (including case-folded aliases of struct fields) were accepted by the standard JSON decoder. Introduced bounded strictjson decoding for operator config and article metadata. Reject unknown fields, trailing values, invalid UTF-8, duplicate folded keys and excessive nesting. Config reads capped at 64 KiB, including file-backed loads. Packages and rich-component JSON remain trusted build inputs and retain their existing decoder contracts.
- Centralized package path/digest pair validation and apply it to both config decode and direct service construction; invalid direct config no longer silently selects embedded content.
- Preserve validated explicit presentation preference on native blog/search form submission and preserve query on search presentation switches. Reject malformed query encoding, invalid UTF-8 and duplicate q values. General navigation still does not propagate explicit preferences.
- Normalize already-prefixed internal Markdown links in nonstandard modes; ordinary links stay in the current mode and explicit strict links cannot be weakened. External links remain explicit user navigation.
- Independent package generation checks math-tool fingerprint before/after compilation, and resolves source-root and destination-parent symlinks before containment checks. Trusted operator filesystem; concurrent manual edits and symlink races remain out of scope.
- Generation rejects unexpected or nonregular entries in generated directory rather than embedding stale files through broad globs. Known legacy home.html is preserved (not embedded). Do not delete unfamiliar files automatically. Direct go build without generator is not a release validation path.
- PackageContract is now article-v3 (bundle v6). Regenerate packages for revised binary; retain matching old binaries and packages together for rollback. Stylesheet fingerprints still checked. Milestone 15 had already changed article-v1 to article-v2.
- Client runner now exercises actual search form and presentation switch while retaining q/view. Completed previous Lynx check by supplying extracted local LYNX_LSS. No new third-party dependencies, no migration, no deployed changes.

## Architecture disposition

| Area | Current implementation | Remaining decision or work |
| --- | --- | --- |
| Engine boundaries | Modular monolith, narrow page catalog, API registry | General app registry and lifecycle extension contracts; extract only proven reuse |
| Build | Deterministic two-stage generation, artifact validation, gzip/br | Full dependency graph, per-entry reuse, bounded parallelism; measure before optimizing |
| Content | Markdown profiles, rich components, gated publication, package startup | Broad compatibility, live activation, protected hosted previews, independent locale states |
| Delivery | Three profiles, three privacy namespaces, localized routes | End-to-end preferences, actual proxy/TLS/cache policy qualification |
| API/SEO | Opt-in read-only API and publication-aware discovery | Public contract validation, richer SEO, authenticated mutations only when needed |
| Client | Native journeys, two terminal browsers, Chromium reflow and automated checks | Screen reader/manual accessibility, physical constrained hardware, network loss |
| Server | Bounded request/socket limits, local release and cgroup tests | Larger corpus, workload, resource floor, backup/restore and deployment drills |
| Reference application | Development fixtures only | Actual portfolio design/content, launch and distribution |

Prioritize: (1) establish large-corpus baseline before optimization or new abstractions, (2) close production deployment and privacy/security release gates before public launch, (3) implement real portfolio requirements, rather than indefinitely expanding speculative framework features. Optional live activation, databases, streaming, new languages and broad dialect support should be driven by demonstrated requirements. Original architecture remains unchanged; decisions to remove requirements need user approval.

## Qualification

Go build/check, race, module verification and new regression tests pass. Forced content digest unchanged (4331eb1e8639bf33a5348643f370f597f69b5a3696f027402c9acce1866ccb3f), 35 artifacts reused. Go vulnerability scan reports no findings, not exhaustive. Security smoke 38 rejection checks and 128 socket capacity recovery passed; RSS 22172 KiB after saturation. POTATOTEST++ Python unit suite 3/3 passed.

Client report .build/client-revision-001/report.json: 21/21, no skips. Chromium 159.0.8154.6, Lynx 2.9.3, w3m 0.5.6. All ten axe scans no detected violations; four contrast results incomplete and require manual review. Slow network emulation 128 kbps/1000 ms configured latency, 2252 ms load. No physical low-end browser, full screen reader or WCAG conformance claim. Earlier milestone-15 report .build/client-qualification-006/report.json also 21/21 no skips; prior incomplete assistant report corrected.

Fresh cgroup server baseline: four passing trials, 61223 successful load requests, no load errors, all test containers stopped. See PROGRESS.md and .build/potatotest/revision-001/report.json for exact release identity and metrics. Existing small workload only; not large-corpus qualification.


## Final consolidation sweep

- Enforce nonempty public-capable Markdown at compiler boundary as well as CLI transitions; regression covers manually edited published metadata.
- Release regression verifies every compiled article variant (including scheduled translations), every static page representation and both CSS resources: identity equals decompressed Gzip and Brotli, and CSS identity equals fingerprinted source. 65 representation groups passed (54 article, nine page, two CSS). Embedded bundle also passes package structural validation. This is build/test-only, not arbitrary external package payload auditing.
- CLI help includes OpenAPI export; Makefile exposes pinned client-tools install target. README corrected outdated localization, privacy, compression, content, toolchain and qualification claims. Deployment/publishing documentation reconciled.
- make build/check, race, module verification, gofmt, six-entry external package generation/verification, OpenAPI export byte equality and make release passed. Independent OpenAPI schema validator not available locally; no claim of independent validation. Native browser-tested binary and cgroup-qualified release both individually byte-identical to prior revision-001 artifacts; release manifest ID unchanged. Thus the existing 21/21 client and 4/4 constrained server results apply to these same bytes; no redundant benchmark or browser run. New client-tools install target not run (existing locked tools retained).
- Feature freeze remains. No Git initialization, production changes, dependency changes, requirement removals or large-corpus experiments. Future milestones remain explicitly pending.
