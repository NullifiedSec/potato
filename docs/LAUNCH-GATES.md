# Portfolio launch gates — local candidate

Feature freeze (2026-12-02): remaining engine extensions are not prerequisites
to building the portfolio. Actual production ingress/activation is qualified
only after the operator selects and approves the deployment.

Feature-freeze revision (2026-12-23): the 2026-12-02 freeze remains the
historical record. The next phase is scoped to decoupling the built-in
reference site from the engine core, extracting a minimal importable public
Go API so nullifiedsec.com can drop scripts/build.py source-composition, and
proving that contract on nullifiedsec.com. Unrelated feature creep stays out
of scope. Production deployment, public ingress, and remaining launch gates
stay separately qualified.

Candidate server SHA-256:
a10c4772cbd49ed74d70570996a1b8b444e8bfdf151c5b27464ce955cc94e610.
Local immutable release .build/releases/6832fd128b7540f9e9c3b37f08f3cea22a9383d383f3e7a5649c55e285b100ef.
Evidence is private under .build/launch-gate-001/. No production deployment.

## Performance

The 30 s paced + 30 s stress rootless container trial at 1 CPU/128 MiB
passed: 1,200 paced and 24,918 stress responses, no errors, paced p95
0.77 ms and cgroup peak 17.04 MiB. The 0.25 CPU/64 MiB trial passed
1,200 paced requests (p95 0.75 ms), but its stress phase recorded
27,001 successes and 81 connection resets. No OOM or memory.max events.
This remains a failed absolute-profile endurance result on that original
published-port container path.

Two 10 s direct-loopback trials with the same binary, load manifest and
8-worker new-connection stress at 0.25 CPU/64 MiB, client outside the
scope: 100 ms CPU period 17,341 successes, p99 60.22 ms, 101 throttled
periods; 20 ms period 17,815 successes, p99 29.52 ms, 500 throttled
periods. No errors in either; exact quota verified. The initial scope
PID-capture fixture failed, retained. No production quota defaults changed.

A later controlled reproduction on this tree used a newly built static
binary (SHA-256 e2416368cf0e322b721295a0c6b585ddd89385c729e960643a95a94d1ae35a78),
the same `potatotest/site.json` workload, rootless Podman 4.9.3 with
slirp4netns, and verified cgroup v2 quotas. The original candidate
binary, Podman 6.2.0 and any pasta helper from the first launch-gate
machine were not re-run here.

Official runner, 8 s absolute published-port trial: pass, 10,557 stress
successes, zero errors. Official runner, 30 s paced + 30 s stress
published-port trials: both profiles failed with
`[Errno 104] Connection reset by peer`. Server 1 CPU/128 MiB recorded
27,011 stress successes and 530 resets; absolute 0.25 CPU/64 MiB
recorded 27,010 successes and 280 resets. Paced phases stayed at 1,200
successes and zero errors. No OOM or memory.max events. Stress
throughput collapsed to about 893 req/s on both CPU quotas. Those
official-runner figures are one trial per profile (runner default
`--repeat` is 1), not a median of repeated runs. A later A/B trial of
the same 0.25 CPU/64 MiB published-port path recorded 27,050 successes
and 273 resets.

A/B with the same binary and 0.25 CPU/64 MiB limits, client outside the
server cgroup:

| Path | Workload | Stress successes | Errors |
| --- | --- | ---: | ---: |
| Direct process, loopback | 30 s paced + 30 s stress | 38,452 | 0 |
| Rootless container, `--network=host` | 30 s paced + 30 s stress | 41,872 | 0 |
| Rootless container, `-p 127.0.0.1::8080` | 30 s paced + 30 s stress | 27,050 | 273 resets |
| Same published port, 25 s stress only | unpaced 8 workers | 28,231 | 72 resets |

Host `somaxconn` was 4096, `tcp_abort_on_overflow` 0,
`ip_local_port_range` 32768–60999 (28,232 ports) and
`tcp_tw_reuse=2` (loopback only). Admission returns `503 Retry-After: 1`
only after an HTTP request is accepted; these failures never reached
HTTP. `boundedListener` holds at 128 accepted sockets. Eight stress
workers cannot fill that cap. A synthetic 200-connect burst against the
same server completed with zero connect errors.

During the published-port 25 s stress, the container network namespace
TIME_WAIT count rose on non-loopback sockets `10.0.2.100->10.0.2.100`
until it equalled 28,232. Resets began in that same sample, and
established sockets in that namespace dropped to zero. Host loopback
TIME_WAIT stayed below the port count because reuse applies there.
Rootless port publication sends client traffic through `rootlessport`
and slirp4netns onto that non-loopback hop, where TIME_WAIT sockets
occupy ephemeral ports until they expire. When the 28,232-port range is
exhausted, the proxy resets the client connection. Direct loopback and
`--network=host` keep the hop on 127.0.0.1, so reuse continues and 30 s
stress completed tens of thousands of connections above the port count.

A diagnostic only: after setting `net.ipv4.tcp_tw_reuse=1` inside the
container network namespace, the same published-port 25 s stress
completed 31,214 successes and zero errors. That sysctl is not a
production recommendation.

The resets are therefore a rootless published-port TIME_WAIT /
ephemeral-port limit under new-connection-per-request load, not a
server accept, admission, timeout or OOM defect. Do not treat a 30 s
published-port closed-loop stress run as origin qualification. Direct
or host-network 30 s trials on this binary passed; they still do not
certify production ingress.

Compiler profile of heavy-0000 with three translations attributed
91.44% of sampled allocation volume to Brotli encodeData. Cumulative
allocation volume is not peak memory. GOMAXPROCS=1 single-iteration
same-source comparisons: Q11 2.843 s / 1240066936 B allocated; Q9
1.441 s / 1046319904 B; Q6 1.372 s / 388229848 B. Adopt Q6 only
for representations >=64 KiB, Q11 below. Final policy 1.617 s /
497769440 B, 24/27 variants Q6; Brotli aggregate 74460 -> 85197 B
(+14.42%), identity and gzip byte-identical. Not a general prediction
for different corpora. Boundary/round-trip tests pass, every existing
generated file and the candidate executable unchanged after regeneration.
Final comparison against all-Q6 originally differed because three
representations legitimately retain Q11; per-variant verification passed.
No more speculative compiler optimization before portfolio work.

## Ingress and audits

Actual Caddy 2.11.7 local binary extracted from signed Arch package
(signature verified against distro keyring; initial armored-keyring
gpgv failure fixed by importing/exporting to a private keyring).
No package installed globally. Plain TLS proxy: 45/75 passed, 30
failed (credential nominations and globally invalid query on static
routes); logs retained. Hardened configuration: 75/75 passed against
actual release, including repeated/case-insensitive nominations,
malformed query rejection, valid query controls, privacy and CSS policy.
The example Caddyfile now includes both guards before reverse_proxy.
A separately instrumented loopback HTTP recorder using the exact example
with local TLS/listener substitutions passed 45/45, including 42 rejected
requests with zero upstream arrivals and three raw-query preservation
controls. TLS was locally trusted with ephemeral certificate. No public
ACME, actual DNS, HSTS, Cloudflare, CDN/shared cache, HTTP/2/3 or complete
smuggling qualification. Actual host policy and bounded target work
remain deployment checks. Do not publish the plain reverse-proxy example.

Current govulncheck reported no vulnerabilities. npm audit on pinned
math/assets/client lockfiles and a newly resolved isolated dependency
graph for Scalar 1.83.0 reported zero known advisories. The Scalar
resolution is not an SBOM or audit of exact bundled transitive versions;
the optional explorer remains local-only. 386 offline secret-scan
candidates matched known encoded representations/checksums; all 72
decoded documentation HTML variants returned zero findings. No scanner
guarantees absence of secrets. No dependency or lockfile changes.

## Accessibility and reliability

Expanded client suite 28/28 passed, zero skips: Chromium, Lynx, w3m,
keyboard skip links, no-JS/CSS/images, native docs disclosure and search,
320px reflow, RTL, slow-network and light/dark axe checks. Zero detected
axe violations; six incomplete color-contrast results isolated to
footnote symbols, math operators and SVG text. Manual comprehensive
WCAG audit remains open; do not certify WCAG from these checks.

Disposable transient systemd user service rollback 11/11 passed:
verified copies of previous and current binaries, corrupt candidate
rejected before atomic selector change, actual restart/readiness,
candidate docs active, exact previous root response restored, candidate
reactivated, stopped and private scratch removed. No installed system
unit, offsite backup, power-loss or real production rollback test.
Rootless container release built locally; no image pushed.

## Decision

Proceed with actual portfolio implementation now. Deployment-dependent
gates (public ingress, real HTTPS and HSTS, durable offsite backup,
production release qualification), published-port 30 s new-connection
stress, and full accessibility review are explicitly open. Repeat with
actual portfolio pages and target workload before public launch. No need
to block the personal-site UI/content work on broader engine features.
