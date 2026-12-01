## Adaptive admission

The optional adaptive controller observes available cgroup resources and adjusts request and connection admission. It downshifts immediately and recovers after consecutive healthy samples. Missing resource signals select conservative limits.

## Packed content

File-backed packages keep representation bytes outside the Go heap until read. An optional byte-bounded hot cache can reduce repeated file reads. Cache counters are scoped to the current content generation.

## Diagnostics

Opt-in Linux diagnostics are available through an owner-restricted Unix socket. CPU and heap profiling have a single-operation limit and an advisory memory-headroom guard. Historical samples are bounded and process-local.

The public status page exposes only periodically sampled aggregate observations.

See [qualification](qualification) before interpreting performance measurements.
