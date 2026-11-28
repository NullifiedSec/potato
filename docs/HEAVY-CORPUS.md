# Heavy-content packed qualification

Date: 2026-11-28 (Asia/Dhaka). Exploratory local POTATOTEST++ workload; not a production capacity or full profile certification.

## Reproduction and provenance

Run from the project root. Requires the installed Python 3 standard library, Go, Node/KaTeX as documented in RICH-MARKDOWN.md, a delegated user systemd manager with cgroup v2, and the isolated executables below. No installations, external network traffic, containers, production changes, or generation/release targets are required. The run directory must be new.

    mkdir .build/worker-heavy
    cp .build/dialects-001/server .build/worker-heavy/server
    systemd-run --user --scope -q -p MemoryMax=768M -p MemorySwapMax=0 -p CPUQuota=200% -- env GOPROXY=off GOSUMDB=off GOMAXPROCS=2 go build -mod=readonly -p 2 -trimpath -o .build/worker-heavy/site-tool ./cmd/site
    PYTHONDONTWRITEBYTECODE=1 python3 potatotest/heavy.py --counts 3 9 --seconds 4 --run run-001

The server is a byte-identical copy of the milestone 37–39 previously exercised server (.build/dialects-001/integration.json records 15 passing live checks). The compiler was separately built from the working tree using existing local Go caches, offline module resolution and no generation. No Git repository was present; no commit identity or atomic source snapshot is available. Other agents were active. Exact executable/package digests, not a Git revision, identify this run.

| Artifact | SHA-256 |
| --- | --- |
| Server (13,082,840 bytes) | 458a616b29f07eefbba46f76461d4d8012edddc236059a9e40d588e150eae103 |
| Compiler | f8bffc012a2f20117d723077c17113da7168a46145e0b0016ae4c586ca4c6847 |
| heavy.py | 62c99ac7cc6ad23c380eb73c22407fcaeb342d748212ca34b4825486c3e0dd77 |
| runner.py | 42b6180141bf43e4738440592ffafe7b2a22979b54a75dded22df68b4f7f1ecc |
| 9-entry package | 9746fddce40040f61e0606c3f5afed272e7cc022ce9c267f177f35063d2b3e53 |
| 27-entry package | e608e6e0178fc5fdc9f6c7ee9c40ce7802d18aa8485d7f55bc914d5370e7a067 |

Host: AMD Ryzen 5 5600G, 12 logical CPUs, Linux 7.3.5-arch1-1, Go 1.27.4-X:nodwarf5, Node 26.13.1, installed pinned KaTeX 0.19.1. Shared desktop, approximately 3.01 GiB MemAvailable and 78.9 GiB disk free at run start. Guard checks require 1.5 GiB available memory and 4 GiB free disk before each source article, throughout compilation at 250 ms intervals and between runtime phases. Independent scope limits protect against unbounded compiler/server memory. Compiler deadline 180 s, outer scope deadline 190 s. Host availability is not reserved and is not continuously sampled during HTTP load. Count limited to 12 articles, ascending unique sizes. No further scale-up attempted during concurrent work.

## Workload

Each article has English, Bengali and Arabic Markdown; published rich dialect; 24 sections, 120 paragraphs with distinct numbered observations, six ten-row data tables, six Go fences, nested TOC, inline and display math, Mermaid TD, DOT, PlantUML sequence and a typed callout. Two distinct deterministic chart-like PNGs per article (640x360 and 480x270), local assets only, shared by its translations. Each Markdown file is approximately 45–98 KiB. Text is deliberately templated and repetitive, not representative of natural-language entropy or human-written translation quality. Raster texture is synthetic, not photographic. Diagram support is the engine's bounded subsets, not upstream tools. This is a structural heavy-content fixture, not a corpus of real articles.

## Cold checkpoint compilation

One pack worker, GOMAXPROCS=1, verified 1 CPU / 768 MiB cgroup / zero swap. Separate empty checkpoint directories, package verification via content verify-pack and expected entry count. Time includes reading, rendering, compression, checkpointing, assembly and packer's internal validation, excludes source generation, CLI Go build and separate verify command. Linux getrusage RUSAGE_CHILDREN maximum single-child RSS is not the sum of compiler and Node subprocess RSS. Kernel cgroup memory.peak includes harness, processes and charged file pages.

| Articles / locale entries | Source bytes (all) | Markdown bytes | PNG bytes | Package bytes | Wall s | Max child RSS MiB | Scope peak MiB |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 3 / 9 | 2,913,646 | 637,482 | 2,274,526 | 10,832,031 | 8.829 | 135.89 | 178.86 |
| 9 / 27 | 8,742,219 | 1,914,147 | 6,823,158 | 32,499,119 | 26.860 | 142.80 | 228.91 |

Both exit 0, independent digest verification passed, every checkpoint reported reused=false, no cgroup memory.max events, OOM or OOM kills. The larger package is 30.99 MiB. The approximately 3x workload produced approximately 3x package bytes and time; two data points do not establish scaling beyond this range. Package amplification includes compiled representations, encodings, image data and indexes; no byte-level attribution measured. No warm-checkpoint timing or per-stage profiling.

## Runtime

Native server on a newly selected loopback port in a temporary user systemd scope, no container storage or service installation. Hard memory/CPU quotas and zero swap verified before and after each trial from cgroup files. Packed cache disabled, client outside server cgroup. A fresh server for each trial; full package digest verified at startup. First/middle/last articles in all locales, all three presentation profiles under strict privacy; 27 page/profile cases per trial, each with identity/Gzip byte-equivalence, table/code/end-of-article markers and diagram text. Terminal has no MathML/SVG/img or CSS/image references; graphical pages have MathML/SVG/img and two distinct strict PNG URLs, fetched and checked for PNG signature and MIME. Strict no-store and no Set-Cookie asserted. Three localized identifier searches verified. These are HTML/HTTP assertions, not visual, semantic MathML or complete diagram equivalence tests.

Load rotates nine route specifications: first/last article in each locale (strict lightweight, gzip) plus three localized search routes (identity). Every request opens a new TCP connection and reads the body within the existing runner's 2 MiB cap, checks expected status, marker and strict response headers. Timings include connect and body read, exclude post-read content assertions/decompression, not pure handler latency. Paced: 2 workers, 20 req/s for 4 seconds; stress: 4 workers, closed loop for 4 seconds. Percentiles nearest rank. No TLS, proxy, external network, assets under stress, browser rendering or keepalive. All checks and load run sequentially; host and filesystem caches are shared, not cold-start controlled.

| Entries | CPU / RAM MiB | Ready RSS MiB | End RSS MiB | Scope peak MiB | Paced success / p95 ms | Stress success / req/s | Stress p95 / p99 ms |
| ---: | --- | ---: | ---: | ---: | --- | --- | --- |
| 9 | 1 / 128 | 12.84 | 17.74 | 15.51 | 80 / 0.78 | 12,029 / 3,006.50 | 1.15 / 1.39 |
| 9 | 0.25 / 64 | 14.84 | 17.96 | 15.00 | 80 / 0.88 | 6,223 / 1,554.32 | 1.24 / 50.81 |
| 27 | 1 / 128 | 14.87 | 17.68 | 14.51 | 80 / 0.83 | 12,162 / 3,039.62 | 1.11 / 1.34 |
| 27 | 0.25 / 64 | 14.91 | 16.18 | 15.00 | 80 / 0.64 | 6,380 / 1,573.99 | 1.18 / 50.75 |

37,114 successful measured load requests; zero HTTP/assertion errors, no memory.max events or OOM/kill events; 108 page/profile cases (plus encoding and asset requests), 12 search checks outside load. Post-load readiness and enforced limits passed; all four server scopes exited 0. No test scopes remained listed after run. Absolute Potato recorded 40 throttled periods per trial during functional checks/load, compared with zero for 1 CPU after readiness; ~51 ms stress p99 is material despite low p95. Cgroup peak and process RSS account for memory differently, particularly shared pages charged elsewhere; peak is not process RSS. These short trials are not independent repeatability evidence or a production RPS estimate.

| Strict page profile | Identity HTML bytes (range) | Gzip HTML bytes (range) | Distinct PNGs per page |
| --- | ---: | ---: | ---: |
| Terminal | 58,738–113,083 | 3,292–4,048 | 0 |
| Lightweight | 72,022–126,367 | 4,499–5,257 | 2 |
| Enhanced | 72,145–126,490 | 4,559–5,317 | 2 |

These HTML-only sizes omit images, CSS, headers/TLS and are especially compressible due to repetitive prose. Source PNG byte counts are not delivered image byte counts. No claim about the 50 KB initial-transfer target, actual visual quality, Brotli, complete 3-privacy-mode matrix, responsiveness or accessibility. This exploratory harness does not implement the standard POTATOTEST++ paced SSR/hybrid gates, and its sample sizes/duration differ from the original runner. No general certification.

## Outcomes, failures and evidence

All requested bounded cases in run-001 completed (harness exit 0, 72.76 s elapsed for whole invocation). No failed benchmark case; 4 existing runner unit tests passed using Python -B. No engine regression suite was run and no engine code was modified. The initial Git inspection failed because no repository exists; no Git diff or clean-tree claim. No production changes, make generate/release or existing harness modifications. Temporary scope creation is the only runtime isolation mechanism; no persistent services installed. Standard Go toolchain caches outside the project may be populated by the isolated compiler build. All authored project writes are limited to potatotest/heavy.py, this document and .build/worker-heavy/.

Raw evidence: .build/worker-heavy/run-001/report.json, per-case source trees, checkpoints, content.pack, compile.log, compile-metrics.json, per-trial config.json/server.log/result.json and tool-build.log. Approximately 137 MiB of artifacts on disk after completion. Keep raw artifacts for comparison; no automatic deletion.

Further work: diverse natural-language corpus with varied formulas, code and realistic photos; more articles after resource headroom improves; measured delivered media/total page sizes; sustained and repeated mixed article/search/media workloads including Brotli and cache conditions; client/browser checks; controlled independent load generator; concurrency and memory-limit floor exploration. No extrapolation to thousands of heavy articles or arbitrary traffic.
