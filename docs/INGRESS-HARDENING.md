# Hardened generic ingress reference qualification

Date: 2026-11-28 (Asia/Dhaka). **188/188 named checks passed in the final isolated run.** This closes PQ-001 and PQ-002 for the specific generic Go fixture and tested existing origin binary only. It is not Caddy, Cloudflare or production certification. Original failing evidence remains authoritative for the unhardened proxy.

## Contract and implementation

The harness potatotest/proxy_hardened.py imports read-only HTTP/assertion helpers from proxy_qualify.py (without invoking its main or writing bytecode), constructs its own Go standard-library proxy and uses only .build/worker-ingress/ for generated artifacts. The guard wraps ReverseProxy, before any Rewrite or hop-by-hop stripping.

- Check every Connection field, splitting comma-delimited tokens and trimming HTTP optional whitespace. Compare whole tokens case-insensitively. Reject Cookie, Authorization and additionally Proxy-Authorization nominations even when the named credential header is absent. Benign nominations remain supported and are stripped by the standard reverse proxy. Do not copy hop-by-hop fields back.
- Use net/url.ParseQuery on the complete raw query. Reject the entire request if parsing reports an error, including partially valid input, malformed escapes or raw semicolons. This intentionally applies to all routes even when the origin ignores query values.
- Valid raw query bytes are restored in Rewrite only after the guard has accepted them. The installed Go cleaner was observed reordering a valid multi-key query; preserving validated bytes avoids incidental normalization. The guard is the only ingress handler for this proxy, and both the reference and selected origin use Go 1.27.4-X:nodwarf5. Do not transplant the restoration into a path without the guard or assume different parsers are equivalent. The origin still handles duplicate q parameters, decoded UTF-8, route-specific limits and semantics.
- Local guard errors are 400/no-store, no ETag, no cookie, no redirect, no upstream sequence, with baseline security headers and mode/noindex for parsed privacy paths. They are generic text errors, not the origin's API-specific problem+json contract. Go's pre-handler parser errors are a separate boundary.
- Proxy forwarding strips inbound forwarded identity fields via Rewrite and sets loopback client address and HTTPS scheme; canonical origin remains configured by the origin. No cache or additional compression is implemented. This fixture is not a general-purpose production ingress and the incoming Host is intentionally passed through to exercise the origin's canonical-host distrust.

## Proving no upstream contact

A separate test-only loopback control listener exposes monotonic counters for actual RoundTrip invocations, successful httptrace.WroteRequest callbacks, received upstream responses, and guard rejections. The instrumented transport is the sole route from the proxy to the origin. The client measures before/after each request in serial, so every allowed request requires +1 attempt, +1 write, +1 response, zero rejection, and a fresh matching upstream sequence. Each deliberate guard rejection requires zero attempt/write/response deltas, exactly one guard rejection, and no sequence. Parser-level errors must leave all counters unchanged. Positive controls and final reconciliation prevent an inert or disconnected counter from appearing to prove isolation.

Final: 136 transport attempts, 136 successful writes, 136 responses, 136 unique sequences, 63 guard rejections. All 63 per-request rejection deltas were exactly {attempts:0,writes:0,responses:0,rejected:1}; four additional raw parser cases caused no counter changes. This is direct transport instrumentation, not a separate packet capture or origin access-log witness. Direct-origin comparison traffic is intentionally outside the proxy counters. The loopback control endpoint and synthetic probe logs are test-only, not intended for deployment.

## Reproduce

From project root, with existing Go, gofmt, Python 3 and OpenSSL:

    python3 -B potatotest/proxy_hardened.py
    # Or choose a trusted existing candidate:
    python3 -B potatotest/proxy_hardened.py --binary .build/dialects-001/server

Each run allocates a private unique evidence directory, copies the existing executable, builds only the standalone fixture with isolated offline Go cache/settings, creates a one-day loopback IP-SAN certificate and starts isolated loopback listeners. Python verifies the certificate explicitly. The temporary private key and build cache are cleaned on normal/handled failure; logs, copied executable, generated source, proxy binary, public cert and report remain. Exit 0 is a pass of this matrix plus integrity/cleanup gates; exit 1 signals failures. No service installation, generation, release, system trust changes or production changes. SIGKILL/host crash is outside the cleanup guarantee. The control endpoint is not intended for use by concurrent clients.

## Results and evidence

Final report: .build/worker-ingress/run-l5zi7yc5/report.json. Exit 0, elapsed tool-reported process runtime 6.92 s. Python AST parse, standalone Go build and gofmt check passed. Go 1.27.4-X:nodwarf5, OpenSSL 4.1.0, Python 3.14.10, Arch Linux.

| Area | Named checks | Result |
| --- | ---: | --- |
| Credential nominations (canonical, lowercase, mixed list/OWS, repeated fields both orders, absent credential, Proxy-Authorization, HEAD) | 42 | Pass; zero upstream |
| Malformed query (including mixed valid/invalid, ignored route) | 21 | Pass; zero upstream |
| Valid queries (encoded separators, percent, plus, Bengali, empty, duplicate non-q key, profile) | 27 | Pass; same body as direct origin and raw query retained in Rewrite |
| Ordinary/empty/repeated credentials and benign Connection | 24 | Pass; no-store |
| Privacy/profile body and selected header equivalence | 9 | Pass |
| Cache/conditional, alias CSS | 6 | Pass |
| Public policy, namespace redirects | 14 | Pass |
| Origin query semantic validation | 6 | Pass; forwarded then rejected |
| Malformed paths, oversized target | 27 | Pass |
| Raw parser rejection | 4 | Pass; zero upstream |
| TLS verification | 3 | Pass |
| Forwarding/benign hop stripping, body rejection, readiness and counters | 5 | Pass |
| Total | 188 | 188 pass |

All original ten discrepancies plus four lowercase cases are covered: canonical/lowercase nominations use the actual matching CSS ETag in standard/private and assert the direct origin still returns 200/no-store; proxy returns 400 without forwarding. Six original malformed search cases likewise compare direct 400 with ingress 400. Strict mode, repeated Connection fields and valid query preservation expand coverage. TLS 1.3 negotiated TLS_AES_128_GCM_SHA256, verified IP SAN; untrusted cert and wrong host rejected. TLS 1.2 configured minimum, older protocols not separately tested.

Earlier runs retained: run-smkeszi_ (3 passed, 25 failed, fatal prerequisite; stats control endpoint unavailable, likely mux pattern compatibility in standalone module-off build, exact cause not established; replaced it with explicit method/path handler). run-1stixbxq (185 pass, 3 fail; valid query raw ordering changed in all modes despite same response body). Final fix restores only successfully parsed raw query bytes. No test assertions weakened. Both earlier runs closed all listeners, reaped processes, and removed scratch. 

### Hashes (SHA-256)

| Artifact | Digest |
| --- | --- |
| potatotest/proxy_hardened.py | f8fe9a20f46a5a5596d5f3b44c6495cbfc9f77801447a322d933477869756d6c |
| final proxy.go | 6bf70c0e2fb00fb564dddfb23375beb245615d2551ab4cbd0634ee85bfff70ef |
| final proxy executable | 77395b3acd96b812e9e6863b8a9196cc9c9ed1debb112e676c35ef310312f7c6 |
| final cert.pem | ee3cffe821d18f9798df6c4599e2d7d32a44f33d67dad829cce1e5d9cf7f7134 |
| final report.json | 03bdb98acfddd077053201d7cfc31033c60acfd83811bb19997b3b8953d7abf7 |
| .build/dialects-001/server | 458a616b29f07eefbba46f76461d4d8012edddc236059a9e40d588e150eae103 |
| original proxy_qualify.py | b97660d9d1ecb9fe0c9fd85c47de7c99fcc019bf656036bff9553d5351667333 |
| original expanded report run-8sggfa0w | b8c7a1311e10cc69160e1aa6ed30c1ca64ed8c13167c0423f970ca3a6d11f2bf |
| original first report run-op1ebh56 | 306e263eee1bb973c324728f03fe96c6c27bd2e2fd927f2317c39d188739bbe1 |

All 25 files from original harness/docs and original worker-proxy evidence were hashed before and after the final execution and identical. Origin source executable also unchanged. Final PID 162820 origin exited 0; PID 162827 proxy exited expected -15 (SIGTERM); both reaped and independently checked absent in /proc. Origin 48017, proxy 45379, control 46345 closed. No forced kill. Scratch absent, certificate private key not retained. No Git repository initialized; no commit or shared-tree diff claim. Only assigned files were written.

## HSTS investigation (separate deployment decision)

HSTS remains absent on the sampled TLS root response and was not enabled here. RFC 6797 specifies that user agents learn policy from error-free secure transport and do not register IP literals as known HSTS hosts. A loopback IP-SAN fixture cannot qualify real browser HSTS state. At the selected public HTTPS termination boundary, use a valid DNS hostname and trusted certificate, verify renewal and HTTPS access first, keep the HTTP-to-HTTPS redirect, then configure one consistent Strict-Transport-Security policy on HTTPS responses including errors/redirects. Test actual responses and browser behavior under an authorized DNS test hostname; do not send HSTS on plain HTTP as a substitute for redirect.

Proposed staged rollout (not applied): short max-age on the intended hostname only, verify HTTPS/renewal and rollback behavior, then increase after operational confidence. Do not add includeSubDomains until every affected subdomain is HTTPS-capable; do not opt into preload until its independent requirements and long-lived operational commitment are approved. Preload is separate from HSTS and is not necessary for this reference mitigation. max-age=0 delivered over valid HTTPS clears the host policy for clients receiving it, but cannot instantly undo cached policies for all clients or preload; maintain HTTPS throughout rollback and the prior policy duration. With Cloudflare, decide which layer owns the header, check edge policy plus authenticated origin TLS, avoid duplicate/conflicting values, and review the provider's HSTS disable/expiry workflow. With Caddy, the header directive supports setting the header, but actual route ordering, errors and final emitted response need tests. No Caddy configuration or Cloudflare settings were changed.

Sources reviewed:
- RFC 6797: https://www.rfc-editor.org/rfc/rfc6797.html (secure transport, IP literals, max-age, subdomains)
- MDN: https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Strict-Transport-Security (browser behavior and preload)
- Caddy header directive: https://caddyserver.com/docs/caddyfile/directives/header
- Cloudflare HSTS: https://developers.cloudflare.com/ssl/edge-certificates/additional-options/http-strict-transport-security/

## Remaining qualification risks

Do not use the fixture as a deployable proxy. Its scope is HTTP/1.1 client requests over loopback TLS and a known existing development executable. No actual Caddy/Cloudflare, CDN shared cache, HTTP/2/3, public trust chain/ACME, production host allowlisting and trusted proxy CIDRs, full error contract for API ingress rejections, HSTS browser policy, access-log retention, rate limiting, sustained load, upgraded connections, comprehensive request smuggling or new origin candidate qualification. Additional Connection-nominated headers that affect future authorization/cache semantics require explicit review; this guard covers credential names stated above. The same query parsing and guard-before-rewrite invariant must be verified for any real ingress or alternate upstream parser; malformed query rejection on otherwise ignored routes is an intentional stricter ingress decision. No production readiness claim.
