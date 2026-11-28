# Large-corpus and resource-floor qualification

The initial experiment uses generated Markdown only, not portfolio content. Run from the project root with an existing verified Linux server release and the pinned build dependencies installed. The runner creates a new output directory and its own rootless Podman images/containers; it never deploys or accesses a remote service.

## Workload

Ten, fifty, one hundred and 334 synthetic articles, each with English, Bengali and Arabic translations (30, 150, 300, 1002 locale entries). All use the existing extended Markdown compiler: a heading, prose, lists, table, repeated search tokens and unique identifiers. No photos, advanced math/diagrams, external assets, long articles or mixed publication states in this corpus. The existing fixture security/publication qualification is separate.

The actual developer CLI builds each package and verifies the resulting digest/structure. Time is wall clock from the CLI invocation through package write or failure, excluding source generation, developer executable build and separate verification. Compiler peak RSS is the highest sampled Linux VmHWM (50 ms polling; may miss a late peak), not a cgroup limit. Build process is not constrained to server budgets. The 16 MiB external-package limit is not raised. A rejected package does not enter runtime trials.

Runtime uses a scratch image containing the selected server executable, the generated package and explicit config with API enabled. Limits are checked against Linux cgroup v2 files: CPU quota, memory maximum and zero swap. Clients use loopback from outside the cgroup. Each accepted corpus has one trial with 1 CPU/128 MiB and 0.25 CPU/64 MiB; smallest corpus also explores 32, 24, 16 and 8 MiB at 0.25 CPU, and 0.1 CPU/24 MiB. These are one-off exploratory trials, not repeat qualification of a production workload. No TLS, CDN, keepalive or real browser. Host not isolated.

Each trial checks readiness, seven routes (early and late article lookups, common and rare search, API detail/search, SSR), no-store, missing article 404, then 5 s paced 40 req/s with four workers and 5 s unpaced with eight workers. Each request uses a fresh TCP connection and checks status/body marker. Client RTT includes response body; not pure handler latency. An operational result means no observed load errors or OOM and readiness after load. A passing gate additionally requires readiness process RSS <20 MiB, >=90% paced target, >=20 samples and p95 <10 ms on every paced route. This is deliberately stricter across routes than the original small-fixture SSR/hybrid latency gate. Even when RSS misses the target, load is attempted to diagnose runtime behavior rather than silently redefine the target. Cgroup peak includes file cache and other charged memory and may differ from process RSS. A failure before readiness is preserved, not counted as zero latency or zero memory. The lowest tested passing limit is not a physical lower bound.

The report stores build logs, exact package digest, image ID, cgroup counters, per-route latency, success/error counts, container state and cleanup status. Keep generated files under .build. Image tags are local; no image push. The initial run is .build/potatotest/corpus-001/report.json, with console log .build/potatotest/corpus-001.log. The initial harness SHA-256 is ebda8b62fda39c7da9bcf27e19b104d41963f217d39cedb18495d544a9908c4e; base runner SHA-256 def975aca0e455723dbe047453c2b558fae48605871a42ab551e095d87d9ac66. Initial release SHA-256 1124ec23ddbb1333ba4a31faeaac4630d5ca244e47d323140c78df255ed2d0bb.

## Initial build observations

At 300 entries, serialized package 13,797,998 bytes contains 5,743,530 decoded HTML bytes, 2,531,786 Gzip bytes and 1,882,684 Brotli bytes. Remaining 3,639,998 bytes are serialization/metadata overhead (including base64). Exact full-representation deduplication found no duplicates in this fixture. Search index serialized size 37,696 bytes, 988 terms, 7,000 postings. Thus removing only the index is not a solution to the storage problem. The 1002-entry build reached the package-size check and was rejected as designed; no artifact size beyond the limit was recorded. Do not treat an extrapolated package ceiling as a measured maximum.

## Initial runtime results

| Locale entries | CPU | Cap MiB | Readiness RSS MiB | Cgroup peak MiB | Paced p95 ms | Stress req/s | Result |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 30 | 1.0 | 128 | 18.61 | 19.84 | 0.93 | 3028.75 | PASS |
| 30 | 0.25 | 64 | 18.61 | 17.61 | 0.65 | 1657.61 | PASS |
| 30 | 0.25 | 32 | 18.61 | 17.78 | 0.78 | 1655.19 | PASS |
| 30 | 0.25 | 24 | 18.62 | 19.91 | 0.74 | 1655.81 | PASS |
| 30 | 0.25 | 16 | 18.69 | 16.00 | 0.99 | 1597.11 | PASS |
| 30 | 0.25 | 8 | n/a | n/a | n/a | n/a | Process exited |
| 30 | 0.1 | 24 | 18.64 | 18.17 | 0.78 | 645.83 | PASS |
| 150 | 1.0 | 128 | 36.81 | 45.02 | 0.90 | 2972.34 | Operational, RSS gate failed |
| 150 | 0.25 | 64 | 36.89 | 45.46 | 1.09 | 1441.15 | Operational, RSS gate failed |
| 300 | 1.0 | 128 | 64.52 | 79.29 | 0.84 | 3022.34 | Operational, RSS gate failed |
| 300 | 0.25 | 64 | 65.13 | n/a | 0.76 | 34.60 | Process exited |

90,749 successful load requests, 82,005 failed attempts; nine operational trials, six passed all gates. All errors came from the 300-entry/64 MiB stress phase after 173 stress successes (paced 200/200). The process exited 137; 8 MiB also exited 137 before readiness. Podman reported OOMKilled=false in both cases and final cgroup counters were unavailable; cannot conclusively identify OOM. The 16 MiB successful trial reached 16 MiB cgroup peak and four memory.max events; not a safe production recommendation. All eleven test containers removed. All three image binaries and package files verified by SHA-256 after the trials.

Future runs stop load at the first observed error (in-flight requests may still finish); existing standard runner defaults unchanged. The initial failed run retained its raw error count, not a count of separate server crashes. Optional fail-fast is unit-tested; revised corpus harness has not been rerun end-to-end. Image tags now incorporate binary digest and --binary is explicit. Reproduce with:

    python3 potatotest/corpus.py --binary .build/releases/ffb264d202e2d68faf06b97f69d7c981cb654ca5c92ebf946be06f7ac5e8a9d9/site --output .build/potatotest/NEW_CORPUS_RUN --seconds 5

Recommended next work: measure a bounded file-backed binary package (indexed offsets to precompressed immutable bytes), avoiding whole JSON/base64 decode at startup and keeping publication and privacy gates before byte access. Preserve format compatibility or explicitly version it, retain the 16 MiB limit for the old loader, and rerun identical corpus/profile comparisons. No production storage change in this milestone.
