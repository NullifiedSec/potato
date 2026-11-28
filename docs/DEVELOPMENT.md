# Development workflow and incremental builds

## Build graph

The generator now uses ordered, independently verified nodes: one per article, the merged content bundle, one per SSG privacy/profile representation (with identity/gzip/Brotli outputs), one per fragment, and one per stylesheet. The content merge depends on every current article node. Article compilation uses the existing source and math fingerprints, including draft-like metadata without reading draft bodies. Each node is keyed by the exact generator executable and relevant input fingerprint; output digests detect missing or damaged artifacts. A changed article rebuilds that article and the merge, with search postings rebased in canonical article/locale order. The graph never discovers articles from old cache entries.

The generator executable hash conservatively invalidates all nodes when it changes; this is not fine-grained Go callback/import dependency discovery. Arbitrary external callback inputs are not tracked: keep build-time callbacks deterministic and limited to declared/code-embedded inputs. The embedded JSON bundle is still merged in memory, unlike the independent packed-content pipeline. Source/math fingerprints are checked before merged output and state publication, but this is not a multi-file atomic build transaction; do not run concurrent generators or release builds against changing inputs. A failed build does not stamp successful state. Private article intermediates are stored in .build/article-cache (0700 directory, 0600 files). Removed articles are not included in merged output; obsolete private intermediate files remain until explicitly retired by the operator. No automatic deletion or public cache endpoint.

## Local commands

    go run ./cmd/site graph
    go run ./cmd/site doctor
    go run ./cmd/site generate
    go run ./cmd/site generate --force
    go run ./cmd/server -routes

graph prints JSON node IDs, input keys, dependencies, outputs and reuse decisions without writing generation state. doctor reports project root, Go availability, application declaration, math tool fingerprint and content source fingerprint; it is a basic prerequisite check, not a complete environment or security audit. generate verifies/rebuilds the graph. --force ignores saved state.

## Development supervisor

    make dev
    python3 scripts/dev.py --port 8081 --interval 0.75

The Python 3 standard-library watcher is foreground and loopback-only. It hashes project source inputs under cmd, internal, content, math tools and module files; generated directories, generated templ Go and dependency trees are excluded (the loaded KaTeX file is explicitly included). Unlike the compiler, the local watcher scans source files including private drafts to detect edits; it does not publish or log their contents. It waits for a stable sample, runs pinned templ generation, graph generation and Go build serially, and only stops the old process after a successful candidate build and stable source check. It probes readiness after launch; if startup fails it attempts to restore the previous executable. A failed compile leaves the old server untouched. No new automatic build until source changes after a failure. SIGINT/SIGTERM cleans up the supervisor-owned processes. Candidate files are in a private temporary .build directory, removed on normal exit. Polling consumes local I/O; avoid concurrent generation, other dev instances against the same tree, or production use. No browser auto-refresh, hot module replacement, zero-downtime restart guarantee, custom production config, or installed daemon. A successful restart has a short availability gap; rollback may fail if the port becomes occupied.

## Qualification

Real project generation preserved all 36 pre-existing generated file digests. An unchanged warm build reused all 17 graph nodes (39 outputs including four private article intermediates; 35 generated files, plus the untouched legacy home.html). All five doctor checks passed. In a disposable project copy, editing engine-fixture/en.md invalidated only article:engine-fixture and content. Forced generation reproduced the same bytes. Unit tests compare graph output directly with the independent full compiler after initial build, warm reuse, article edit, damaged cache and article removal.

Live watcher test: generation 1 served original content; generation 2 deliberately introduced an actual Go syntax error and retained the original HTTP response; generation 3 restored code and served changed article; generation 4 restored the original article response byte-for-byte. Termination released its listener. Evidence .build/developer-001/ (integration.json, dev-live.log, graph/doctor JSON and test logs); the disposable copy and local qualification script are retained there, not in production code.

Full Go race suite, vet, module integrity, unchanged default route inventory/OpenAPI, 38 live security rejection checks and 128 accepted socket cap/recovery passed. No new Go dependencies, browser regression, throughput requalification, asset optimization or deployment.

## Repository qualification

The initial repository imports the existing engine as a coherent baseline,
not fabricated historical commits. Local qualification evidence, profiles,
previews, generated packs and installed tools stay under ignored paths.
The small checked-in embedded representations are required for clean builds.

The GitHub Actions workflow tests committed representations, regenerates
with stock Go 1.26.x and Node 26.x, requires byte-identical repeated generation
on that toolchain, and retests regenerated output. Historical development
used a custom Go 1.27 toolchain; gzip and PNG encoding differences can change
artifact bytes and media URLs between toolchains. Consequently CI does not
claim cross-toolchain byte identity or enforce freshness of committed content
by comparing it to regenerated bytes. Regenerate content when changing sources
and review the resulting diff. CI also runs bounded local origin and generic
hardened-ingress checks, not production deployment or Caddy/CDN certification.
Actions are pinned to commits; workflow has read-only repository permissions,
does not persist checkout credentials and does not publish artifacts.
