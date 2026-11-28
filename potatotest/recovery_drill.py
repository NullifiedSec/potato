#!/usr/bin/env python3
"""Offline directory-backup, restore and rollback drill for qualified fixtures."""
import argparse
from contextlib import contextmanager
import hashlib
import http.client
import json
import os
from pathlib import Path
import shutil
import signal
import socket
import subprocess
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]
OUTPUT = ROOT / ".build/worker-recovery"
RELEASES = (
    "434343308114d2b22a0f6306d16b05b1cb60783f7894e566e672fe94c8bc79f1",
    "ffb264d202e2d68faf06b97f69d7c981cb654ca5c92ebf946be06f7ac5e8a9d9",
)
RELEASE_FILES = {"site", "config.json", "Containerfile", "BUILD.txt"}
PACKED = {
    "server": "3a708d12473aeeb828a110bad364d1629e8e0d08743b891acfda728165550b86",
    "a.pack": "5ace0b0642eb4851702926fa0cf3ab3368089b13f834cf01caecf6c638d591b2",
    "b.pack": "10b2ebda70564db8360b4f92b590c8b654318734c46d749558f4a619485839ee",
}
NATIVE_ROUTES = {
    "/healthz": 200,
    "/readyz": 200,
    "/strict/?view=terminal": 200,
    "/strict/en/blog/engine-fixture?view=terminal": 200,
    "/strict/en/blog/draft-fixture": 404,
    "/strict/bn/blog/engine-fixture?view=terminal": 200,
    "/strict/en/search?q=markdown": 200,
}
PACK_ROUTES = {
    "/healthz": 200,
    "/readyz": 200,
    "/strict/en/blog/synthetic-00000?view=terminal": 200,
    "/private/ar/blog/synthetic-00333?view=lightweight": 200,
    "/strict/api/v1/en/articles/synthetic-00333": 200,
    "/strict/en/search?q=identifier00333": 200,
    "/strict/sitemap.xml": 404,
    "/sitemap.xml": 200,
    "/en/feed.xml": 200,
}
MAX_BODY = 8 * 1024 * 1024


class IntegrityError(RuntimeError):
    pass


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def verify_file(path, expected):
    if path.is_symlink() or not path.is_file():
        raise IntegrityError(f"missing or nonregular file: {path.name}")
    actual = digest(path)
    if actual != expected:
        raise IntegrityError(f"checksum mismatch: {path.name}")


def release_pins(path, release_id):
    verify_file(path / "SHA256SUMS", release_id)
    pins = {}
    for line in (path / "SHA256SUMS").read_text().splitlines():
        checksum, name = line.split()
        if name not in RELEASE_FILES or name in pins:
            raise IntegrityError(f"unexpected manifest entry: {name}")
        pins[name] = checksum
    require(set(pins) == RELEASE_FILES, "incomplete release manifest")
    return dict(pins, SHA256SUMS=release_id)


def verify_tree(path, pins):
    for name, expected in pins.items():
        verify_file(path / name, expected)
    actual = {str(p.relative_to(path)) for p in path.rglob("*")
              if not p.is_dir() or p.is_symlink()}
    if actual != set(pins):
        raise IntegrityError("unexpected backup members")


def copy_verified(source, destination, pins):
    verify_tree(source, pins)
    require(not destination.exists(), "restore destination already exists")
    shutil.copytree(source, destination)
    verify_tree(destination, pins)


def restore(source, destination, pins):
    # Validate before publishing, then verify the actual copied bytes.
    verify_tree(source, pins)
    require(not destination.exists(), "restore destination already exists")
    stage = destination.with_name(destination.name + ".stage")
    copy_verified(source, stage, pins)
    stage.rename(destination)


def flip_byte(path):
    path.chmod(0o600)
    with path.open("r+b") as stream:
        stream.seek(-1, os.SEEK_END)
        value = stream.read(1)
        stream.seek(-1, os.SEEK_END)
        stream.write(bytes([value[0] ^ 1]))


def select(current, target):
    require(target.is_dir() and not target.is_symlink(), "invalid target")
    pending = current.with_name("current.next")
    pending.symlink_to(target, target_is_directory=True)
    os.replace(pending, current)
    require(current.resolve() == target, "selector mismatch")


def get(port, route):
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
    try:
        connection.request("GET", route, headers={
            "Accept-Encoding": "identity", "User-Agent": "POTATOTEST++",
        })
        response = connection.getresponse()
        body = response.read(MAX_BODY + 1)
        require(len(body) <= MAX_BODY, "response too large")
        headers = {key: response.getheader(key) for key in (
            "Content-Type", "Cache-Control", "X-Privacy-Mode",
            "Content-Language", "X-Robots-Tag", "Set-Cookie",
        )}
        if route.startswith(("/strict/", "/private/")):
            require(headers["Cache-Control"] == "no-store", route + ": cache policy")
            require(headers["Set-Cookie"] is None, route + ": cookie")
        return {"status": response.status, "sha256": hashlib.sha256(body).hexdigest(),
                "bytes": len(body), "headers": headers}, body
    finally:
        connection.close()


def snapshot(port, routes, markers):
    result = {}
    for route, expected in routes.items():
        row, body = get(port, route)
        require(row["status"] == expected, f"{route}: {row['status']} != {expected}")
        for marker in markers.get(route, ()):
            require(marker.encode() in body, f"{route}: missing {marker}")
        result[route] = row
    return result


class Drill:
    def __init__(self, out, work, report):
        self.out, self.work, self.report = out, work, report
        self.ports = set()

    def record(self, name, **details):
        self.report["checks"].append(dict(name=name, passed=True, **details))
        print("PASS", name, flush=True)

    def port(self):
        for _ in range(100):
            with socket.socket() as listener:
                listener.bind(("127.0.0.1", 0))
                port = listener.getsockname()[1]
            if port not in self.ports:
                self.ports.add(port)
                return port
        raise RuntimeError("could not allocate distinct port")

    @contextmanager
    def server(self, label, binary, config, error=None):
        port = self.port()
        config = dict(config, listen=f"127.0.0.1:{port}")
        config_path = self.work / (label + ".json")
        config_path.write_text(json.dumps(config))
        logfile = self.out / (label + ".log")
        started = time.monotonic()
        with logfile.open("x") as log:
            proc = subprocess.Popen([str(binary), "-config", str(config_path)],
                                    cwd=self.work, stdout=log, stderr=log,
                                    env=dict(os.environ, GOMAXPROCS="2", GOMEMLIMIT="128MiB"))
            row = {"label": label, "port": port, "pid": proc.pid}
            self.report["processes"].append(row)
            try:
                if error:
                    row["exit_code"] = proc.wait(timeout=10)
                    require(row["exit_code"] != 0, label + ": accepted invalid input")
                    logs = logfile.read_text()
                    require(error in logs and "msg=listening" not in logs,
                            label + ": wrong failure: " + logs)
                    with socket.socket() as sock:
                        sock.settimeout(1)
                        require(sock.connect_ex(("127.0.0.1", port)) != 0,
                                label + ": listener unexpectedly reachable")
                    yield port
                else:
                    deadline = time.monotonic() + 10
                    while time.monotonic() < deadline:
                        require(proc.poll() is None, label + ": exited: " + logfile.read_text())
                        if f"address=127.0.0.1:{port}" in logfile.read_text():
                            try:
                                if get(port, "/readyz")[0]["status"] == 200:
                                    break
                            except OSError:
                                pass
                        time.sleep(0.025)
                    else:
                        raise RuntimeError(label + ": readiness timeout")
                    row["ready_seconds"] = round(time.monotonic() - started, 4)
                    yield port
            finally:
                if proc.poll() is None:
                    proc.terminate()
                    try:
                        proc.wait(timeout=12)
                    except subprocess.TimeoutExpired:
                        proc.kill()
                        proc.wait(timeout=3)
                        row["forced_kill"] = True
                row["exit_code"] = proc.returncode
                with socket.socket() as sock:
                    sock.settimeout(1)
                    row["port_closed"] = sock.connect_ex(("127.0.0.1", port)) != 0
                require(row["port_closed"] and not row.get("forced_kill"),
                        label + ": cleanup failed")
                if not error:
                    require(proc.returncode == 0, label + ": nonzero shutdown")

    def rejected_restore(self, backup, pins, name, damage, current):
        bad = self.work / name
        copy_verified(backup, bad, pins)
        damage(bad)
        destination = self.work / (name + "-restored")
        previous = current.resolve()
        try:
            restore(bad, destination, pins)
        except IntegrityError as exc:
            require(not destination.exists() and current.resolve() == previous,
                    "bad restore published or changed current")
            self.record(name, error=str(exc))
        else:
            raise RuntimeError(name + ": corrupted backup accepted")

    def run(self):
        backups = self.work / "backups"
        backups.mkdir()
        sources = ROOT / ".build/releases"
        release_pins_by_id = {}
        for release_id in RELEASES:
            source = sources / release_id
            pins = release_pins(source, release_id)
            copy_verified(source, backups / release_id, pins)
            release_pins_by_id[release_id] = pins
        packed_source = ROOT / ".build/potatotest/reload-001"
        packed_backup = backups / "packed"
        packed_backup.mkdir()
        for name, expected in PACKED.items():
            source = packed_source / ("server" if name == "server" else "staged/" + name)
            verify_file(source, expected)
            shutil.copy2(source, packed_backup / name)
        verify_tree(packed_backup, PACKED)
        self.report["release_pins"] = release_pins_by_id
        self.report["packed_pins"] = PACKED
        self.record("original artifacts verified and independent backups copied")

        active = self.work / "active"
        active.mkdir()
        current = active / "current"
        old, new = RELEASES
        for release_id in RELEASES:
            restore(backups / release_id, active / release_id, release_pins_by_id[release_id])
        select(current, active / old)
        native_markers = {
            "/readyz": ("ready",),
            "/strict/?view=terminal": ("Engine foundation",),
            "/strict/en/blog/engine-fixture?view=terminal": ("Potato test swatch",),
            "/strict/en/search?q=markdown": ("/strict/en/blog/engine-fixture",),
        }
        with self.server("native-old", current / "site", {}) as port:
            baseline = snapshot(port, NATIVE_ROUTES, native_markers)
        self.report["native_old"] = baseline
        self.record("native old baseline", routes=len(baseline))
        old_backup = backups / old
        old_pins = release_pins_by_id[old]
        self.rejected_restore(old_backup, old_pins, "native-corrupt-binary",
                              lambda p: flip_byte(p / "site"), current)
        self.rejected_restore(old_backup, old_pins, "native-missing-file",
                              lambda p: (p / "BUILD.txt").unlink(), current)
        self.rejected_restore(old_backup, old_pins, "native-corrupt-manifest",
                              lambda p: flip_byte(p / "SHA256SUMS"), current)
        self.rejected_restore(old_backup, old_pins, "native-missing-manifest",
                              lambda p: (p / "SHA256SUMS").unlink(), current)
        # Simulate loss of the installed copy without touching source or backup.
        (active / old).rename(active / "lost-old")
        require(not current.exists(), "loss simulation failed")
        restore(old_backup, active / old, old_pins)
        with self.server("native-restored", current / "site", {}) as port:
            require(snapshot(port, NATIVE_ROUTES, native_markers) == baseline,
                    "restored native HTTP differs")
        self.record("native backup restored after simulated loss", routes=len(baseline),
                    matches="native_old")
        with self.server("native-candidate-preflight", active / new / "site", {}) as port:
            candidate = snapshot(port, NATIVE_ROUTES, native_markers)
        select(current, active / new)
        with self.server("native-candidate-active", current / "site", {}) as port:
            require(snapshot(port, NATIVE_ROUTES, native_markers) == candidate,
                    "candidate changed after activation")
        self.report["native_candidate"] = candidate
        self.record("native candidate selected and restarted", routes=len(candidate))
        select(current, active / old)
        with self.server("native-rollback", current / "site", {}) as port:
            require(snapshot(port, NATIVE_ROUTES, native_markers) == baseline,
                    "native rollback differs")
        self.record("native selector rollback and restart", routes=len(baseline),
                    matches="native_old")

        self.rejected_restore(packed_backup, PACKED, "packed-backup-corrupt",
                              lambda p: flip_byte(p / "a.pack"), current)
        self.rejected_restore(packed_backup, PACKED, "packed-backup-missing",
                              lambda p: (p / "b.pack").unlink(), current)
        packed = active / "packed"
        restore(packed_backup, packed, PACKED)
        def config(name, checksum=None, path=None):
            return {"packedContent": True, "apiEnabled": True,
                    "publicOrigin": "https://example.test",
                    "contentPackage": str(path or packed / name),
                    "contentSHA256": checksum or PACKED[name]}
        binary = packed / "server"
        markers = {
            "/strict/en/blog/synthetic-00000?view=terminal": ("identifier00000",),
            "/strict/en/search?q=identifier00333": ("synthetic-00333",),
        }
        with self.server("packed-a", binary, config("a.pack")) as port:
            first = snapshot(port, PACK_ROUTES, markers)
        self.report["packed_a"] = first
        self.record("packed A baseline", routes=len(first))
        routes_b = dict(PACK_ROUTES)
        for route in ("/private/ar/blog/synthetic-00333?view=lightweight",
                      "/strict/api/v1/en/articles/synthetic-00333"):
            routes_b[route] = 404
        with self.server("packed-b", binary, config("b.pack")) as port:
            second = snapshot(port, routes_b, {
                "/strict/en/blog/synthetic-00000?view=terminal": ("identifier00000",),
            })
            _, search = get(port, "/strict/en/search?q=identifier00333")
            require(b"synthetic-00333" not in search, "removed article searchable")
        require(first["/sitemap.xml"] != second["/sitemap.xml"],
                "sitemap did not change")
        self.report["packed_b"] = second
        self.record("packed B selected; removed content absent", routes=len(second))
        bad = self.work / "corrupt.pack"
        shutil.copy2(packed / "a.pack", bad)
        flip_byte(bad)
        for label, cfg, error in (
            ("packed-wrong-pin", config("a.pack", "0" * 64), "package digest mismatch"),
            ("packed-corrupt-file", config("a.pack", path=bad), "package digest mismatch"),
            ("packed-missing-file", config("a.pack", path=self.work / "absent.pack"), "no such file"),
        ):
            with self.server(label, binary, cfg, error=error):
                pass
            self.record(label, expected_error=error)
        malformed = self.work / "malformed.pack"
        malformed.write_bytes(b"BADPACK!" + b"\0" * 64)
        with self.server("packed-malformed-pinned", binary,
                         config("a.pack", digest(malformed), malformed), error="unknown packed format"):
            require("package digest mismatch" not in (self.out / "packed-malformed-pinned.log").read_text(),
                    "malformed package rejected for wrong reason")
        self.record("packed malformed but correctly pinned rejected")
        (packed / "a.pack").rename(packed / "lost-a.pack")
        shutil.copy2(packed_backup / "a.pack", packed / "a.pack")
        verify_file(packed / "a.pack", PACKED["a.pack"])
        with self.server("packed-restored-rollback", binary, config("a.pack")) as port:
            require(snapshot(port, PACK_ROUTES, markers) == first, "packed rollback differs")
        self.record("packed A restored and rollback HTTP identical", routes=len(first),
                    matches="packed_a")

        for release_id, pins in release_pins_by_id.items():
            verify_tree(sources / release_id, pins)
        for name, expected in PACKED.items():
            verify_file(packed_source / ("server" if name == "server" else "staged/" + name), expected)
        self.record("original source artifact hashes unchanged")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--run", required=True, help="new run directory name")
    args = parser.parse_args()
    require(args.run.startswith("run-") and args.run.isascii()
            and args.run.replace("-", "").isalnum(), "invalid run name")
    require(not OUTPUT.is_symlink(), "output root must not be a symlink")
    OUTPUT.mkdir(mode=0o700, exist_ok=True)
    require(OUTPUT.resolve() == OUTPUT, "unexpected output root")
    out = OUTPUT / args.run
    out.mkdir(mode=0o700)
    report = {"passed": False, "checks": [], "processes": []}
    try:
        with tempfile.TemporaryDirectory(prefix="scratch-", dir=out) as scratch:
            report["scratch"] = scratch
            Drill(out, Path(scratch), report).run()
        report["passed"] = True
    except (Exception, KeyboardInterrupt) as exc:
        report["error"] = str(exc) or type(exc).__name__
        print("FAIL", exc, flush=True)
    finally:
        report["scratch_removed"] = not Path(report.get("scratch", out)).exists()
        report["passed"] = report["passed"] and report["scratch_removed"]
        (out / "report.json").write_text(json.dumps(report, indent=2) + "\n")
    return 0 if report["passed"] else 1


if __name__ == "__main__":
    # Turn terminal interruption into normal unwinding so children are reaped.
    def interrupt(_signum, _frame):
        raise KeyboardInterrupt
    signal.signal(signal.SIGTERM, interrupt)
    raise SystemExit(main())

