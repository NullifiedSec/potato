# Publishing and independent content packages

Run from the repository root after make math-tools and make generate. Commands use go run ./cmd/site content; optionally build the developer command locally with go build -o .build/site-tool ./cmd/site.

## Article workflow

    go run ./cmd/site content new engineering-for-potatoes en "Engineering for potatoes" NullifiedSec
    go run ./cmd/site content translate engineering-for-potatoes bn "আলুর জন্য প্রকৌশল"
    go run ./cmd/site content list
    go run ./cmd/site content preview engineering-for-potatoes en
    go run ./cmd/site content validate
    go run ./cmd/site content schedule engineering-for-potatoes 2026-12-01T12:00:00+06:00
    go run ./cmd/site content publish engineering-for-potatoes 2026-12-01T12:00:00+06:00
    go run ./cmd/site content unlist engineering-for-potatoes 2026-12-01T12:00:00+06:00
    go run ./cmd/site content draft engineering-for-potatoes
    go run ./cmd/site content archive engineering-for-potatoes

Edit the Markdown files after scaffolding. All new articles start as draft; the original translate command remains restricted to draft/preview articles. Use translate-draft to add a held translation to an existing article, including a published one (see below). Publish/schedule/unlist require an explicit RFC3339 start and optionally an expiry argument. A future start gates even a published entry; schedule may also have a past start. Existing locale windows still narrow the new global window. Draft/archive clear global dates but retain per-locale windows. Commands edit source metadata, not a running service. All non-held locales must have nonempty, buildable source before public-capable transitions. The normal validation command compiles public-capable entries only; use preview to validate an individual draft.

Creation refuses existing directories/files, validates slugs/locales, uses exclusive file creation, and defaults new sources to private owner permissions. Metadata changes validate a temporary candidate before atomic replacement, preserve existing metadata permissions, and use a cooperative exclusive lock beside the source root. Avoid concurrent manual editor changes, compiler invocations and CLI edits. Crash-stale lock and metadata temp files require operator inspection/recovery; do not remove a live lock. The root may be selected with --root DIR before the subcommand for testing or alternate content trees.

## Local preview

Preview compiles just one selected article/locale, validates its graphical rendering and emits terminal-profile HTML into a unique owner-only 0600 file under .build/previews (directory 0700). It is not a public HTTP route, does not alter publication metadata, and is not packaged into the server. Open the printed local file in a browser. Images and math use text alternatives, navigation is not a working local site. The local filesystem retains the file until its owner removes it; do not place confidential previews in shared directories, public repositories or a served document root. A separate authenticated loopback TLS preview is now available (see below); public hosting and graphical preview fidelity remain pending.

## Independent packages

    mkdir -p .build/content-packages
    go run ./cmd/site content package .build/content-packages/release-001.json
    go run ./cmd/site content verify .build/content-packages/release-001.json EXPECTED_SHA256

Package generation compiles source into a deterministic JSON envelope with versioned article compatibility contract, exact current stylesheet fingerprints, and bundle including all precompressed representations, search index and media. The output is exclusively published via a hard link from a completed, owner-only temporary file; existing output cannot be overwritten. Keep package output outside the source tree. Retain the printed SHA-256 separately in trusted configuration. Size cap 16 MiB; up to 10,000 entries, nine variants per entry, valid locales/slugs, no duplicate URLs, private states rejected, publication windows checked, content-addressed media identities and index postings validated. The loader does not sanitize arbitrary HTML or prove compressed payloads equivalent: a package is trusted compiler output, not a user upload. Digest pinning provides integrity, not signature/authorship verification. Bump PackageContract when article rendering contracts change incompatibly; stylesheet fingerprint mismatches already reject.

To select an external package, supply an absolute contentPackage path and its lowercase contentSHA256 in the server JSON config. Example shape (replace placeholders):
    {"listen":"127.0.0.1:8080","contentPackage":"/absolute/path/release-001.json","contentSHA256":"<64 lowercase hex characters>"}

A configured external package replaces the embedded article bundle; all article, search, listing, feed, sitemap and media routes share it. Validate before opening the listener; incorrect hash, incompatible contract, malformed package or missing file fail startup without fallback. Keep prior verified package/config. Activate by starting the same executable with the selected config; rollback by starting it with the previous config, or deliberately removing both package settings to use embedded content. Test candidate on an isolated port before an operator-controlled restart. Legacy JSON packages still require restart. Packed content supports opt-in live activation as described below. No automatic deployment, signature or history database is implemented. Confidential embargoed content must not enter any deployed package before release; ordinary scheduled content is time-gated at request time but still extractable by artifact owners. The current production configuration remains unchanged.

Current compatibility contract: article-v3 (bundle v6). Regenerate older packages for this binary, retaining matching older binaries/packages for rollback. Package compilation now brackets the math-tool fingerprint and resolves output-directory symlinks before checking source-tree containment.

Public-capable source must be nonempty even when status is changed manually rather than through the CLI.

For large corpora, the opt-in POTPACK1 format and resumable build worker are documented in [file-backed content](PACKED-CONTENT.md). Legacy JSON package contract and cap remain unchanged.

## Live activation (Linux packed content)

Set "liveReload": true alongside "packedContent": true and the absolute package path and SHA-256 in an explicitly supplied server configuration file. Manual survival mode and Scalar are incompatible with live reload. It is disabled by default. This is content-only activation; executable updates and all other settings still require restart. No HTTP mutation endpoint, credentials, or remote control listener is added.

Operator workflow (not automatically executed):
1. Build and verify the new immutable POTPACK1 file away from the running server. Keep the previous verified artifact and config. Stage the candidate under a new path with permissions readable by the server but not writable by it.
2. Prepare a complete config with only contentPackage and contentSHA256 changed. Atomically replace the config file via rename within its directory. If running in a container, mount the configuration directory rather than a single file to observe replacement. Protect the config and packages with OS permissions; the SHA pin is trusted operator input, not a signature.
3. Send SIGHUP to the known server process (for example kill -HUP PID). Inspect operator logs for "content generation activated" and the expected digest. A rejection logs "content reload rejected" and preserves the active generation. Repeated signals may coalesce; one activation runs at a time.
4. Check readiness and representative content, media, search, API, feeds and sitemap. To roll back, atomically restore the prior config and send SIGHUP again. No previous artifact is deleted or rewritten.
5. If rejected, restore the known-good on-disk config before a restart; a reload rejection does not undo the external config edit. Startup always validates the config on disk, never silently falls back.

The server verifies the entire candidate digest, format, contract, CSS fingerprints, metadata, ranges and media before publication. At least 128 MiB sampled available memory headroom is required for a changed generation; unknown headroom refuses. This is an advisory guard for simultaneous metadata/decoder allocations and does not guarantee survival under sudden pressure. The existing service remains available during verification. New requests acquire the current snapshot after admission; requests already admitted to the old generation can finish against it, including after removal of that content. This is not immediate revocation of bytes already sent or pinned in flight; urgent security revocation may require stopping traffic or the process.

Admission and metrics stay global. Swap under the generation lock; every request uses a single immutable generation including article, media, list, search, API and discovery closures. The old cache is closed at swap and the new cache starts empty, then adapts at the next resource sample. Prior descriptor closes after the final lease returns. At most one replacement can be verified at a time and a subsequent reload is rejected while an old generation drains. Logical retirement does not guarantee immediate GC/RSS release. No durable activation transaction, automatic rollback, continuous file watcher, cancellation during package validation, zero-downtime executable upgrade, or protected previews are implemented. Retrying an unchanged path/digest is a no-op; do not modify active inodes in place.

See [file-backed content qualification](PACKED-CONTENT.md) for measured local reload evidence.

For interruptible builds, use --unit locale with pack or the optional Linux foreground pack-supervisor. See [translation checkpoints and foreground supervisor](PACKED-CONTENT.md#milestone-21-translation-checkpoints-and-foreground-supervisor).

## Translation publication holds (milestone 40)

An optional locale-level status of "draft" or "preview" excludes that
translation from public compilation, indexes and packed locale jobs,
regardless of the global article state. Omission inherits the global
status. Public-capable locale overrides are rejected; global publication
and effective locale windows remain authoritative.

    go run ./cmd/site content translate-draft ID bn "বাংলা শিরোনাম"
    go run ./cmd/site content locale-release ID bn
    go run ./cmd/site content locale-draft ID bn

The release command validates nonempty buildable source before removing
the hold. Existing metadata and translate behavior remain compatible.
Fingerprinting skips held locale source paths, or the whole body tree
when every locale is held. Shared media and other files may still
participate in fingerprints of articles with public translations.
Do not put confidential material in shared assets referenced by a public
translation. Holds affect future builds, not already deployed packages,
old artifacts, or in-flight requests. To withdraw existing publication,
activate a newly verified package or release and handle old copies
according to the existing revocation procedures.

## Authenticated development preview (milestone 41)

    go run ./cmd/site content serve-preview ID bn 127.0.0.1:0 PASSWORD_FILE CERT_FILE KEY_FILE

This is a foreground, separate developer process, not a public origin
route. Supply a trusted TLS certificate/key pair for the loopback
address and an owner-only regular password file containing a randomly
generated 32–256 printable non-space ASCII character password (optional
single trailing newline). The private key must also be owner-only.
Use a fresh high-entropy password, not a reused account credential.
The command prints the HTTPS address; port 0 chooses a free port.
The browser must verify the supplied certificate; do not bypass TLS
verification. HTTP Basic username is preview. Password is not supplied
in a URL or command-line value.

Only a single precompiled terminal document is served at GET/HEAD /.
Language/direction and preview notice are localized for en/bn/ar.
Graphical rendering is validated before binding but not served. No
site navigation, external resource loading, file-serving endpoints,
cookies, conditional caching, public package mutation or per-request
compilation. Headers include no-store, noindex/nofollow/noarchive,
no-referrer and restrictive CSP. Author-authored hyperlinks can still
be followed manually. A snapshot stays unchanged until restart.
SIGINT/SIGTERM initiates bounded graceful shutdown.

This is not a public hosted review system: numeric loopback only,
one shared high-entropy credential, no account management, brute-force
rate limiter, per-user authorization, automatic expiry, or audit trail.
Browser Basic credentials may remain cached until browser session end;
stop the server after review and rotate the credential. Never forward
this listener to public networks or put password/key files in public
source or assets. Trusted local source and certificate paths only.
External protected preview deployment needs its own threat model.

Verification: .build/publishing-002/integration.json records 33 live
checks across trusted/untrusted TLS, authentication, methods, paths,
headers, localized preview, held/released article/search/API/sitemap in
all privacy namespaces, listener cleanup and exact rehold package
equivalence. Article-mode and locale-mode held pack bytes matched.
Full race suite, vet, module verification, 38 live rejection checks
and socket saturation/recovery passed. Original 36 generated files,
route inventory, OpenAPI and server executable were unchanged.

## Publication planning and metadata revisions (milestone 42)

    go run ./cmd/site content plan 2026-12-01T12:00:00+06:00
    go run ./cmd/site content revision ID .build/revisions
    go run ./cmd/site content history ID .build/revisions

Plan reads metadata only, with an explicit RFC3339 instant normalized
to UTC; deterministic article/locale order, effective narrowed windows,
states held, pending, visible, unlisted, expired or global private state,
and the earliest future effective transition among public-capable
non-held translations. No wall-clock default, body validation, mutation,
background scheduler or automatic deployment. Actual package content may
differ from sources; run validate and verify-pack before activation.
Time gating does not protect confidential scheduled payloads from
artifact owners.

Revision explicitly saves canonical metadata in an owner-only directory
outside the source root, using cooperative edit lock, synced temporary
file and exclusive hard-link publication; filenames include article ID
and SHA-256. Identical states deduplicate. History verifies hashes,
canonical metadata and private regular files, listing distinct states
in filename order (not chronological). No article body/media snapshot,
automatic journal, signed provenance, timestamp history, automatic restore,
or power-loss directory-fsync guarantee. These are operator-controlled
metadata snapshots, not a replacement for Git or backups. Use a directory
under .build; protect metadata including private titles and schedules.
