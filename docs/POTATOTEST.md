# POTATOTEST++

![Official POTATOTEST++ Potato King mascot](../potatotest/mascot.svg)

Dedicated to Technoblade, the Potato King.

In the spirit of ingenuity, relentless optimization, and taking potatoes far more seriously than anyone reasonably should.

Technoblade never dies.

POTATOTEST++ is a resource-constrained and capability-removal testing toolkit. This first implementation qualifies a bounded HTTP workload against an actual local Linux cgroup v2 container. It does not certify arbitrary websites or all architecture requirements.

## Run

Python 3 standard library, rootless Podman with delegated CPU/memory cgroup v2 controllers, and an existing local image exposing port 8080 are required. No image pulls, remote traffic or deployment. The client runs outside the server cgroup. The runner uses an ephemeral loopback port, read-only container, dropped capabilities, non-privileged scratch image for this project, and a PID cap of 128. It stops its own test container after every trial.

    PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s potatotest -v
    python3 potatotest/runner.py --image LOCAL_IMAGE_ID --manifest potatotest/site.json --profile both --seconds 8 --repeat 2 --output .build/potatotest/NEW_RUN

Optional --binary-sha256 checks the bytes of /site copied out of the running container against a verified native release checksum. The runner resolves an existing image ID and never pulls an image. The output directory must not exist. JSON contains exact per-trial results, limits, counters, latency, resource sizes, failures and skipped qualifications; Markdown is a readable summary.

## Profiles and gates

| Profile | CPU bandwidth quota | Cgroup RAM | Swap |
| --- | --- | --- | --- |
| Server Potato | 1 CPU | 128 MiB | Disabled |
| Absolute Potato | 0.25 CPU | 64 MiB | Disabled |

Read the actual kernel cpu.max, memory.max and memory.swap.max before and after load. Failure to verify mandatory limits fails the trial. An optional cpuset file can be absent under rootless delegation; CPU bandwidth quota is independent of CPU affinity. Parent cgroups and shared host contention can impose additional constraints. The client is not pinned or resource-limited.

Each trial starts a fresh container, verifies readiness and optionally binary identity, then records RSS after readiness (not a long-idle measurement). It executes manifest route assertions and HTML resource checks, then runs two phases of equal configured duration:

- Paced: 4 workers, target 40 requests/sec, with staggered spacing; must sustain at least 90% of the offered rate, no HTTP/assertion errors, at least 20 samples each for SSR and hybrid, and route-specific p95 below 10 ms.
- Stress: 8 workers, unpaced closed-loop requests, zero errors required. No latency threshold under saturation; report the actual trade-off.
- Mixed routes: home SSG, SSR, hybrid, strict article, search. New TCP connection per request; no browser cache, TLS or proxy. Nearest-rank percentiles are measured from before connect through body read, excluding subsequent content assertions. This is client loopback RTT, not engine-only latency. Report measured duration and actual successful requests/sec.
- Rootless `-p 127.0.0.1::8080` publication adds a non-loopback hop through `rootlessport` and the container network namespace. With the default `tcp_tw_reuse=2` loopback-only policy, a 30 s closed-loop new-connection stress can exhaust that namespace's ephemeral ports and surface as client `ECONNRESET`. That path measures the port-forward helper as well as the origin. Direct loopback and `--network=host` keep TIME_WAIT reuse. See [launch gates](LAUNCH-GATES.md).
- RSS after readiness below 20 MiB, kernel memory peak at or below configured cap, no oom/oom_kill, post-load readiness. Cgroup peak includes file cache and other server cgroup charges; RSS is the process measure. CPU usage and throttle counters are deltas from before functional checks through load.
- Terminal markup: no script, CSS or image resources. Lightweight: fetch discovered CSS and images within strict namespace, no cookies and no-store. Compressed HTML budget 15,000 bytes and HTML+referenced resource bodies 50,000 bytes (fixture only). No headers or TLS overhead. This is an HTML/HTTP parser check, not a browser accessibility certification. Conditional CSS, strict ETag isolation, draft/scheduled routes, Bengali search, Gzip and HEAD assertions are included.

The manifest is a site adapter with route assertions and optional CSS conditional scenario; the core runner is not coupled to Go. The initial adapter assumes the engine's strict URL namespace. Future adapters can extend resource and journey checks. Response bodies and decompression are bounded to 2 MiB. Runner source and workload digests, exact image and binary identity should accompany results.

## Not yet qualified

Actual terminal browsers and Chromium no-JS/CSS/image, initial axe and network emulation now qualified as described below. Full storage auditing, manual accessibility, ancient client CPU/RAM budgets, packet loss, independent sustained and large-corpus workload, TLS/CDN, repeatable isolated host baseline, cross-engine adapters and finer-grained resource floor. No full certification or production throughput promise. Preserve failed trials and distinguish harness failures from engine failures.


## Client qualification

Install pinned development dependencies: PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm ci --prefix tools/client --ignore-scripts --no-audit --no-fund. Supply CHROMIUM_PATH for an existing compatible browser. Supply LYNX_PATH, W3M_PATH for actual terminal clients (optional, skipped if absent); locally extracted Lynx needs LYNX_CFG and LYNX_LSS pointing to its extracted configuration and stylesheet. Run make build, then node tools/client/qualify.mjs .build/NEW_CLIENT_RUN. The output directory must not exist. It starts a fresh loopback server, saves reports/screenshots, and stops its own process. No external page traffic is allowed by browser interception. Native no-JS search/details, CSS/image blocked, explicit search preference, 320px reflow, keyboard skip, RTL, ten axe light/dark scans and a CDP network emulation are checked. Actual terminal dump and raw source confirm terminal negotiation. See docs/REVISION-001.md for remaining qualification limitations.

## Large corpus and resource floors

See [corpus qualification](CORPUS-QUALIFICATION.md) for real synthetic builds, measured failures and exploratory cgroup limits. The original small-fixture qualification remains separate.

## TURBO POTATO: high-resource runtime qualification (2026-11-27)

Harness: potatotest/turbo.py and potatotest/loadgen. Uses rootless read-only scratch containers, direct localhost HTTP/1.1 keepalive (not TLS, port forwarding or a reverse proxy), exact same server binary and verified 1002-entry packed corpus, hard 1 GiB memory and zero swap, cgroup CPU quotas changed between cases. Ryzen 5 5600G, 6 cores/12 logical threads, shared desktop; client GOMAXPROCS=4 outside server cgroup. Two three-second measured runs per case, one-second warmup, four-second settling after quota changes. Mixed workload seven article/search/API/SSR routes; article workload cycles 1002 locale-specific strict lightweight article representations. Checks expected 200, marker, no-store and absence of nonempty Set-Cookie per response. Bounded response reads, fixed histogram 50us bins with overflow at about 1s, fail-fast on error. Percentiles approximate bucket upper edges below overflow. No full-body equivalence in loadgen; other qualification covers content integrity. Closed-loop clients, not independent arrival-rate traffic. Earlier Python harness used new TCP connections and is not directly comparable.

| Cache MiB | CPU quota | Clients | Workload | Mean req/s | Range req/s | p95 ms (range) |
| ---: | ---: | ---: | --- | ---: | --- | --- |
| 0 | 1 | 8 | mixed | 10674 | 10621–10727 | 1.15–1.15 |
| 0 | 2 | 8 | mixed | 20208 | 20190–20227 | 1.05–1.05 |
| 0 | 4 | 8 | mixed | 32807 | 32489–33125 | 0.60–0.60 |
| 0 | 8 | 8 | mixed | 34812 | 34210–35415 | 0.55–0.60 |
| 0 | 4 | 32 | mixed | 33874 | 33797–33950 | 2.50–2.50 |
| 0 | 8 | 32 | mixed | 40556 | 40432–40681 | 2.05–2.05 |
| 0 | 4 | 32 | articles | 73329 | 72797–73862 | 1.15–1.15 |
| 8 | 4 | 32 | mixed | 33730 | 33576–33883 | 2.50–2.55 |
| 8 | 4 | 32 | articles | 92737 | 92211–93263 | 0.85–0.85 |

18 measured runs, 2,236,719 successful requests, zero request errors and zero observed OOM events. Highest single mixed run 40,681 req/s (8 CPU, 32 clients, cache off); article-only 93,263 req/s (4 CPU, 32 clients, 8 MiB cache). Same binary, 4 CPU/32 clients: cache on/off mixed mean 33,730 vs 33,874 (no demonstrated gain); article mean 92,737 vs 73,329 (+26.5%), p95 0.85 vs 1.15 ms. Cache budget initialized to 8 MiB; exact hit count not collected by this harness. No claim of cache causality beyond this sequential two-run comparison; order, warm OS cache and shared-host noise remain. Cache still opt-in. Cumulative server cgroup peak 49.42 MiB off and 28.10 MiB on (different matrices, not a controlled memory comparison). At 8 CPU/32 mixed clients server used ~6.3 CPU equivalents, client ~2.0; no CPU quota throttling recorded in those runs. One-CPU runs saturated quota. Increased concurrency at 4 CPU brought little mixed throughput gain but increased p95; no evidence for raising existing admission ceilings. Exact higher-core bottleneck not isolated: host contention, scheduling, SMT, client and application costs can contribute. Separate load generator host, longer/open-loop workloads, per-route profiling and TLS/proxy qualification remain.

Server binary SHA-256 3a708d12473aeeb828a110bad364d1629e8e0d08743b891acfda728165550b86; package 5ace0b0642eb4851702926fa0cf3ab3368089b13f834cf01caecf6c638d591b2; client 1394f162c726ad7867d498754a92b97661726e2605193ffad7d0d4cb899bf545. Both container images' executable and package bytes verified, temporary containers removed. Report .build/potatotest/turbo-runtime-001/report.json and per-cache logs. All Go race tests, vet, module integrity and formatting checks passed. No production runtime changes or deployments. No additional filesystem cache implemented: packed artifacts already stream from disk and OS page cache; require measured need before duplicating data.
