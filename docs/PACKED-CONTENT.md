# File-backed content and survival mode

## Format and trust contract

POTPACK1 is a separate, opt-in file-backed storage format. It retains the current article-v3 / bundle v6 rendering contract and stylesheet fingerprints; legacy JSON packages remain accepted with their 16 MiB cap. Packed file cap 1 GiB, directory cap 8 MiB, 10,000 locale entries (directory may bind first). These are validation ceilings, not measured capacity promises.

Layout: eight-byte magic POTPACK1, little-endian uint64 directory byte length, JSON directory of metadata/index and ordered (offset,length) spans, raw concatenated precompiled identity/Gzip/Brotli representations and media. Offsets are relative to payload start. Canonical entry/variant/media order, positive contiguous ranges, exact coverage, package structure, valid locale/status/windows/index, stylesheet compatibility and media hashes validated. Full SHA-256 of the selected file is verified before readiness using bounded streaming reads; only directory is JSON-decoded. Immutable file descriptor retained until service closes. Request-time article/media publication and privacy gates precede span selection. HEAD does not read body. Delivery uses 8 KiB reads, cancellation between reads, no full payload copy or runtime compression for file-backed representations. Failed partial reads abort instead of retrying content.

Like JSON packages, packed artifacts are trusted compiler output, not arbitrary upload sanitization or signatures. Operator must use immutable read-only files, retain digest separately and never modify an active inode in place; an atomic replacement leaves the open descriptor pointing at the old file. Whole-file integrity is verified at startup, not every request. Local concurrent modification/power loss is not a supported trust boundary. Startup still scans all bytes and allocates directory/index; kernel page cache may be charged to the cgroup. SSR/search/list/API responses still use existing memory allocation/response behavior. Opt-in live activation and adaptive eviction are described below.

## Cooperative build worker

From the root on Linux (make math-tools and make generate first):
    mkdir -p .build/content-packages
    GOMAXPROCS=1 GOMEMLIMIT=32MiB go run ./cmd/site content pack .build/content-packages/site.pack .build/content-packages/checkpoints 1

The optional final integer is maximum NEW articles to compile per invocation (1..10000). Omit for all remaining work. A budget exhaustion returns successfully with a progress message and no final package; repeat the same command until the final Package/SHA-256/Entries message. By default compile and checkpoint one article (all locales) at a time. Optional --unit locale and bounded parallel batches are described below. A single large work unit can still exceed available memory. Checkpoints are private, keyed by article-source/metadata, tool and math fingerprints, with self-checksum and structural validation. Atomic exclusive creation, fsync file, Linux flock prevents concurrent workers; OS releases lock on exit. Valid checkpoints are reused after process restart; invalid ones fail closed, require operator inspection. The worker spools raw bytes on disk and emits a verified package exclusively, never overwrites a destination. Every resume re-walks source and previously completed checkpoints and rebuilds spool/directory; max-new limits compilation, not total wall time or bytes scanned. Interrupted process may leave its own temp files; inspect before removal. No directory fsync guarantee for sudden power loss. No remote AI agent or installed persistent daemon; the optional standalone foreground supervisor is described below. GOMEMLIMIT is a soft Go memory target, not a hard RSS limit; GOMAXPROCS=1 is an explicit CPU scheduling choice. Initial hard-memory qualification of the locale worker and supervisor is described below; no universal floor is certified.

    go run ./cmd/site content verify-pack .build/content-packages/site.pack EXPECTED_SHA256

Select using existing absolute contentPackage path and contentSHA256 plus packedContent:true. Example:
    {"listen":"127.0.0.1:8080","contentPackage":"/absolute/site.pack","contentSHA256":"<digest>","packedContent":true,"survivalMode":true}

## Server survival mode

Optional survivalMode:true (default false) caps accepted sockets at eight, application requests at one, two separate health/readiness probe handlers. Excess work receives 503 Retry-After: 1, no queue of application work, normal validation/privacy policies retained. Scalar disabled in this mode. File-backed data is streamed in small chunks. This is a manual startup configuration, not automatic pressure sensing, a process supervisor or a guarantee that health can reach the server when all eight sockets are occupied. No process can keep working after hard OOM or storage failure. Clients retry with backoff; no hidden retry or dropped authorization checks. Future adaptive pressure policies, reserved CPU and resource isolation need their own qualification.

## Verification

Old in-memory versus new packed delivery tested byte-for-byte (GET/HEAD, identity/Gzip/Brotli and unacceptable encoding; all nine article variants, three publication instants, media, discovery, search, API, privacy paths). Bad digest and truncated payload rejected. Survival unit test holds one foreground request, verifies busy response and retry hint, health lane and post-release recovery. Go build, tests, race, vet and module integrity passed. Reused two-article step checkpoint in actual CLI run. Synthetic comparisons use the same source trees as corpus-001; runtime workload from potatotest/corpus.py, new potatotest/packed.py adds explicit survival experiment (one serial client, then 100 requests from four workers, expected busy responses recorded separately). Build timings include reuse; not cold-build speed comparisons. Exact static release-like server binary, no deployment.

## Measured results

All figures from .build/potatotest/packed-001/builds.json and report.json. Same corpus sources as milestone 16. GOMAXPROCS=1, GOMEMLIMIT=32MiB for compiler; these are not hard cgroup compiler limits. Each package separately verified.

| Locale entries | Packed bytes | Wall seconds | Sampled peak compiler RSS MiB | New/reused articles |
| ---: | ---: | ---: | ---: | --- |
| 30 | 1070966 | 1.86 | 53.71 | 8/2 |
| 150 | 5359174 | 9.40 | 85.39 | 40/10 |
| 300 | 10722352 | 11.86 | 85.98 | 50/50 |
| 1002 | 35843831 | 60.97 | 85.15 | 234/100 |

Two-article step: 0.50 s, 54.88 MiB sampled RSS, no package. Next invocation reused both checkpoints. Warm replay determinism and edited-source invalidation additionally tested. Build times include reused checkpoints, so do not compare as cold-build speedup.

| Entries | CPU | Cap MiB | Readiness RSS MiB | Cgroup peak MiB | Paced p95 ms | Stress req/s | Gate |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 30 | 1.0 | 128 | 13.98 | 14.11 | 0.72 | 3057.08 | PASS |
| 30 | 0.25 | 64 | 10.81 | 13.58 | 0.71 | 1620.16 | PASS |
| 150 | 1.0 | 128 | 14.02 | 13.73 | 1.12 | 2966.16 | PASS |
| 150 | 0.25 | 64 | 14.02 | 13.80 | 0.86 | 1421.03 | PASS |
| 300 | 1.0 | 128 | 16.70 | 14.70 | 0.68 | 3041.73 | PASS |
| 300 | 0.25 | 64 | 16.90 | 14.29 | 0.71 | 1311.95 | PASS |
| 1002 | 1.0 | 128 | 20.97 | 22.30 | 0.72 | 3053.60 | Operational; RSS gate failed |
| 1002 | 0.25 | 64 | 21.03 | 22.64 | 0.91 | 1301.85 | Operational; RSS gate failed |

Normal workload: 90,827 successes, zero errors; six of eight trials passed all original corpus gates, both 1002-entry trials narrowly missed readiness RSS <20 MiB but remained operational. The 300-entry/64 MiB trial previously terminated; now passed.

| Survival CPU | Cap MiB | Serial successes | Burst 200 / 503 | Cgroup peak MiB | Result |
| ---: | ---: | ---: | --- | ---: | --- |
| 0.1 | 32 | 50 | 70 / 30 | 20.34 | PASS |
| 0.25 | 24 | 50 | 69 / 31 | 22.39 | PASS |
| 0.25 | 16 | 50 | incomplete | n/a | Process exited during burst |

Survival workload is intentionally distinct: one serial client at 10 req/s for five seconds, then 100 requests with four workers. The 16 MiB trial completed 50 serial requests but terminated (exit 137) during burst; OOM not conclusively identified, final cgroup counters unavailable. Readiness RSS is not total charged cgroup memory. All 11 containers removed, all five image binaries and packages verified after tests. Static server SHA-256 89e6a99d864c76719f697645331fc292b41fb40c7c2b6ef0a551a3c73bd4c07f. No hard-memory worker build qualification, live pressure switching, long article/media scaling, repeated trials or physical hardware certification.


## Turbo build mode

Set --workers before the pack subcommand: 1 (default sequential), 2..8 (explicit bounded parallelism), or 0 (automatic). Example:
    go run ./cmd/site content --workers 0 pack .build/content-packages/site.pack .build/content-packages/checkpoints

Automatic mode reassesses GOMAXPROCS, Linux MemAvailable, visible cgroup v2 memory.max minus memory.current up the ancestor tree, and Go's soft memory limit at batch boundaries. Unknown headroom selects one worker. Advisory estimate: reserve 256 MiB host headroom, budget 256 MiB per worker; when a finite Go memory limit is configured, reserve 64 MiB and budget 128 MiB per worker. Clamp to 1..8 and CPU budget. Explicit worker counts override auto selection. These are heuristics, not memory reservations or OOM guarantees; changing pressure cannot interrupt an in-flight batch. Container mounts or hidden limits may obscure resources.

Independent articles compile in bounded batches; at most one result per worker, no unbounded job queue. The coordinator appends results in canonical order. It waits for all started jobs before releasing the checkpoint lock. The max-new step budget conservatively caps batch size so parallel workers cannot overshoot it. Completed checkpoints remain reusable after errors. Serial and parallel builds emit identical bytes; format and runtime unchanged.

Cold build experiment (150 localized entries, 50 articles, fresh separate checkpoint directories, GOMAXPROCS=4, default Go heap policy; sequential trials on the same host, no cgroup CPU/RAM cap):
| Workers | Wall seconds | Sampled process peak RSS MiB |
| ---: | ---: | ---: |
| 1 | 11.31 | 119.26 |
| 2 | 6.71 | 168.04 |
| 4 | 5.22 | 349.18 |
| Auto (selected 4) | 5.22 | 352.55 |

All four packages verified and byte-identical to the previous 150-entry package (SHA-256 10b2ebda70564db8360b4f92b590c8b654318734c46d749558f4a619485839ee). Auto under GOMEMLIMIT=32MiB selected one worker, replayed all 50 checkpoints, and emitted identical bytes. This is a soft-limit selection test, not hard-memory qualification. Race tests include parallel rich Markdown with code highlighting, deterministic output and exact step budget. Go race tests, vet and module verification passed. Reports .build/potatotest/turbo-001/builds.json and logs. No runtime server scaling changes, eight-worker benchmark, live pressure-switch experiment, or production deployment.


## Adaptive runtime admission

Set "adaptiveMode": true in the server config to opt in. Mutually exclusive with manual survival mode; Scalar is not supported in either. Fixed defaults remain unchanged.

At startup and once per second a controller samples Linux MemAvailable and visible cgroup v2 memory.current/memory.max and cpu.max limits along the ancestor chain. CPU budget is additionally capped by GOMAXPROCS. Unknown resource signals select survival. Memory headroom determines the request budget (1/4/8/16/32/64 at thresholds 16/32/64/128/256 MiB); CPU further caps it to max(8,ceil(16*min(effective CPUs,4))). Socket budget is max(8,2*request budget). Hard ceilings remain 64 application requests and 128 sockets. A separate two-slot probe lane is available in adaptive/survival mode. Busy application work returns 503 with Retry-After. No resource probing on request paths, no unbounded application queue. Downshift at the next sample, upgrade after three consecutive matching samples. Existing leases drain normally; no forced cancellation. A blocked Accept may already hold a reserved lease. Unknown cgroup layout, non-Linux, hidden ancestor limits and instantaneous pressure spikes limit the accuracy of this heuristic. It is not OOM prevention, a memory reservation, or an automatic restart mechanism.

Live rootless Podman test with the same running process and 1,002-entry package; actual CPU and memory ceilings updated in a disposable container, no swap:
| Phase | CPUs | MiB cap | Requests/sockets | Successful requests | Errors | req/s |
| --- | ---: | ---: | --- | ---: | ---: | ---: |
| turbo | 4 | 512 | 64/128 | 15520 | 0 | 3092.46 |
| normal | 1 | 128 | 16/32 | 3146 | 0 | 628.18 |
| survival | 0.25 | 32 | 1/8 | 50 | 0 | 10.00 |
| recovered | 4 | 512 | 64/128 | 3100 | 0 | 616.96 |

Initial and recovered phases used 16 unpaced clients, normal used eight unpaced clients, survival used one paced client at 10 req/s. Each phase five seconds. All 21,816 requests succeeded; observed cumulative cgroup peak 24.93 MiB; no OOM events. Recovery of admission limits occurred 3.82s after restoring resources. Recovered throughput was substantially lower than initial throughput despite restored quota and no recorded throttling; cause not established, so full performance recovery is not qualified. Short local trial only; no broad production capacity claim. Report and operator logs: .build/potatotest/adaptive-001/transition.json and server.log. Container removed. Go test -race, vet and module verification passed. No deployment.


## Adaptive immutable hot cache

Optional packedCacheMiB: 1..64 requires adaptiveMode and packedContent. Default zero disables the cache. Only the selected immutable representation (article or media span, max 64 KiB) is eligible, after normal visibility, privacy and encoding checks. HEAD never populates it. Each cache is scoped to a verified package instance; no URL, header, identity, search query, rendered dynamic response or request-derived key is retained. Strict/private HTTP response policies are unchanged. Live activation binds a fresh cache to the replacement snapshot; the previous cache stops retaining bytes as soon as the swap commits.

One LRU ordered by access, at most 4096 entries including pending loads. Charge payload bytes plus 256 bytes per entry; reserve the charge before allocating a single-flight load. Concurrent readers of a span wait for one read, followers can cancel independently. Cache bypass returns to 8 KiB streaming. Errors are never retained. Downshift trims retained entries immediately; outstanding reads and response references drain. Logical byte charges are not an RSS cap or proof of exact allocator overhead. Eviction does not guarantee immediate GC or RSS release. No request-path hardware probes.

Use the existing admission sampler: when effective headroom is at least 64 MiB and CPU signal is valid, choose one eighth of (headroom + retained cache charge - 64 MiB), rounded down to MiB and capped by the configured ceiling. Otherwise zero. This is a conservative heuristic; cache budget changes independently of admission recovery hysteresis. Operator logs record bounded aggregate counts and budget transitions only, never span or request details. No dynamic result cache, filesystem cache, shared/edge cache or public cache telemetry added.

### Recovery investigation and cache qualification

Reproduced the earlier throughput collapse with the original binary and rootless published port: 2853 req/s initial, 188 req/s after recovery, zero HTTP errors. A direct-loopback host-network experiment with the exact original binary, private loopback bind and identical transition phases recovered to 4136 req/s from 4290 (96.4%). Strong evidence that the previous benchmark path contributed to the discrepancy; exact port-forwarder/scheduling mechanism remains unproven. No controller fix was needed for the successful direct run. First direct attempt failed because the new harness sent an unknown config field to the old binary; corrected to omit disabled optional settings. Failed experiment retained.

New cache-enabled binary, direct loopback, 8 MiB configured cache ceiling: 4343/4405/10 paced/4141 req/s across 4 CPU/512 MiB, 1 CPU/128 MiB, .25 CPU/32 MiB, and restored 4 CPU/512 MiB phases. 64550 successes, zero HTTP errors/OOM events. The two cached spans incurred 4408 charged bytes, 12509 hits and two misses before survival; logged zero budget/charge and two evictions on downshift, restored 8 MiB budget on recovery. Cumulative cgroup peak 35.04 MiB vs 22.44 MiB in direct baseline (peaks include preceding high-resource phases). Not evidence of memory overhead attributable solely to cache; end-to-end performance gain is small and unproven in repeated controlled same-binary tests. Keep opt-in.

Isolated 7 KiB file read microbenchmark, three runs: warm OS-file streaming 2082–2104 ns/op, 8240 B/op, two allocations; cache hits 21.75–22.78 ns/op, zero allocations. Around 96x faster at this narrow read operation, not at whole HTTP requests. Go tests/race/vet/mod verify passed; cached/uncached body equivalence across privacy/profile/encoding/publication windows, warm hits, bounded reservations, cancellation, failures and eviction tested. All trial containers removed, both direct image binary and package digests verified. Reports .build/potatotest/{recovery-002,direct-003,direct-005,cache-006}/. Static cache-enabled binary SHA-256 0f6b3e2069d9dbf09319f5d6fa0c86cf179db1ac4c7f361884030a694b5e3d0b. No deployment, no full browser regression rerun.

## Milestone 20: live atomic packed activation

Opt in with liveReload on Linux; see [operator workflow](PUBLISHING.md#live-activation-linux-packed-content). Package verification occurs off the request path, then one atomic generation switch binds article, media, API, search, list, discovery and cache to the same snapshot. Shared admission/metrics/readiness remain unchanged. Existing request leases keep old file descriptors alive; retirement closes the old cache immediately and the descriptor after drain. At most two live generations, no concurrent candidate verification. Below 128 MiB available headroom or unknown resource signal, reject changed packages. No mandatory reload behavior in default mode.

POTATOTEST++ live rootless scratch test, direct loopback, four CPUs/512 MiB, no swap, 8 MiB optional cache, same executable/PID: package A 1002 entries / 35,843,831 bytes, B 150 entries / 5,359,174 bytes. Six successful A/B activations (four under concurrent traffic), observed signal-to-log 0.087–0.184 s. Three rejected attempts: wrong digest, unrelated config change, and actual 64 MiB memory ceiling. Prior generation remained byte-identical on 12 routes after each rejection and after rollback. 10,982 concurrent HTTP responses across 12 routes matched exactly one of the pre-recorded status/body SHA-256/selected header snapshots; zero errors, no recorded OOM, same PID throughout, cumulative cgroup peak 24.49 MiB. One short synthetic test, not production SLA or a bound on candidate validation memory. Container removed and exact image executable and both staged package digests verified.

Unit/race coverage includes same-slug changed content, replaced fingerprinted media and HEAD, malformed digest-pinned file, canceled/disabled/low-memory reload, immutable runtime config, old cache retirement, held response across activation, descriptor retained until drain then closed, rejection while prior snapshot drains, rollback, and shutdown. Full Go race tests, vet, module integrity, 38 live security rejection checks, 128 socket cap and graceful shutdown passed. New harness potatotest/reload.py, evidence .build/potatotest/reload-001/{report.json,server.log,run.log}. Static binary SHA-256 3a708d12473aeeb828a110bad364d1629e8e0d08743b891acfda728165550b86. No full release/browser regression or production deployment performed.

## Milestone 21: translation checkpoints and foreground supervisor

The existing pack command defaults to article checkpoints. Add --unit locale before pack to compile a single public-capable translation per work unit; MAX_NEW_UNITS then counts new locales. Canonical article/locale order preserves exactly the same POTPACK1 bytes and rebased search postings. Private metadata is validated without reading private bodies. Up to 10,000 work descriptors; each checkpoint still uses the existing bounded JSON envelope (16 MiB payload cap). Keys include the executable, math-tool fingerprint, whole article source/metadata fingerprint and locale discriminator. Editing any source in an article conservatively invalidates all its locale checkpoints. This is not per-file minimal invalidation. New tool versions invalidate earlier checkpoint keys. Existing files are not removed. Checkpoint publication remains exclusive and file-synced; no power-loss directory-fsync guarantee. Math-tool fingerprint rechecked before new checkpoint publication.

Build and run from the project root (example paths, not a deployment):
    mkdir -p .build/supervised
    go build -trimpath -o .build/supervised/site-tool ./cmd/site
    go build -trimpath -o .build/supervised/supervisor ./cmd/pack-supervisor
    .build/supervised/supervisor -tool .build/supervised/site-tool -root content/blogs -output .build/supervised/site.pack -checkpoints .build/supervised/checkpoints

Linux-only standalone Go supervisor has no compiler/server dependencies. Default workers=0 (automatic), step=16 new translations, retries=3 (0..5). The foreground process serializes child invocations, holds an output-specific advisory lock, and each child holds the existing checkpoint lock. Use stable trusted inputs/tool and a private operator-controlled output parent; do not run manual workers concurrently against the same job. Normal worker errors fail immediately. A child SIGKILL (not assumed OOM) triggers bounded exponential backoff, one worker, one new locale per invocation, GOMAXPROCS=1 and GOMEMLIMIT=32MiB unless an explicit soft limit was already provided. This reduced mode lasts for the rest of the job. SIGINT/SIGTERM cancels the active child process group. If a killed worker has already published output, refuse to overwrite and require manual verification. Re-running after cancellation reuses valid checkpoints if output does not exist. Child killed externally may leave temporary files or descendants; inspect before cleanup. No installed service, permanent daemon, automatic source watcher, per-variant checkpoints or unlimited retry. Each child re-scans and re-spools prior work; step limits new compilation, not total elapsed work. Final validation and single-locale compression/media/math can still dominate peak memory. A whole-cgroup OOM or supervisor failure may interrupt the job; recovery requires restarting with the same inputs. Resource limits must be enforced externally.

### Hard-cap interruption qualification

POTATOTEST++ used isolated transient user systemd scopes; actual cgroup CPU quota 0.5, swap max zero, hard RAM ceilings below. Scope includes Python test harness, supervisor and children. GOMAXPROCS=1 and GOMEMLIMIT=32MiB (soft) set before test. Real 10-article, 30-localized-entry corpus; forcibly SIGKILL only the spawned compiler after three committed locale checkpoints. Both runs resumed in one-locale mode, completed 30 checkpoints, verified the result and matched the previous article-mode SHA-256 exactly.

| Hard cap | Wall seconds (including backoff) | Supervisor sampled peak RSS MiB | Worker sampled peak RSS MiB | Scope peak MiB | memory.max events | OOM events |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 128 MiB | 9.73 | 4.24 | 55.68 | 69.62 | 0 | 0 |
| 64 MiB | 9.96 | 6.24 | 55.55 | 64.00 | 131 | 0 |

The 64 MiB scope reached its hard cap and recorded 131 memory.max events but no OOM. This is a successful constrained trial, not a guarantee for larger/richer inputs or an OOM recovery experiment: SIGKILL was intentionally injected. Synthetic corpus has no media or math. Supervisor process sampled peak ~4.24–6.24 MiB. Both result SHA-256 44a1ed49b8ef16233136572e836d93b18d769a789467697946ee5d80ef53a940. Reports .build/potatotest/supervisor-001/{trial,trial-64}/report.json and worker.log; harness potatotest/supervisor.py. Full Go race tests, vet, module verification passed; locale replay equality, private exclusion, no-overwrite, nonretryable failure, exhausted retry budget and cancellation tests. No production changes.
