# Security qualification and threat model

## Trust boundaries

Remote HTTP inputs (paths, query strings, headers, methods, body framing, timing) are untrusted. Public content and published/unlisted direct article access are intentionally public; noindex, privacy namespaces and robots rules are not access control. Future scheduled content is request-time gated but not confidential from artifact owners. Draft/preview content must stay outside public artifacts. CLI sources, compiler tools, package digests, server configuration and installed Scalar JS are operator-trusted; digest verification is not signature verification or arbitrary HTML sanitization. Treat the reverse proxy, DNS, TLS, CDN and host filesystem as separate trust boundaries. No production proxy has been qualified.

## Implemented controls

- Canonical ASCII route/media paths, rejecting encoded/noncanonical aliases, decoded controls, backslashes and unsupported path characters; Unicode remains supported in query/content text. Request target cap checks raw and parsed forms. Malformed HTTP framing is rejected by net/http before middleware.
- Default site-engine routes remain bodyless; unexpected request bodies rejected with connection close. The public App allows mutating methods only with an explicit body bound, no-store policy, privacy-scope checks and same-origin CSRF/origin guardrails.
- Maximum 128 accepted TCP connections, separately 64 in-flight application handlers. When socket capacity is reached the kernel backlog may hold new connections; no fairness guarantee. Existing 5 s header, 15 s read/write and 60 s idle timeouts and 32 KiB configured header limit (net/http framing overhead applies). Saturation can still deny service to legitimate users; upstream controls and host limits remain necessary. No per-IP rate limiter or distributed denial-of-service protection.
- Credentialed CSS requests, including repeated or empty credential headers, bypass validators and browser caching. Strict mode no-store, no ETags. No request-specific logs, cookies or external requests in core pages. Existing recovery aborts committed partial responses and returns a generic error before commitment. App error policy does not control pre-middleware HTTP parser responses, infrastructure logs or browser history.
- Public visibility predicates gate article/media/list/search/API/sitemap/feed/alternate surfaces. API projects only intended public fields. Raw profiling and default Scalar UI absent. Scalar is optional loopback developer tooling, not an auth boundary; never publicly proxy its listener.

## Reproduce

Run from project root; local fixture only. Do not aim the smoke test at a production or third-party host.

    make build
    go test -race ./...
    go mod verify
    python3 scripts/security-smoke.py
    go test ./internal/site -run '^$' -fuzz '^FuzzRequestPolicy$' -fuzztime=5s -parallel=2
    go test ./internal/delivery -run '^$' -fuzz '^FuzzEncodingExclusions$' -fuzztime=5s -parallel=2
    go test ./internal/content/compiler -run '^$' -fuzz '^FuzzMathML$' -fuzztime=5s -parallel=2
    go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...

Fuzzing is bounded per invocation, not exhaustive. Request fuzzing covers application middleware on parsed request targets, not the full raw HTTP parser. Encoding fuzzing checks explicit exclusions; MathML fuzzing checks forbidden markup. The smoke script starts its own loopback server with temporary config, checks forbidden routes and malformed HTTP, fills 128 incomplete local sockets, releases one and verifies recovery, then stops the test process. Run without concurrent development workloads for stable timing. Logs of initial fuzz and Go vulnerability scans are under .build/security.

## Remaining risk

No independent penetration test, TLS/proxy/CDN cache or request-smuggling qualification, authenticated feature threat model, secret scanning, full npm/Scalar transitive vulnerability audit, sustained adversarial load, complete browser storage/network audit, large corpus/resource-floor or full accessibility qualification. Go vulnerability scanner findings depend on the database, supported analysis and installed toolchain; zero findings is not proof of absence. No production changes were performed.
