#!/usr/bin/env python3
"""POTATOTEST++: bounded, local HTTP qualification under Linux cgroup v2.

No external packages. The server and client budgets are deliberately separate.
"""
import argparse
import concurrent.futures
import gzip
import hashlib
import http.client
import json
import math
import os
from pathlib import Path
import platform
import subprocess
import sys
import tempfile
import threading
import time
from datetime import datetime, timezone
from html.parser import HTMLParser

PROFILES = {"server": (1.0, 128), "absolute": (0.25, 64)}
MAX_BODY = 2 * 1024 * 1024


def command(*args, timeout=30):
    return subprocess.run(args, check=True, capture_output=True, text=True, timeout=timeout).stdout.strip()


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def percentile(values, p):
    return sorted(values)[max(0, math.ceil(len(values) * p) - 1)] if values else None


def pairs(path):
    return {k: int(v) for k, v in (line.split() for line in path.read_text().splitlines())}


def cgroup_for(pid):
    line = next(s for s in Path(f"/proc/{pid}/cgroup").read_text().splitlines() if s.startswith("0::"))
    return Path("/sys/fs/cgroup") / line[3:].lstrip("/")


def limits(cg, cpu, mib):
    quota, period = (cg / "cpu.max").read_text().split()
    memory = int((cg / "memory.max").read_text())
    swap = int((cg / "memory.swap.max").read_text())
    require(quota != "max" and int(quota) / int(period) == cpu, "CPU quota not enforced")
    require(memory == mib * 1024 * 1024, "memory limit not enforced")
    require(swap == 0, "swap is not disabled")
    return {"cpu_max": [int(quota), int(period)], "memory_max_bytes": memory,
            "swap_max_bytes": swap, "effective_cpuset": ((cg / "cpuset.cpus.effective").read_text().strip() if (cg / "cpuset.cpus.effective").exists() else None)}


def sample(cg, pid):
    rss = next(int(s.split()[1]) * 1024 for s in Path(f"/proc/{pid}/status").read_text().splitlines() if s.startswith("VmRSS:"))
    return {"memory_current_bytes": int((cg / "memory.current").read_text()),
            "memory_peak_bytes": int((cg / "memory.peak").read_text()),
            "process_rss_bytes": rss, "memory_events": pairs(cg / "memory.events"),
            "cpu_stat": pairs(cg / "cpu.stat")}


def request(port, spec):
    path = spec["path"]
    require(path.startswith("/") and not path.startswith("//"), "only local absolute paths allowed")
    headers = {"Accept-Encoding": "identity", "User-Agent": "POTATOTEST++/0.1"}
    headers.update(spec.get("headers", {}))
    start = time.perf_counter()
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        conn.request(spec.get("method", "GET"), path, headers=headers)
        res = conn.getresponse()
        body = res.read(MAX_BODY + 1)
        elapsed = (time.perf_counter() - start) * 1000
        h = {k.lower(): v for k, v in res.getheaders()}
        require(len(body) <= MAX_BODY, "response exceeds runner body cap")
        require(res.status == spec.get("status", 200), f"{path}: HTTP {res.status}, expected {spec.get('status', 200)}")
        for key, val in spec.get("expect_headers", {}).items():
            require(h.get(key.lower()) == val, f"{path}: unexpected {key}")
        for key in spec.get("absent_headers", []):
            require(key.lower() not in h, f"{path}: unexpected {key}")
        wire_size = len(body)
        if h.get("content-encoding") == "gzip" and body:
            # Bound decompression too; never accept an unbounded compressed body.
            import io
            with gzip.GzipFile(fileobj=io.BytesIO(body)) as z:
                body = z.read(MAX_BODY + 1)
            require(len(body) <= MAX_BODY, "decoded response exceeds runner cap")
        for marker in spec.get("contains", []):
            require(marker.encode() in body, f"{path}: missing marker {marker!r}")
        for marker in spec.get("excludes", []):
            require(marker.encode() not in body, f"{path}: forbidden marker {marker!r}")
        if "max_wire_bytes" in spec:
            require(wire_size <= spec["max_wire_bytes"], f"{path}: response exceeds budget")
        if spec.get("method") == "HEAD":
            require(not body, "HEAD returned a body")
        return {"ms": elapsed, "wire_bytes": wire_size, "headers": h, "body": body}
    finally:
        conn.close()


class Resources(HTMLParser):
    def __init__(self):
        super().__init__()
        self.urls = []
        self.scripts = 0

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if tag == "script":
            self.scripts += 1
        if tag == "link" and a.get("rel") == "stylesheet":
            self.urls.append(a.get("href", ""))
        if tag == "img":
            self.urls.append(a.get("src", ""))


def resource_check(port, spec):
    result = request(port, spec)
    parser = Resources()
    parser.feed(result["body"].decode("utf-8"))
    require(parser.scripts == 0, "script elements found")
    if spec.get("terminal"):
        require(not parser.urls, "terminal page requires resources")
    total = result["wire_bytes"]
    for url in dict.fromkeys(parser.urls):
        require(url.startswith(spec.get("asset_prefix", "/")) and not url.startswith("//"), "unexpected asset namespace")
        asset = request(port, {"path": url, "headers": {"Accept-Encoding": "gzip"},
                               "expect_headers": spec.get("asset_headers", {}),
                               "absent_headers": ["Set-Cookie"]})
        total += asset["wire_bytes"]
    require(total <= spec["max_total_bytes"], "initial body transfer exceeds budget")
    return {"path": spec["path"], "html_bytes": result["wire_bytes"], "resource_count": len(set(parser.urls)),
            "total_body_bytes": total}


def load(port, routes, workers, seconds, rate, *, fail_fast=False):
    # Closed-loop bounded workers; paced phase uses per-worker target spacing.
    # A new TCP connection per request (no client keepalive or cache).
    start = time.perf_counter()
    deadline = start + seconds
    failed = threading.Event() if fail_fast else None

    def worker(index):
        timings = []
        errors = []
        errors_count = 0
        count = 0
        due = start + (index / rate if rate else 0)
        while time.perf_counter() < deadline and (failed is None or not failed.is_set()):
            if rate:
                wait = due - time.perf_counter()
                if wait > 0:
                    time.sleep(min(wait, max(0, deadline - time.perf_counter())))
                if time.perf_counter() >= deadline or (failed is not None and failed.is_set()):
                    break
            route = routes[(count + index) % len(routes)]
            try:
                res = request(port, route)
                timings.append((route["name"], res["ms"]))
            except (OSError, http.client.HTTPException, RuntimeError, EOFError) as exc:
                errors_count += 1
                if failed is not None:
                    failed.set()
                if len(errors) < 5:
                    errors.append(str(exc))
            count += 1
            if rate:
                due = max(due + workers / rate, time.perf_counter())
        return timings, errors_count, errors

    with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
        results = list(pool.map(worker, range(workers)))
    elapsed = time.perf_counter() - start
    timings = [v for rows, _, _ in results for v in rows]
    error_count = sum(n for _, n, _ in results)
    by_route = {}
    for name, _ in timings:
        by_route.setdefault(name, [])
    for name, ms in timings:
        by_route[name].append(ms)
    values = [ms for _, ms in timings]
    return {"duration_seconds": elapsed, "workers": workers, "target_rps": rate,
            "successes": len(values), "errors": error_count,
            "aborted_on_error": failed is not None and failed.is_set(),
            "error_examples": [e for _, _, errors in results for e in errors][:10],
            "success_rps": len(values) / elapsed, "p50_ms": percentile(values, .5),
            "p95_ms": percentile(values, .95), "p99_ms": percentile(values, .99),
            "routes": {name: {"samples": len(v), "p95_ms": percentile(v, .95)} for name, v in by_route.items()}}


def run_profile(image, manifest, profile, seconds, binary_sha):
    cpu, mib = PROFILES[profile]
    report = {"profile": profile, "cpu": cpu, "memory_mib": mib, "passed": False}
    cid = None
    try:
        start = time.perf_counter()
        cid = command("podman", "run", "--rm", "-d", "--pull=never", "--read-only",
                      "--cap-drop=all", "--security-opt=no-new-privileges", "--pids-limit=128",
                      f"--cpus={cpu}", f"--memory={mib}m", f"--memory-swap={mib}m",
                      "-p", "127.0.0.1::8080", image)
        pid = int(command("podman", "inspect", "--format", "{{.State.Pid}}", cid))
        cg = cgroup_for(pid)
        report["limits"] = limits(cg, cpu, mib)
        port_str = command("podman", "port", cid, "8080/tcp")
        require(port_str.startswith("127.0.0.1:"), "unexpected published address")
        port = int(port_str.rsplit(":", 1)[1])
        for _ in range(50):
            try:
                request(port, manifest["ready"])
                break
            except (OSError, http.client.HTTPException, RuntimeError):
                time.sleep(.1)
        else:
            raise RuntimeError("readiness failed")
        report["startup_seconds_including_container"] = time.perf_counter() - start
        if binary_sha:
            with tempfile.TemporaryDirectory(prefix="potatotest-") as tmp:
                dest = Path(tmp) / "site"
                command("podman", "cp", cid + ":/site", str(dest))
                require(hashlib.sha256(dest.read_bytes()).hexdigest() == binary_sha, "image binary mismatch")
                report["binary_sha256"] = binary_sha
        report["before"] = sample(cg, pid)
        require(report["before"]["process_rss_bytes"] < 20 * 1024 * 1024, "idle RSS exceeds 20 MiB budget")
        for check in manifest["checks"]:
            request(port, check)
        report["functional_checks"] = len(manifest["checks"])
        report["transfers"] = [resource_check(port, check) for check in manifest["resources"]]
        # Validate a conditional CSS response and strict cache isolation using
        # a discovered fingerprinted URL, not a hard-coded asset hash.
        if manifest.get("css_conditional"):
            html = request(port, manifest["css_conditional"])["body"].decode()
            parser = Resources()
            parser.feed(html)
            css = next(u for u in parser.urls if u.endswith(".css"))
            tag = request(port, {"path": css})["headers"].get("etag")
            require(bool(tag), "missing ETag")
            request(port, {"path": css, "headers": {"If-None-Match": tag}, "status": 304})
            request(port, {"path": "/strict" + css, "headers": {"If-None-Match": tag},
                           "expect_headers": {"Cache-Control": "no-store"}, "absent_headers": ["ETag"]})
            report["functional_checks"] += 3
        report["paced"] = load(port, manifest["load"], 4, seconds, 40)
        report["stress"] = load(port, manifest["load"], 8, seconds, None)
        report["after"] = sample(cg, pid)
        report["limits_after"] = limits(cg, cpu, mib)
        report["cpu_usage_seconds"] = (report["after"]["cpu_stat"]["usage_usec"] - report["before"]["cpu_stat"]["usage_usec"]) / 1e6
        report["throttled_periods"] = report["after"]["cpu_stat"]["nr_throttled"] - report["before"]["cpu_stat"]["nr_throttled"]
        for k in ("oom", "oom_kill"):
            require(report["after"]["memory_events"].get(k, 0) == 0, "OOM event observed")
        require(report["after"]["memory_peak_bytes"] <= mib * 1024 * 1024, "cgroup peak exceeds limit")
        for phase in ("paced", "stress"):
            require(report[phase]["errors"] == 0 and report[phase]["successes"] > 0, f"{phase} HTTP errors or no samples")
        require(report["paced"]["successes"] >= seconds * 40 * .90, "paced offered load not sustained")
        for name in manifest["latency_gate_routes"]:
            stats = report["paced"]["routes"].get(name)
            require(stats and stats["samples"] >= 20 and stats["p95_ms"] < 10, f"{name}: paced p95 gate failed")
        request(port, manifest["ready"])
        report["passed"] = True
    except Exception as exc:
        report["error"] = str(exc)
    finally:
        if cid:
            try:
                command("podman", "stop", "--time", "12", cid, timeout=20)
                report["container_stopped"] = True
            except Exception as exc:
                report["container_stopped"] = False
                report["passed"] = False
                report["cleanup_error"] = str(exc)
    return report


def markdown(report):
    lines = ["# POTATOTEST++ qualification", "", "Dedicated to Technoblade, the Potato King.", "",
             f"UTC: {report['utc']}", f"Image: {report['image_id']}", f"Host: {report['host']}",
             f"Workload SHA-256: {report['manifest_sha256']}", "",
             "| Profile | Result | Idle RSS MiB | Cgroup peak MiB | Paced p95 ms | Stress req/s | Stress p95 ms |",
             "| --- | --- | ---: | ---: | ---: | ---: | ---: |"]
    for r in report["runs"]:
        before, after = r.get("before", {}), r.get("after", {})
        paced, stress = r.get("paced", {}), r.get("stress", {})
        fmt = lambda v: f"{v:.2f}" if v is not None else "n/a"
        lines.append(f"| {r['profile']} | {'PASS' if r['passed'] else 'FAIL'} | "
                     f"{fmt(before.get('process_rss_bytes', 0)/1048576) if before else 'n/a'} | "
                     f"{fmt(after.get('memory_peak_bytes', 0)/1048576) if after else 'n/a'} | "
                     f"{fmt(paced.get('p95_ms'))} | {fmt(stress.get('success_rps'))} | {fmt(stress.get('p95_ms'))} |")
        if r.get("error"):
            lines += ["", f"Failure: {r['error']}", ""]
    lines += ["", "Paced: 40 requests/s target, 4 workers. Stress: unpaced, 8 workers. New loopback TCP connection per request.",
              "p95 is nearest-rank client round-trip including response body, not pure handler time.",
              "Cgroup peak includes all server cgroup memory; RSS is process resident memory. Client runs outside constrained cgroup.",
              "Only the supplied workload is qualified. No actual browser, network throttling, large corpus, or universal certification.",
              ""]
    return "\n".join(lines)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--image", required=True, help="existing local image ID or tag; never pulled")
    p.add_argument("--manifest", type=Path, required=True)
    p.add_argument("--binary-sha256", help="optional expected SHA-256 of /site")
    p.add_argument("--profile", choices=["server", "absolute", "both"], default="both")
    p.add_argument("--seconds", type=int, default=8, choices=range(5, 61), metavar="5..60")
    p.add_argument("--repeat", type=int, default=1, choices=range(1, 4))
    p.add_argument("--output", type=Path, required=True, help="new report directory")
    a = p.parse_args()
    manifest_bytes = a.manifest.read_bytes()
    manifest = json.loads(manifest_bytes)
    image = command("podman", "image", "inspect", "--format", "{{.Id}}", a.image)
    a.output.mkdir(parents=True, exist_ok=False)
    report = {"utc": datetime.now(timezone.utc).isoformat(), "image_id": image,
              "manifest_sha256": hashlib.sha256(manifest_bytes).hexdigest(),
              "host": platform.platform(), "podman": command("podman", "--version"),
              "seconds_per_phase": a.seconds, "runs": [],
              "not_tested": ["real terminal browsers", "browser accessibility", "network shaping",
                             "client CPU/RAM constraints", "large content corpus", "TLS/CDN"]}
    profiles = list(PROFILES) if a.profile == "both" else [a.profile]
    for profile in profiles:
        for trial in range(a.repeat):
            print(f"Testing {profile}, trial {trial + 1}", flush=True)
            result = run_profile(image, manifest, profile, a.seconds, a.binary_sha256)
            result["trial"] = trial + 1
            report["runs"].append(result)
            (a.output / "report.json").write_text(json.dumps(report, indent=2) + "\n")
            (a.output / "report.md").write_text(markdown(report))
            print(markdown({"utc": report["utc"], "image_id": image, "host": report["host"],
                            "manifest_sha256": report["manifest_sha256"], "runs": [result]}), flush=True)
    return 0 if all(r["passed"] for r in report["runs"]) else 1


if __name__ == "__main__":
    sys.exit(main())
