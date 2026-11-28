# Loopback TLS and reverse-proxy qualification

Date: 2026-11-28 (Asia/Dhaka). **Generic proxy qualification failed its expanded contract checks. Production readiness is not established.** This is an isolated Go standard-library HTTP/1.1 reverse-proxy fixture, not a Caddy emulator or Cloudflare integration.

## Reproduce and inspect

From project root, with Python 3, Go, gofmt and OpenSSL already installed:

    python3 -B potatotest/proxy_qualify.py
    # Optional: select an existing trusted origin executable.
    python3 -B potatotest/proxy_qualify.py --binary .build/dialects-001/server

Each invocation creates a private unique directory under .build/worker-proxy/. It copies the origin executable, records SHA-256, builds only the standalone proxy with an isolated temporary Go cache and offline module settings, and generates a one-day self-signed IP-SAN certificate. Python explicitly trusts that certificate for positive requests and verifies negative cases without it or with a mismatched hostname. No system trust store changes. Both listeners use numeric IPv4 loopback; the proxy binds port zero and the origin is assigned an available port, with startup verified before sending probes. The private key and temporary build cache are removed on normal completion or handled failure; the public certificate, executable copies, source, logs and report remain. No cache is implemented at the proxy. An upstream sequence response header is fixture instrumentation only, not an engine feature. A synthetic forwarding probe logs selected rewritten values, not credentials.

Exit 0 means all defined checks passed and cleanup checks succeeded; exit 1 means a failure or fatal error. Read report.json for per-check outcomes and cleanup. No generation/release command, service installation, deployment, DNS change or engine edit is needed. Do not point this harness at production. An uncatchable SIGKILL or host crash is outside its cleanup guarantee.

## Evidence

- Final run: .build/worker-proxy/run-8sggfa0w/report.json; 79 passed, 10 failed (89 named checks), 112 unique upstream responses; exit 1. Earlier narrower run run-op1ebh56/report.json had 79 passed, zero failed and exit 0; superseded by the expanded suite.
- Origin: .build/dialects-001/server, SHA-256 458a616b29f07eefbba46f76461d4d8012edddc236059a9e40d588e150eae103; matched .build/authoring-001/server and unchanged at completion. Existing dialect milestone integration report passed 15 checks. This is an existing development binary, not a fresh candidate build or signed artifact.
- Final harness SHA-256 b97660d9d1ecb9fe0c9fd85c47de7c99fcc019bf656036bff9553d5351667333. Formatted fixture source SHA-256 52c67103a3c80ddf1d9a23fef823f48e8b23b6aad054eeae117fe065b71319ec. Proxy executable SHA-256 fc50608a9908f679e09c8b31a1aa9736d11f2e6eb36e6dbcb43f5e0490398e71.
- Arch Linux; Go 1.27.4-X:nodwarf5 linux/amd64, OpenSSL 4.1.0, Python 3.14.10. Python AST parse and proxy gofmt check passed. No broad engine tests/builds executed concurrently.
- Final origin PID 140690 exited 0; proxy PID 140698 exited -15 (expected SIGTERM for this fixture); neither needed SIGKILL. Both were reaped and /proc entries absent at post-run check. Ports 52873 and 35851 closed. Earlier run also reaped both children and closed both ports. No scratch directory or private key remained. Evidence is kept under the assigned directory.

## Verified in this fixture

| Contract | Observed |
| --- | --- |
| TLS | Verified IP SAN 127.0.0.1; TLS 1.3, TLS_AES_128_GCM_SHA256; untrusted certificate and hostname mismatch rejected. Fixture config sets minimum TLS 1.2, older protocol rejection not separately exercised. |
| Privacy and representations | All nine mode/profile combinations matched direct origin body bytes and selected response headers; scoped navigation/CSS/media, no cookies, no-store, noindex for private/strict; two namespace redirects stayed scoped. |
| Public policy | API and search available across modes; draft and pprof routes 404; headers retained. No actual authentication feature or embargo timing qualification. |
| Forwarding and host | Direct spoof headers and proxied spoof headers did not replace configured canonical origin. Go Rewrite removes incoming forwarded fields and sets X-Forwarded-For to loopback, proto to https and host to the incoming Host; fixture also strips selected alternate identity headers. This is fixture policy, not proof of Caddy/CDN behavior. |
| Caching | Fingerprinted standard/private CSS private immutable, encoding-specific validators, gzip body equivalence, GET/HEAD conditional 304, mismatched encoding 200, failed If-Match 412/no-store, excluded encoding 406/no-store; strict and alias CSS no-store; 12 ordinary credential cases (including empty/repeated headers) bypassed validators. |
| Request handling | 24 malformed path cases rejected 400 without redirects; three oversized targets 414; invalid escape/header/conflicting lengths 400, oversized header 431 at proxy parser; body rejected 400. Readiness recovered. |
| Security headers | CSP, nosniff, referrer policy, permissions policy, cache policy and mode metadata preserved on tested application responses. Raw proxy parser errors checked for status only, not origin security headers. |

## Findings requiring handover

1. **Credential-dependent cache policy lost across hop-by-hop stripping (4 failed checks).** For standard and private fingerprinted CSS, a synthetic Cookie or Authorization header named by the request's Connection header, with a matching If-None-Match, returned 200/no-store directly but 304/private, max-age=31536000, immutable through this proxy. Go's reverse proxy removes Connection-nominated headers before the origin sees them. This is an observed policy discrepancy for public CSS, not evidence of authenticated data disclosure or shared cache poisoning. At the real ingress, reject requests nominating credential headers (case-insensitively, across repeated Connection fields), or enforce an equivalent fail-closed cache policy before stripping. Do not blindly forward hop-by-hop headers. Retest the actual ingress with the unchanged regression assertions.
2. **Malformed query normalization changes origin validation (6 failed checks).** Invalid percent escape and raw semicolon search-query fixtures returned 400 directly but 200 through the generic proxy in all three namespaces. The Go Rewrite reverse proxy sanitizes unparsable query parameters before forwarding. No sensitive result or authorization bypass was demonstrated. Validate raw query syntax before proxy normalization, reject malformed requests, and define consistent query semantics across the real ingress and origin. Do not blindly restore raw query strings without checking parser disagreement risks.
3. **HSTS absent on the sampled HTTPS root response.** Recorded as an observation, not one of the 89 pass/fail checks. Decide HTTPS-only/HSTS policy at the production TLS termination boundary after certificate and hostname lifecycle review. Neither the sample Caddy config nor this fixture is a qualified HSTS deployment.

The negative checks deliberately remain failures. They are not engine fixes and are not assertions about Caddy's implementation. A fixture that rejects the inputs could validate a proposed mitigation, but would not establish behavior of the selected production proxy.

## Deployment review and remaining gates

Reviewed deploy/Caddyfile.example, deploy/site.service, deploy/native.json, deploy/container.json and deploy/Containerfile, plus origin configuration, request policy and privacy implementation. Native bind is loopback; container binds internally to all addresses and requires controlled host publication/network isolation. The systemd example is hardened but not activated here. Caddy was absent from PATH; Docker was absent; Podman was available but no containers were started. Actual Caddy, Cloudflare, HTTP/2 and HTTP/3, ACME/renewal, public trust chain, host allowlisting, trusted-proxy CIDRs, edge caching (including cache keys, transitions and purge), access/error-log retention, real browser storage, sustained adversarial load and request smuggling remain unqualified. No proxy caching layer or CDN was used, so unique upstream responses prove only fixture traversal and origin response policy, not real shared-cache compliance.

Before any production activation, run the same behavioral matrix against the exact candidate artifact and actual selected proxy configuration in an authorized isolated environment. Include origin reachability/firewall checks, TLS policy, forwarding trust, malformed inputs, error policy, logging, CDN bypass and cache transition tests. Existing source/configs, shared documentation and generated files were not edited by this assignment. Git was not initialized; no commit/diff claim is possible. No production readiness claim.
