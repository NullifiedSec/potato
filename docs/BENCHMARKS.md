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
| Commit under test | Phase 6 polish sources on `cursor/phase6-polish-docs-benchmarks-ceaf`, based on `bootstrap/framework` `9c5b84c` |

These are **in-process** `httptest.ResponseRecorder` measurements. They exclude TCP, TLS, kernel sockets, reverse proxies, and disk. They are useful for regression comparison on similar hardware. They are not live origin throughput.

## Binary size (verified)

| Command | Size |
| --- | --- |
| `go build -trimpath ./cmd/server` | 12,940,130 bytes |

`CGO_ENABLED=0 go build -trimpath -buildvcs=false ./cmd/server` produced 12,866,100 bytes on the same tree. CI uses that second form. Neither number is a stripped or UPX size.

## HTTP dispatch: Potato vs plain `net/http` + `templ`

Handlers were invoked with `httptest`, `Accept-Encoding: identity`, and a Chrome-like User-Agent. The stdlib baseline serves the same precompiled home HTML or the same `templ` SSR page through `http.ServeMux`. Potato’s handler is the real site stack: observability, privacy/admission policy, routing registry, negotiation, and representation selection.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkHTTPDispatch/stdlib-static-home` | 1269 | 2388 | 11 |
| `BenchmarkHTTPDispatch/potato-static-home` | 5193 | 4348 | 37 |
| `BenchmarkHTTPDispatch/potato-static-home-private` | 6244 | 5452 | 45 |
| `BenchmarkHTTPDispatch/potato-static-home-strict` | 6397 | 5452 | 45 |
| `BenchmarkHTTPDispatch/stdlib-healthz` | 835.5 | 1008 | 9 |
| `BenchmarkHTTPDispatch/potato-healthz` | 1972 | 1264 | 18 |
| `BenchmarkHTTPDispatch/stdlib-templ-ssr` | 9180 | 5590 | 109 |
| `BenchmarkHTTPDispatch/potato-templ-ssr` | 13426 | 7470 | 136 |
| `BenchmarkHTTPDispatchParallel/stdlib-static-home` | 821.4 | 2388 | 11 |
| `BenchmarkHTTPDispatchParallel/potato-static-home` | 2455 | 4276 | 37 |
| `BenchmarkSSG` (existing fixture) | 4482 | 4220 | 34 |
| `BenchmarkPotatoAdmissionReject` | 2276 | 2008 | 21 |

On this machine, plain stdlib static home was about **4.1× faster** than Potato’s full handler (1269 vs 5193 ns/op) and allocated fewer objects (11 vs 37 allocs/op). Stdlib `/healthz` was about **2.4× faster** (835.5 vs 1972 ns/op). Stdlib `templ` SSR was about **1.5× faster** than Potato SSR (9180 vs 13426 ns/op); most of that path is rendering, so the relative gap is smaller than for static HTML.

Private and strict home requests add namespace splitting, request cloning, and `noindex` headers. They measured ~6.2–6.4 µs/op versus ~5.2 µs/op for standard `/`.

What the extra Potato work buys on this path: cookie-free privacy namespaces, presentation negotiation, encoding selection, baseline security headers, `no-store` defaults, a 64-request admission gate, panic-safe observability, and canonical path rejection. Those are policy costs, not a faster HTML writer.

## Routing registry vs `http.ServeMux`

`internal/routing.Registry` validates contracts at construction and then delegates dispatch to `http.ServeMux`. The microbenchmarks register the same four GET routes on both.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkDispatch/stdlib/` | 657.7 | 1008 | 9 |
| `BenchmarkDispatch/registry/` | 653.7 | 1008 | 9 |
| `BenchmarkDispatch/stdlib/demo/ssr` | 722.4 | 1008 | 9 |
| `BenchmarkDispatch/registry/demo/ssr` | 722.2 | 1008 | 9 |
| `BenchmarkDispatch/stdlib/healthz` | 697.8 | 1008 | 9 |
| `BenchmarkDispatch/registry/healthz` | 711.3 | 1008 | 9 |
| `BenchmarkDispatch/stdlib/en/blog/engine-fixture` | 825.4 | 1024 | 10 |
| `BenchmarkDispatch/registry/en/blog/engine-fixture` | 856.8 | 1024 | 10 |
| `BenchmarkDispatchParallel/stdlib` | 389.8 | 1024 | 10 |
| `BenchmarkDispatchParallel/registry` | 385.7 | 1024 | 10 |

Registry dispatch is in the same range as raw `ServeMux` on these fixtures. The HTTP overhead versus stdlib in the previous section comes from Potato’s surrounding policy and representation logic, not from a second router.

## Delivery negotiation and encoding

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkNegotiate/unknown` | 232.1 | 80 | 2 |
| `BenchmarkNegotiate/lynx` | 349.5 | 112 | 3 |
| `BenchmarkNegotiate/chrome-no-hint` | 613.1 | 176 | 3 |
| `BenchmarkNegotiate/chrome-enhanced` | 638.6 | 176 | 3 |
| `BenchmarkNegotiate/save-data` | 418.8 | 104 | 3 |
| `BenchmarkNegotiate/explicit-view` | 591.6 | 472 | 5 |
| `BenchmarkNegotiateParallel` | 177.2 | 176 | 3 |
| `BenchmarkEncodingFor/missing` | 55.19 | 32 | 1 |
| `BenchmarkEncodingFor/gzip-identity` | 320.0 | 128 | 5 |
| `BenchmarkEncodingFor/prefer-gzip` | 240.4 | 64 | 3 |
| `BenchmarkEncodingFor/identity-only` | 185.8 | 64 | 3 |
| `BenchmarkEncodingFor/reject-all` | 233.1 | 80 | 3 |
| `BenchmarkSelectEncoding` | 398.2 | 144 | 4 |

`delivery.Negotiate` is hundreds of nanoseconds and a few allocations, dominated by User-Agent lowercasing and substring checks. Explicit `?view=` also parses the query. `SelectEncoding` is similar. This cost is part of Potato’s HTML/CSS responses; the stdlib baseline does not negotiate.

## Privacy namespace helpers

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkSplit/standard` | 71.10 | 0 | 0 |
| `BenchmarkSplit/private` | 41.07 | 0 | 0 |
| `BenchmarkSplit/strict` | 72.40 | 0 | 0 |
| `BenchmarkSplit/private-root` | 18.51 | 0 | 0 |
| `BenchmarkSplit/strict-slash` | 76.89 | 0 | 0 |
| `BenchmarkPath` | 33.43 | 32 | 1 |
| `BenchmarkContextMode` | 5.47 | 0 | 0 |
| `BenchmarkVariantKey` | 30.24 | 24 | 1 |
| `BenchmarkSplitParallel` | 17.39 | 0 | 0 |

`privacy.Split` is tens of nanoseconds and does not allocate. The private/strict HTTP gap versus standard `/` is therefore not explained by `Split` alone; cloning the request and rewriting the path dominate that difference.

## Hot cache

Payload: 7680-byte in-memory representation. Existing `BenchmarkRepresentation` still measures a 7 KiB file-backed read.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkRepresentation/stream` | 2025 | 8240 | 2 |
| `BenchmarkRepresentation/cache-hit` | 30.78 | 0 | 0 |
| `BenchmarkGetHit` | 33.37 | 0 | 0 |
| `BenchmarkGetHitParallel` | 99.12 | 0 | 0 |
| `BenchmarkGetMiss` | 2003 | 8768 | 8 |
| `BenchmarkGetBypass` | 17.10 | 0 | 0 |
| `BenchmarkGetSingleFlight` | 20433 | 10332 | 27 |

A warm hit is ~33 ns and zero allocations. A miss that copies 7680 bytes is ~2.0 µs, close to the uncached stream path. Single-flight here starts 16 goroutines on a cold key and waits for all of them; the ~20 µs figure is the whole contended batch, not one `Get`. Hits help packed-content reads after the first load. They do not remove HTTP policy cost.

Bypass (`budget=0`) returns `(nil, nil)` without filling the cache; callers then stream. That path measured 17 ns in this harness because it does not copy the payload.

## `strictjson.Decode` vs `encoding/json.Unmarshal`

`strictjson.Decode` scans for duplicate/folded keys, trailing data, invalid UTF-8, and unknown fields, then decodes. `encoding/json.Unmarshal` does not apply those checks.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkDecode/strictjson/small-config` | 2039 | 2288 | 28 |
| `BenchmarkDecode/encoding-json/small-config` | 577.0 | 376 | 6 |
| `BenchmarkDecode/strictjson/full-config` | 12970 | 4376 | 128 |
| `BenchmarkDecode/encoding-json/full-config` | 3029 | 512 | 10 |
| `BenchmarkDecode/strictjson/article-metadata` | 16631 | 5272 | 174 |
| `BenchmarkDecode/encoding-json/article-metadata` | 3698 | 1000 | 25 |
| `BenchmarkDecodeParallel/strictjson` | 3560 | 4375 | 128 |
| `BenchmarkDecodeParallel/encoding-json` | 827.6 | 512 | 10 |

On the full config fixture, `encoding/json.Unmarshal` was about **4.3× faster** (3029 vs 12970 ns/op) and allocated far less. That is expected: the extra scan is the feature. Config decode runs at startup and reload, not on every HTML request.

Article-metadata timings varied more across the three runs (15322–16840 ns/op for strictjson). Treat that row as noisier than the config rows.

## Admission gate

Default request limit is 64. Saturated benches hold every lease, then measure rejected `TryAcquire` calls.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkGateTryAcquire` | 34.54 | 0 | 0 |
| `BenchmarkGateTryAcquireParallel` | 134.1 | 0 | 0 |
| `BenchmarkGateTryAcquireSaturated` | 16.52 | 0 | 0 |
| `BenchmarkGateTryAcquireSaturatedParallel` | 96.85 | 0 | 0 |
| `BenchmarkGateAcquireReleaseParallel` | 133.7 | 0 | 0 |
| `BenchmarkGateContendedHandoff` | 938.9 | 176 | 3 |
| `BenchmarkPotatoAdmissionReject` | 2276 | 2008 | 21 |

Uncontended `TryAcquire`/`Release` is ~35 ns and allocation-free. Parallel acquire/release rises to ~134 ns/op from mutex contention on 4 cores. A saturated Potato policy rejection, including `httptest` recorder setup and a 503 body, measured ~2.3 µs. The gate’s job is to bound concurrency and shed load, not to beat an unlimited handler.

`BenchmarkGateContendedHandoff` starts two goroutines that `Acquire` a limit-1 gate; allocations come from the goroutine/channel harness.

## Existing sitemap microbenchmarks

These were already in the tree and ran in the same command:

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkSitemapSnapshot/uncached` | 561721 | 280888 | 1039 |
| `BenchmarkSitemapSnapshot/warm` | 18.38 | 0 | 0 |

Warm sitemap snapshot reuse is a cache hit on a precomputed body. Uncached construction is a different workload from HTML dispatch.

## Phase 6 public packages

These benches were added with the public `Compress` middleware and the `assets` / `ssg` handlers. Results are the median of three `go test -bench -benchmem -count=3` runs on the same machine as the tables above.

Reproduce:

```sh
go test -run='^$' -bench='BenchmarkCompress|BenchmarkBundleHandler' -benchmem -count=3 . ./assets ./ssg
```

### `Compress()` middleware

Handlers wrote compressible HTML (2841 bytes) or JSON (2114 bytes), a 2-byte `ok` body, or a 12-byte PNG-like payload with `Content-Type: image/png`. Each iteration used `httptest.ResponseRecorder`.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkCompress/html-brotli` | 24257 | 5736 | 22 |
| `BenchmarkCompress/html-gzip` | 39876 | 5181 | 22 |
| `BenchmarkCompress/json-brotli` | 22702 | 4295 | 21 |
| `BenchmarkCompress/json-gzip` | 37242 | 4027 | 21 |
| `BenchmarkCompress/small-passthrough` | 890.1 | 1264 | 13 |
| `BenchmarkCompress/incompressible-passthrough` | 881.2 | 1264 | 13 |

On this fixture, Brotli HTML was faster than gzip HTML (24257 vs 39876 ns/op) at the default Brotli quality 6 and gzip default level. Small and incompressible bodies skipped compression and measured under 1 µs/op. `html-brotli` B/op varied across the three runs (5447, 5736, 5776); the median is reported.

### `assets.Bundle.Handler()`

Bundle: one CSS file of 2240 identity bytes, built with `WithGzip()`. Requests used the fingerprinted URL. Identity and gzip GETs omit `Range` / `If-Range`, so the handler does not clone the request.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkBundleHandler/get-identity` | 2780 | 5820 | 19 |
| `BenchmarkBundleHandler/get-gzip` | 1826 | 1400 | 20 |
| `BenchmarkBundleHandler/if-none-match` | 1350 | 1104 | 13 |

Gzip GET writes a smaller body than identity, so it measured faster here. The 304 path still goes through `http.ServeContent` and allocated 13 objects in this harness.

### `ssg.Bundle.Handler()`

Bundle: one packed HTML document of 2041 identity bytes, with a precomputed gzip sidecar.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkBundleHandler/get-identity` | 1574 | 3140 | 15 |
| `BenchmarkBundleHandler/get-gzip` | 1379 | 1248 | 17 |
| `BenchmarkBundleHandler/if-none-match` | 1193 | 1092 | 15 |

Packed HTML dispatch is in the same microsecond class as the asset handler. These numbers include `httptest` recorder setup and body copies; they are not live origin throughput.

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
- Live compression ratios or CDN behavior for `Compress()`, `assets`, or `ssg`

Re-run the commands in [How to reproduce](#how-to-reproduce) on the target machine before using these numbers for a release decision. Compare medians, not a single noisy sample.
