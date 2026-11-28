# SEO and discovery

Development is deliberately not indexable. The optional server config field publicOrigin enables public discovery only when an operator sets it to a validated lowercase HTTPS DNS origin (no trailing slash, path, credentials, port, query, or fragment). For example: {"listen":"127.0.0.1:8080","publicOrigin":"https://example.test"}. The example domain is for local testing, not a deployment destination. Default configuration and deployment templates remain disabled. Do not enable discovery until actual public content and TLS are ready. Robots directives are advisory, not authorization or removal guarantees.

## Surfaces

- GET/HEAD /robots.txt: disabled default disallows all; enabled advertises the sitemap and allows crawling so noindex can be seen. Private/strict copies return 404.
- GET/HEAD /sitemap.xml: XML sitemap of canonical localized landings, blog lists and currently indexable articles. Maximum 10,000 URLs; returns 503 instead of silent truncation. No lastmod is invented. Future, expired, unlisted, draft, preview, and indexable=false articles excluded. No private or strict paths.
- GET/HEAD /{locale}/rss.xml and /{locale}/feed.xml: RSS 2.0 and Atom 1.0. Up to 50 dated, currently indexable entries per locale, newest publication first, stable ID tiebreak. Undated articles can be in the sitemap but not feeds. Titles/descriptions/URLs are XML-escaped; RSS descriptions are also escaped as HTML text. Atom entry timestamps use declared publication instants; feed updated uses latest known publication/expiry transition, generation time if no such transition exists. No separate revision/modified timestamp yet. Feeds are summaries/links, not full content. Blog listing advertises them via HTTP Link headers. Identity encoding only; rejects requests excluding identity.
- Canonical and hreflang HTTP Link headers on eligible standard pages. These use the configured origin, never Host or forwarding headers. Article alternate languages include only currently visible, indexable translations. Home and blog list alternates correspond to configured locales. Localized landings, rather than the negotiating root fixture, are canonical targets. Presentation query variants use clean canonical paths. Private/strict, search, demo, status, unlisted and noindex pages are noindex and do not advertise canonical/alternate links. Errors strip discovery links.
- Optional single-line description (max 1024 UTF-8 bytes) in locale metadata. Eligible standard articles with descriptions have precompiled meta description, Open Graph title/type/description. Graphical profiles also contain inert BlogPosting JSON-LD with headline, description, language, author when provided and publication date when declared. JSON is serialized with HTML-sensitive characters escaped. Terminal, private and strict profiles have no JSON-LD script; private/strict also omit OG metadata. The default noindex applies regardless of precompiled article metadata. No executable JS, remote requests, or CSP relaxation. Full Open Graph URL/image set and social preview images, structured data URL/identifier and richer schema fields remain pending.

All discovery documents and HTML remain no-store. The same publication predicate and one request-time snapshot govern article visibility, sitemap, feed and language alternates. Static article HTML stays precompressed: time-dependent and origin-dependent links are HTTP headers instead of rewriting body bytes. Google documents canonical and hreflang HTTP Link headers; other crawlers may differ. References: https://developers.google.com/search/docs/crawling-indexing/consolidate-duplicate-urls and https://developers.google.com/search/docs/specialty/international/localized-versions; Atom RFC 4287 at https://www.rfc-editor.org/rfc/rfc4287.

Remaining: HTML feed autodiscovery/alternate metadata where useful, full Open Graph/social images, modified timestamps, sitemap partitioning and larger corpus qualification, structured data validation in real crawler tooling, actual TLS/proxy/public hosting, Search Console submission, and public search indexing. No indexing or ranking is guaranteed. Actual portfolio content is still deferred.

## Transition-aware sitemap cache (milestone 43)

For configured public origin only, the sitemap has one generation-local
immutable XML snapshot, at most 256 KiB retained. Sorted publication and
expiration instants of searchable-capable entries determine the interval
using the same request clock as visibility. Exact start/end boundaries
and backwards clock movements choose the correct interval. Errors and
oversized bodies are not retained. The mutex coalesces concurrent misses;
there is no background timer or persisted cache. A new content generation
gets a fresh cache. Cookie, Authorization and Proxy-Authorization requests
bypass it; private/strict requests are rejected before access. HTTP
Cache-Control remains no-store. The interval index and temporary XML
allocations are additional memory, not included in the 256 KiB body cap.
Other routes and feeds are unchanged. Actual production ingress must
preserve the required credential policy before normalization.

Synthetic 1002-entry microbenchmark (3 x 250 ms): uncached construction
464647–477805 ns/op, 280888 B/op and 1039 allocs/op; warm snapshot
7.374–7.423 ns/op, zero allocation. This measures only the snapshot
lookup/construction, not HTTP delivery, networking or throughput.
