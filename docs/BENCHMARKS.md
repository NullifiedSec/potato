# Reproducible benchmarks

This document records **verified** `go test -bench` measurements from one machine. It is a baseline for later comparisons, not a production capacity claim, SLA, or marketing summary.

Potato’s request path is `net/http` plus extra policy: privacy namespaces, presentation/encoding negotiation, admission control, security headers, observability, and (for packed content) an optional hot cache. Those features cost time and allocations. Plain `net/http.ServeMux` plus `templ` is faster on the same in-process fixtures. The tables below show that gap and the micro-costs of the individual packages.

## How to reproduce

From the repository root, with Go 1.26+:

```sh
go test -run='^$' -bench=. -benchmem -count=3 ./...
# shorter local pass, without repeating each benchmark:
make bench
go build -trimpath -o /tmp/potato-server ./cmd/server
stat -c '%s' /tmp/potato-server
```

The suite uses only the Go standard library and modules already required by this repository. There are no new third-party benchmark dependencies.

Each benchmark calls `b.ReportAllocs()` and `b.ResetTimer()` after setup. Results below are the **median of three runs**. Allocation counts were stable across those runs unless noted.

## Measurement environment (verified)

| Item | Value |
| --- | --- |
| Date (UTC) | 2026-12-23 |
| Go | `go1.26.12 linux/amd64` |
| OS | Linux 6.12.120+, x86_64, KVM guest |
| CPU | Intel Xeon Processor, 4 cores / 4 threads, 1 socket |
| GOMAXPROCS | 4 (default; `go env GOMAXPROCS` unset) |
| Memory | 16387336 kB MemTotal |
| Commit under test | `0bd4eea` on `cursor/reproducible-benchmarks-d5ab`, based on `bootstrap/framework` `e8a13cd` |

These are **in-process** `httptest.ResponseRecorder` measurements. They exclude TCP, TLS, kernel sockets, reverse proxies, and disk. They are useful for regression comparison on similar hardware. They are not live origin throughput.

The numbers below were remeasured after Phase 1 engine/site decoupling (`e8a13cd`). Earlier medians from `75e8690` are superseded.

## Binary size (verified)

| Command | Size |
| --- | --- |
| `go build -trimpath ./cmd/server` | 12,916,127 bytes |

`CGO_ENABLED=0 go build -trimpath -buildvcs=false ./cmd/server` produced 12,850,985 bytes on the same tree. CI uses that second form. Neither number is a stripped or UPX size.

## HTTP dispatch: Potato vs plain `net/http` + `templ`

Handlers were invoked with `httptest`, `Accept-Encoding: identity`, and a Chrome-like User-Agent. The stdlib baseline serves the same precompiled home HTML or the same `templ` SSR page through `http.ServeMux`. Potato’s handler is the real site stack: observability, privacy/admission policy, routing registry, negotiation, and representation selection.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkHTTPDispatch/stdlib-static-home` | 1214 | 2388 | 11 |
| `BenchmarkHTTPDispatch/potato-static-home` | 5089 | 4348 | 37 |
| `BenchmarkHTTPDispatch/potato-static-home-private` | 6195 | 5452 | 45 |
| `BenchmarkHTTPDispatch/potato-static-home-strict` | 6488 | 5452 | 45 |
| `BenchmarkHTTPDispatch/stdlib-healthz` | 821.7 | 1008 | 9 |
| `BenchmarkHTTPDispatch/potato-healthz` | 1932 | 1264 | 18 |
| `BenchmarkHTTPDispatch/stdlib-templ-ssr` | 9181 | 5654 | 111 |
| `BenchmarkHTTPDispatch/potato-templ-ssr` | 13273 | 7534 | 138 |
| `BenchmarkHTTPDispatchParallel/stdlib-static-home` | 836.9 | 2388 | 11 |
| `BenchmarkHTTPDispatchParallel/potato-static-home` | 2413 | 4276 | 37 |
| `BenchmarkSSG` (existing fixture) | 4448 | 4220 | 34 |
| `BenchmarkPotatoAdmissionReject` | 2256 | 2008 | 21 |

On this machine, plain stdlib static home was about **4.2× faster** than Potato’s full handler (1214 vs 5089 ns/op) and allocated fewer objects (11 vs 37 allocs/op). Stdlib `/healthz` was about **2.4× faster** (821.7 vs 1932 ns/op). Stdlib `templ` SSR was about **1.4× faster** than Potato SSR (9181 vs 13273 ns/op); most of that path is rendering, so the relative gap is smaller than for static HTML.

Private and strict home requests add namespace splitting, request cloning, and `noindex` headers. They measured ~6.2–6.5 µs/op versus ~5.1 µs/op for standard `/`.

What the extra Potato work buys on this path: cookie-free privacy namespaces, presentation negotiation, encoding selection, baseline security headers, `no-store` defaults, a 64-request admission gate, panic-safe observability, and canonical path rejection. Those are policy costs, not a faster HTML writer.

## Routing registry vs `http.ServeMux`

`internal/routing.Registry` validates contracts at construction and then delegates dispatch to `http.ServeMux`. The microbenchmarks register the same four GET routes on both.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkDispatch/stdlib/` | 643.1 | 1008 | 9 |
| `BenchmarkDispatch/registry/` | 657.6 | 1008 | 9 |
| `BenchmarkDispatch/stdlib/demo/ssr` | 712.2 | 1008 | 9 |
| `BenchmarkDispatch/registry/demo/ssr` | 713.4 | 1008 | 9 |
| `BenchmarkDispatch/stdlib/healthz` | 691.3 | 1008 | 9 |
| `BenchmarkDispatch/registry/healthz` | 706.0 | 1008 | 9 |
| `BenchmarkDispatch/stdlib/en/blog/engine-fixture` | 850.4 | 1024 | 10 |
| `BenchmarkDispatch/registry/en/blog/engine-fixture` | 824.0 | 1024 | 10 |
| `BenchmarkDispatchParallel/stdlib` | 373.2 | 1024 | 10 |
| `BenchmarkDispatchParallel/registry` | 383.0 | 1024 | 10 |

Registry dispatch is in the same range as raw `ServeMux` on these fixtures. The HTTP overhead versus stdlib in the previous section comes from Potato’s surrounding policy and representation logic, not from a second router.

## Delivery negotiation and encoding

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkNegotiate/unknown` | 249.7 | 80 | 2 |
| `BenchmarkNegotiate/lynx` | 357.8 | 112 | 3 |
| `BenchmarkNegotiate/chrome-no-hint` | 683.5 | 176 | 3 |
| `BenchmarkNegotiate/chrome-enhanced` | 718.6 | 176 | 3 |
| `BenchmarkNegotiate/save-data` | 434.3 | 104 | 3 |
| `BenchmarkNegotiate/explicit-view` | 638.9 | 472 | 5 |
| `BenchmarkNegotiateParallel` | 177.3 | 176 | 3 |
| `BenchmarkEncodingFor/missing` | 56.72 | 32 | 1 |
| `BenchmarkEncodingFor/gzip-identity` | 307.9 | 128 | 5 |
| `BenchmarkEncodingFor/prefer-gzip` | 224.0 | 64 | 3 |
| `BenchmarkEncodingFor/identity-only` | 183.6 | 64 | 3 |
| `BenchmarkEncodingFor/reject-all` | 227.5 | 80 | 3 |
| `BenchmarkSelectEncoding` | 393.3 | 144 | 4 |

`delivery.Negotiate` is hundreds of nanoseconds and a few allocations, dominated by User-Agent lowercasing and substring checks. Explicit `?view=` also parses the query. `SelectEncoding` is similar. This cost is part of Potato’s HTML/CSS responses; the stdlib baseline does not negotiate.

Chrome User-Agent cases varied more across the three runs (`chrome-enhanced` 654.5–729.8 ns/op). Treat those rows as noisier than the unknown-client case.

## Privacy namespace helpers

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkSplit/standard` | 71.07 | 0 | 0 |
| `BenchmarkSplit/private` | 41.95 | 0 | 0 |
| `BenchmarkSplit/strict` | 72.92 | 0 | 0 |
| `BenchmarkSplit/private-root` | 18.62 | 0 | 0 |
| `BenchmarkSplit/strict-slash` | 75.53 | 0 | 0 |
| `BenchmarkPath` | 32.32 | 32 | 1 |
| `BenchmarkContextMode` | 5.31 | 0 | 0 |
| `BenchmarkVariantKey` | 30.09 | 24 | 1 |
| `BenchmarkSplitParallel` | 17.22 | 0 | 0 |

`privacy.Split` is tens of nanoseconds and does not allocate. The private/strict HTTP gap versus standard `/` is therefore not explained by `Split` alone; cloning the request and rewriting the path dominate that difference.

## Hot cache

Payload: 7680-byte in-memory representation. Existing `BenchmarkRepresentation` still measures a 7 KiB file-backed read.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkRepresentation/stream` | 1812 | 8240 | 2 |
| `BenchmarkRepresentation/cache-hit` | 30.57 | 0 | 0 |
| `BenchmarkGetHit` | 33.22 | 0 | 0 |
| `BenchmarkGetHitParallel` | 96.88 | 0 | 0 |
| `BenchmarkGetMiss` | 1968 | 8768 | 8 |
| `BenchmarkGetBypass` | 17.04 | 0 | 0 |
| `BenchmarkGetSingleFlight` | 20180 | 10331 | 27 |

A warm hit is ~33 ns and zero allocations. A miss that copies 7680 bytes is ~2.0 µs, close to the uncached stream path. Single-flight here starts 16 goroutines on a cold key and waits for all of them; the ~20 µs figure is the whole contended batch, not one `Get`. Hits help packed-content reads after the first load. They do not remove HTTP policy cost.

Bypass (`budget=0`) returns `(nil, nil)` without filling the cache; callers then stream. That path measured 17 ns in this harness because it does not copy the payload.

## `strictjson.Decode` vs `encoding/json.Unmarshal`

`strictjson.Decode` scans for duplicate/folded keys, trailing data, invalid UTF-8, and unknown fields, then decodes. `encoding/json.Unmarshal` does not apply those checks.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkDecode/strictjson/small-config` | 2059 | 2288 | 28 |
| `BenchmarkDecode/encoding-json/small-config` | 539.7 | 376 | 6 |
| `BenchmarkDecode/strictjson/full-config` | 12246 | 4376 | 128 |
| `BenchmarkDecode/encoding-json/full-config` | 3123 | 512 | 10 |
| `BenchmarkDecode/strictjson/article-metadata` | 15054 | 5272 | 174 |
| `BenchmarkDecode/encoding-json/article-metadata` | 3750 | 1000 | 25 |
| `BenchmarkDecodeParallel/strictjson` | 3488 | 4375 | 128 |
| `BenchmarkDecodeParallel/encoding-json` | 786.8 | 512 | 10 |

On the full config fixture, `encoding/json.Unmarshal` was about **3.9× faster** (3123 vs 12246 ns/op) and allocated far less. That is expected: the extra scan is the feature. Config decode runs at startup and reload, not on every HTML request.

## Admission gate

Default request limit is 64. Saturated benches hold every lease, then measure rejected `TryAcquire` calls.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkGateTryAcquire` | 34.29 | 0 | 0 |
| `BenchmarkGateTryAcquireParallel` | 131.5 | 0 | 0 |
| `BenchmarkGateTryAcquireSaturated` | 16.19 | 0 | 0 |
| `BenchmarkGateTryAcquireSaturatedParallel` | 88.98 | 0 | 0 |
| `BenchmarkGateAcquireReleaseParallel` | 131.6 | 0 | 0 |
| `BenchmarkGateContendedHandoff` | 942.4 | 176 | 3 |
| `BenchmarkPotatoAdmissionReject` | 2256 | 2008 | 21 |

Uncontended `TryAcquire`/`Release` is ~34 ns and allocation-free. Parallel acquire/release rises to ~132 ns/op from mutex contention on 4 cores. A saturated Potato policy rejection, including `httptest` recorder setup and a 503 body, measured ~2.3 µs. The gate’s job is to bound concurrency and shed load, not to beat an unlimited handler.

`BenchmarkGateContendedHandoff` starts two goroutines that `Acquire` a limit-1 gate; allocations come from the goroutine/channel harness.

## Existing sitemap microbenchmarks

These were already in the tree and ran in the same command:

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkSitemapSnapshot/uncached` | 564788 | 280888 | 1039 |
| `BenchmarkSitemapSnapshot/warm` | 18.43 | 0 | 0 |

Warm sitemap snapshot reuse is a cache hit on a precomputed body. Uncached construction is a different workload from HTML dispatch.

## Where plain stdlib is faster

Verified on this machine, for these fixtures:

1. Static HTML and `/healthz` through `ServeMux` beat Potato’s full handler by several microseconds per request.
2. `templ` SSR through `ServeMux` beats Potato SSR, by a smaller relative margin because rendering dominates.
3. `encoding/json.Unmarshal` beats `strictjson.Decode` because it skips duplicate-key and unknown-field scans.
4. Uncached byte streaming is in the same class as a hot-cache miss; the cache wins on later hits.

## What Potato’s overhead pays for

The slower full-handler numbers include work the stdlib baseline does not do:

- Privacy namespace split, optional request clone, and mode-scoped headers
- Presentation negotiation and `Accept-Encoding` selection
- Baseline CSP and related security headers, default `no-store`
- Admission `TryAcquire` / 503 shedding
- Observability status wrapping and panic recovery
- Canonical path and request-target checks

Package microbenchmarks show negotiation, privacy helpers, and admission are cheap relative to writing a multi-kilobyte HTML body, but they add allocations and show up clearly on `/healthz`.

## Unverified / out of scope

The following were **not** measured in this run:

- Live TCP/TLS origin throughput, keep-alive, or HTTP/2
- Reverse proxies, CDNs, or browser page-load time
- Packed-content disk I/O, cold caches, or survival/adaptive admission under real memory pressure
- Multi-core scaling beyond this 4-vCPU guest
- Repeatability on other CPUs, kernels, or Go patch versions
- Production RSS, p99 latency, or energy use
- Any claim that Potato is faster than `net/http` + `templ` for equivalent work

Re-run the commands in [How to reproduce](#how-to-reproduce) on the target machine before using these numbers for a release decision. Compare medians, not a single noisy sample.
