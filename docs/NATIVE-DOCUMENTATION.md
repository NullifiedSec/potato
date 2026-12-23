# Native documentation (milestone 48)

Potato renders its own documentation with no additional runtime dependency,
client framework, mandatory JavaScript or separate documentation service.

## Authoring contract

The root documentation/navigation.json declares ordered sections, titles
and unique lowercase page IDs; each ID resolves to a sibling ID.md.
Only the explicitly listed files are compiled. Source files outside the
allowlist, including engineering reports in docs/, are not published.
The manifest is strictly decoded and validated. The current limits are
16 sections, 64 pages, 64 KiB per page, 512 KiB total page source, and
8 MiB serialized output. The root and source files are trusted repository
inputs. All listed pages are public documentation, not draft storage.

The rich Markdown compiler supplies code highlighting, tables, native
components, diagrams and math with existing terminal alternatives.
Use explicit sibling links such as [Quickstart](quickstart) or local
anchors; invalid page targets, absolute paths, URL autolinks, images and
blog wikilinks are rejected. Fragment targets are not verified. Existing
bibliography behavior is retained. HTML remains escaped or omitted by the
existing compiler. No arbitrary executable MDX or remote resource loader.

Generation has one documentation graph node keyed by tool, math and
allowlisted source fingerprints. It rechecks input fingerprints before
publishing generated/documentation.json atomically. The development watcher
and doctor include documentation sources. The generated artifact contains
validated ordered navigation, nine precompressed representations per page
and the existing content search index in a separate embedded package.
No changes to the blog package format, stylesheets or publication policy.

## Delivery

GET/HEAD /docs, /docs/search and the literal allowlisted /docs/ID routes
are available in all three privacy namespaces when the injected application
definition sets Documentation. Literal page registrations avoid conflicts
with the existing locale wildcard routes. /docs is a reserved application
namespace. The default reference definition opts in; other definitions do
not inherit these routes. The engine reuses its existing request
policy, compression negotiation and templ document shell. Each guide has
a current-page indication, ordered navigation, previous/next links and
explicit privacy switches. Search uses the existing normalized AND index
and title ranking, bounded query size and term count, with an HTML form.
No blog/API index pollution. No-store and noindex are applied to all
documentation responses. The documentation bundle belongs to the
executable, not the reloadable article generation; no per-request Markdown
compilation or source filesystem access.

Eight English guides cover introduction, quickstart, rendering and
privacy, publication, resources, live rich-component examples, API/Scalar
and qualification. Scalar remains the existing separately enabled local
API explorer, not an automatically exposed documentation route.

This initial layout reuses the current engine CSS, intentionally keeping
historically compatible stylesheet fingerprints. It is a simple native
single-column portal, not a complete design system workshop. Multi-version
selection, localized guides, a full templ component property catalog,
interactive property controls, image support, full link/fragment checking,
public crawler discovery and independent documentation enablement remain
future work. The embedded bundle is loaded even in survival mode;
resource impact should be requalified for larger catalogs.

## Verification

Compiler tests cover invalid catalogs, broken sibling links, external
autolinks, images/wikilinks, ignored files and independent indexing.
HTTP tests cover 8 x 3 x 3 guide variants with identity, gzip/Brotli
equivalence, HEAD and security headers; search success, empty results,
malformed/oversized queries, unknown paths, method rejection and
component terminal fallbacks. Race tests, vet, module integrity, forced
regeneration determinism, 38 origin checks, socket recovery, 188 generic
ingress checks and 60 independent API checks passed. Existing 29 route
contracts unchanged; 10 documentation contracts added. Browser checks
passed with JS disabled on 1280x900 enhanced standard, 320x800 lightweight
private, and 320x800 strict terminal, including form submission, scoped
result links, no horizontal overflow or external requests. Desktop and
mobile captures inspected. No comprehensive accessibility or visual
regression audit.

A separate hard 0.25 CPU/64 MiB/zero-swap user scope passed 75 sequential
documentation requests, peak 23.39 MiB charged to the scope shared by the
server and Python client, no memory.max or OOM events, graceful exit.
This is a small smoke test, not a throughput or endurance certification.
Strict Brotli HTML body sizes: terminal 921–1067 B, lightweight 1021–1402 B,
enhanced 1063–1448 B; excludes CSS and headers. Embedded JSON 632078 bytes.
Evidence in .build/native-docs-001/. No new dependencies or deployment.
