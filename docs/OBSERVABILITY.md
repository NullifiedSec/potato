# Runtime diagnostics (milestones 45–47)

The public /status contract remains unchanged. Detailed diagnostics are
disabled by default and are not registered with any public HTTP router.
Linux operators may opt in by setting diagnosticsDir to a clean absolute
path to a **new** directory below a trusted, writable parent. It must not
already exist; no stale socket is overwritten. Survival mode rejects this
option. No deployment example is changed.

Example local config (choose an unused path):

    {"listen":"127.0.0.1:8080","diagnosticsDir":"/home/operator/.local/state/potato-diag-new"}

The parent must already exist and be controlled by the operator. The
server creates the directory mode 0700 and diagnostics.sock mode 0600.
Unix filesystem permissions are the authorization boundary; this is not
a per-user account system or TLS service. Same-UID processes and privileged
local users are trusted. Never proxy the socket to HTTP, expose it through
a container mount to untrusted processes, or store its parent under a
shared/untrusted writable directory. Profiles can disclose implementation
and runtime details and must be treated as private evidence.

    curl --unix-socket /path/to/diagnostics.sock http://localhost/metrics
    curl --unix-socket /path/to/diagnostics.sock http://localhost/history
    umask 077
    curl --fail --unix-socket /path/to/diagnostics.sock http://localhost/profile/heap -o heap.pb.gz
    curl --fail --unix-socket /path/to/diagnostics.sock http://localhost/profile/cpu -o cpu.pb.gz
    go tool pprof -top /path/to/exact/server cpu.pb.gz

Only exact origin-form bodyless GET requests are accepted; no query
parameters. Four diagnostic connections maximum, one profile at a time,
fixed two-second CPU sampling and binary output capped at 4 MiB.
Heap profile is Go's sampled heap profile, without forced GC.
Profiling requires at least 128 MiB of advisory available headroom;
unknown resource signals fail closed. The output limit does not bound
internal pprof allocations or total process RSS. Profiling has overhead
and should be used deliberately, not continuously. No arbitrary pprof
index, trace, command-line, goroutine dump or parameter-controlled
profiling duration. Existing public traffic counters are unaffected by
diagnostic requests; their timing can still be affected by profiling.

The diagnostics process lifecycle owns the listener, sampler and shutdown.
It unlinks its socket and removes its own empty directory on orderly
shutdown. It will not recursively delete other files. After abrupt process
death inspect and manually clean a stale directory before choosing it
again. The existing systemd unit is not changed; enabling diagnostics under
a hardened service requires a separately qualified writable runtime
directory and operator access policy.

## Metric interpretation

/metrics gives an immediate gate/cache/readiness snapshot plus the latest
existing periodically published traffic/resource aggregate. /history
retains 60 samples, initially one at startup, subsequently one per minute,
oldest first. Ring wrap is bounded; history is process-local, volatile,
and starts over on restart. The traffic aggregate follows the existing
20-sample/minute public suppression rule, and the history ticker is
independent of that sampler; consult the aggregate's own Updated field
for age. Cache/gate and traffic samples are not a single atomic transaction.
No paths, raw headers, queries, identities or individual observations.

PackedCache is absent when no packed cache was configured. Counters are
cumulative only for the current generation; compare deltas within a
single generation, not across a reload. A miss may also be counted as
a bypass if reservation fails, and a wait is a coalesced in-flight read,
not a cache hit. HEAD does not access the packed byte cache. Report raw
counter deltas and explicitly define the denominator of any hit ratio;
do not sum overlapping counters or extrapolate a repeated-URL test to
all traffic. Gate used includes a possible reserved accept slot;
downshift can temporarily leave used above limit while leases drain.

## Qualification

All Go race tests, vet, module integrity and generated artifact hashes
(36/36) passed. Default route inventory unchanged. 38 live origin
rejection checks, socket saturation/recovery and graceful shutdown
passed. Existing hardened generic ingress 188/188 and independent API
qualification 60/60 passed against the new executable.

Initial live diagnostics trial deliberately retained: the launching
desktop scope lacked cpu.max, so the existing conservative resource
detector selected survival-sized admission and zero cache budget.
A second trial ran in a transient user scope configured 2 CPU/512 MiB,
zero swap (server and sequential test client shared the scope; not a
throughput benchmark). 32 actual HTTP/Unix checks passed: directory/socket
permissions, 15 public route denials across three privacy namespaces,
invalid target/method rejection, generation and cache visibility, 100
identical GET bodies with 99 hits/1 miss and no waits/bypasses/evictions,
HEAD no counter change, initial history, real heap and CPU profiles,
concurrent profile refusal, post-profile readiness and cleanup.
5821 successful local article requests during a short CPU profile; both
profile files parsed by go tool pprof. Sampling showed syscall/scheduling
cost under this new-connection workload, not proof of a general bottleneck.
Ring wrap (75 synthetic samples retain 60) and generation change/reset
are covered by tests, not a full hour-long live retention run.

Separate 96 MiB hard user scope, zero swap, verified cgroup limits:
both CPU/heap requests refused with 503, readiness 200, clean exit.
No diagnostic test scopes remained. No production access, other UID
permission test, full endurance benchmark, compiler optimization, or
actual systemd service installation. No new dependencies.

Evidence: .build/observability-001/ (private directory), including
integration.json, low-memory.json, test-final.log, security.log,
ingress.log, api-live/report.json, profile captures and parsed summaries.
