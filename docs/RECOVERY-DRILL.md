# Isolated backup, restore and rollback qualification

Date: 2026-11-28 (Asia/Dhaka). Local Arch Linux fixture, not a production deployment.

## Run

From the repository root, with Python 3.11+ and the existing qualified artifacts:

    python3 -B potatotest/recovery_drill.py --run run-004

Choose a new run name each time. The harness refuses an existing run directory.
It creates private temporary directories inside .build/worker-recovery/<run>,
copies regular files (not hardlinks), verifies the copies, and keeps JSON
evidence and per-process logs after removing the temporary trees. It does not
build, generate, deploy, install units, or signal an existing service. Each
spawned process gets a distinct ephemeral loopback port and explicit config.
GOMAXPROCS=2 and GOMEMLIMIT=128MiB are soft settings, not cgroup ceilings.
SIGTERM or normal interruption unwinds the child lifecycle; SIGKILL cannot
guarantee cleanup. Do not run against untrusted local writers.

## Trusted fixture identities

Native release directories are under .build/releases:

| Role | Release manifest SHA-256 | Executable SHA-256 |
| --- | --- | --- |
| Previous | 434343308114d2b22a0f6306d16b05b1cb60783f7894e566e672fe94c8bc79f1 | 59cf02975e6ce130aa03a75343563ec71d08540cf857861a3728ba405fd252e1 |
| Candidate | ffb264d202e2d68faf06b97f69d7c981cb654ca5c92ebf946be06f7ac5e8a9d9 | 1124ec23ddbb1333ba4a31faeaac4630d5ca244e47d323140c78df255ed2d0bb |

The trusted release IDs are recorded in PROGRESS.md and the existing
qualification reports. The pinned manifest must contain exactly site,
config.json, Containerfile and BUILD.txt; all four checksums and the manifest
itself are verified. This is not signed provenance.

Packed fixtures come from .build/potatotest/reload-001, using the earlier
successful reload report and matching exact original hashes:

| File | SHA-256 |
| --- | --- |
| server | 3a708d12473aeeb828a110bad364d1629e8e0d08743b891acfda728165550b86 |
| staged/a.pack (1002 entries) | 5ace0b0642eb4851702926fa0cf3ab3368089b13f834cf01caecf6c638d591b2 |
| staged/b.pack (150 entries) | 10b2ebda70564db8360b4f92b590c8b654318734c46d749558f4a619485839ee |

Do not combine these packed packages with the older native releases: the
native release qualification predates packed content. This drill uses the
separately qualified matching packed binary, not the current moving engine.

## Recovery contract exercised

- Verify source, copy to independent backup, verify destination; reject
  missing/nonregular members and mismatches against separately pinned hashes.
- Restore into a fresh staging directory, verify the staged files, rename
  into an absent destination. Never overwrite a release or active package.
- Reject corrupted executable, missing BUILD.txt, corrupted or missing
  SHA256SUMS, corrupted package and missing package before publication. The
  selected native release remains unchanged during negative restore tests.
- Simulate loss of an installed native release by renaming only the scratch
  copy; restore from backup; start and compare the previous HTTP snapshot.
- Preflight candidate, atomically replace a scratch current symlink, start
  candidate, compare candidate snapshot, restore previous symlink and restart.
- Start packed A and B with explicit absolute package path and pinned digest.
  Check article/search/API/discovery behavior, removed content and strict
  privacy headers. Refuse incorrect digest, corrupt bytes, missing file and
  malformed format with a matching digest. Simulate loss of scratch A and
  restore its bytes from backup; restart on A and compare original snapshot.
- Recheck original artifact bytes and reap all spawned processes. HTTP
  snapshots compare status, SHA-256 of identity body, length and selected
  headers; semantic assertions additionally check representative markers and
  expected 404s. No raw article bodies are retained.

## Observed results

Final run: .build/worker-recovery/run-003/report.json and 12 process logs.
19/19 named checks passed. Eight valid server starts exited 0 after SIGTERM;
four invalid packed startup attempts exited 1 and never logged a listener.
All 12 distinct ports were closed after their respective processes exited.
Temporary scratch tree removed; original release manifests/files and packed
binary/packages verified unchanged. Existing listener list before and after:
127.0.0.1:4322, 4323, 4324 and 6463.

| Case | Observed result |
| --- | --- |
| Native corruption/missing members | Four negative cases rejected |
| Native installed-copy loss | Restored, seven HTTP routes matched baseline |
| Candidate preflight/activation | Seven routes matched candidate snapshot |
| Native rollback | Seven routes matched previous snapshot |
| Packed backup corruption/missing member | Two negative cases rejected |
| A to B | Nine routes checked per snapshot; removed Arabic article and API returned 404, search excluded removed slug, public sitemap changed |
| Packed startup wrong pin / corrupted bytes | Both logged package digest mismatch |
| Packed startup absent package | Logged no such file or directory |
| Packed startup malformed format, correct pin | Logged unknown packed format |
| Packed restore/rollback A | Nine routes matched baseline, including strict sitemap 404 |
| Cleanup | 12/12 ports closed, no forced kills, scratch removed |

Valid startup readiness observations were about 26–77 ms in this single
unconstrained loopback drill; not a benchmark or SLA. Reports contain exact
PIDs, ports, timings, hashes, and exit codes.

Run-001 failed after ten successful checks because the harness incorrectly
expected /strict/sitemap.xml to return 200. That route intentionally returns
404. Run-002 corrected the expectation and added the public sitemap check:
18/18 passed. Run-003 additionally tested a missing manifest, tightened
malformed-format error matching, and retained explicit snapshot references.
All three scratch trees were removed. Retain earlier reports rather than
rewriting failed evidence.

## Limits and operator follow-up

This is a same-host directory-copy drill, not offsite or durable backup
qualification. It does not exercise archive extraction, backup encryption,
remote storage, signed provenance, power loss, fsync durability, disk-full
handling, file ownership/ACL recovery, malicious concurrent writers, or
database recovery. The release config is integrity-checked but actual
servers use a fresh explicit local config; production config and secrets
require separate protected backup and restore validation.

The native selector uses atomic rename in a private scratch tree. There is
no production activation lock, durable transaction, actual service restart
or automated rollback controller. Candidate validation and rollback are
deliberate sequential operations; no forced post-activation failure under
traffic or zero-downtime claim. Packed activation is restart-based here;
same-process SIGHUP and concurrent request snapshots were qualified by the
existing reload harness, not rerun here. Package restore assumes trusted
immutable artifacts; do not rewrite an active inode. The ephemeral port
allocation has a bind race with other local processes; successful startup
requires the spawned process's own listening log and HTTP readiness, and
collision fails the drill rather than touching another listener.

No Git metadata exists in this working directory. No Git initialization,
shared file edits, build/generation, deployments, service installation, or
new dependencies were performed. Full Go regression, live proxy, latest
engine revision, browser, offsite restore, and production disaster recovery
remain outside this isolated qualification.

