#!/usr/bin/env python3
"""Isolated TLS/reverse-proxy qualification against an existing origin binary."""
import argparse
import gzip
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import shutil
import signal
import socket
import ssl
import subprocess
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]
WORK = ROOT / ".build/worker-proxy"
HOST = "127.0.0.1"
CANONICAL = "https://example.test"
MODES = {"standard": "", "private": "/private", "strict": "/strict"}
POLICY = {
    "X-Content-Type-Options": "nosniff",
    "Referrer-Policy": "no-referrer",
    "Permissions-Policy": "camera=(), microphone=(), geolocation=()",
}
# Rewrite uses Go's standard reverse proxy, not a Caddy emulator. The upstream
# sequence is test instrumentation, so repeated requests prove traversal.
PROXY = r'''
package main

import (
    "crypto/tls"
    "fmt"
    "log"
    "net"
    "net/http"
    "net/http/httputil"
    "net/url"
    "os"
    "sync/atomic"
    "time"
)

func main() {
    target, err := url.Parse("http://" + os.Args[1])
    if err != nil { log.Fatal(err) }
    var sequence atomic.Uint64
    proxy := &httputil.ReverseProxy{
        Rewrite: func(r *httputil.ProxyRequest) {
            r.SetURL(target)
            // Preserve incoming Host to actually exercise origin host distrust.
            r.Out.Host = r.In.Host
            for _, key := range []string{"X-Real-IP", "CF-Connecting-IP", "True-Client-IP", "X-Forwarded-Port"} {
                r.Out.Header.Del(key)
            }
            r.SetXForwarded()
            if r.In.Header.Get("X-Qualification-Probe") == "forwarding" {
                log.Printf("forwarding for=%q host=%q proto=%q forwarded=%q real=%q cf=%q",
                    r.Out.Header.Get("X-Forwarded-For"), r.Out.Header.Get("X-Forwarded-Host"),
                    r.Out.Header.Get("X-Forwarded-Proto"), r.Out.Header.Get("Forwarded"),
                    r.Out.Header.Get("X-Real-IP"), r.Out.Header.Get("CF-Connecting-IP"))
            }
        },
        Transport: &http.Transport{
            Proxy: nil, DisableCompression: true,
            DialContext: (&net.Dialer{Timeout: 2*time.Second}).DialContext,
            ResponseHeaderTimeout: 5*time.Second,
        },
        ModifyResponse: func(r *http.Response) error {
            r.Header.Set("X-Qualification-Upstream-Sequence", fmt.Sprint(sequence.Add(1)))
            return nil
        },
    }
    listener, err := net.Listen("tcp", "127.0.0.1:0")
    if err != nil { log.Fatal(err) }
    server := &http.Server{
        Handler: proxy, ReadHeaderTimeout: 3*time.Second,
        ReadTimeout: 5*time.Second, WriteTimeout: 5*time.Second,
        IdleTimeout: 5*time.Second, MaxHeaderBytes: 32<<10,
        TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12},
    }
    fmt.Println(listener.Addr())
    log.Fatal(server.ServeTLS(listener, os.Args[2], os.Args[3]))
}
'''


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def request(port, path, headers=(), method="GET", context=None, body=None):
    conn = (http.client.HTTPSConnection(HOST, port, timeout=5, context=context)
            if context else http.client.HTTPConnection(HOST, port, timeout=5))
    try:
        conn.putrequest(method, path, skip_host=True, skip_accept_encoding=True)
        if not any(k.lower() == "host" for k, _ in headers):
            conn.putheader("Host", "example.test")
        if not any(k.lower() == "accept-encoding" for k, _ in headers):
            conn.putheader("Accept-Encoding", "identity")
        for key, value in headers:
            conn.putheader(key, value)
        if body is not None:
            conn.putheader("Content-Length", str(len(body)))
        conn.endheaders(body)
        res = conn.getresponse()
        return res.status, res.headers, res.read()
    finally:
        conn.close()


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def baseline(response, mode, status=200, no_store=True):
    code, headers, body = response
    require(code == status, f"status {code}, expected {status}")
    require(headers.get("X-Privacy-Mode") == mode, "wrong privacy mode")
    if no_store:
        require(headers.get("Cache-Control") == "no-store", "missing no-store")
        require(headers.get("ETag") is None, "unexpected validator")
    require(headers.get("Set-Cookie") is None, "unexpected cookie")
    if mode != "standard":
        require(headers.get("X-Robots-Tag") == "noindex", "missing noindex")
    for key, expected in POLICY.items():
        require(headers.get(key) == expected, f"missing/changed {key}")
    csp = headers.get("Content-Security-Policy", "")
    require("default-src 'none'" in csp and "frame-ancestors 'none'" in csp
            and "base-uri 'none'" in csp, "CSP weakened")
    return body


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=ROOT / ".build/dialects-001/server")
    args = parser.parse_args()
    source = args.binary.resolve(strict=True)
    require(source.is_file(), "origin binary must be a file")
    WORK.mkdir(mode=0o700, exist_ok=True)
    run = Path(tempfile.mkdtemp(prefix="run-", dir=WORK))
    print(f"Evidence: {run}", flush=True)
    report = {"scope": "generic Go HTTP/1.1 TLS proxy; not Caddy or Cloudflare",
              "source": str(source), "checks": [], "cleanup": [], "ports": {}}
    processes = []
    ports = []
    sequence = set()

    def check(name, action):
        result = {"name": name}
        try:
            detail = action()
            result.update(status="pass", detail=detail)
        except Exception as exc:
            result.update(status="fail", detail=f"{type(exc).__name__}: {exc}")
        report["checks"].append(result)
        print(f'{result["status"].upper()} {name}: {result["detail"]}', flush=True)

    def spawn(name, command):
        with (run / f"{name}.log").open("xb") as output:
            proc = subprocess.Popen(command, cwd=run, stdout=output, stderr=subprocess.STDOUT)
        processes.append((name, proc))
        return proc

    def wait_log(proc, name, pattern):
        deadline = time.monotonic() + 12
        while time.monotonic() < deadline:
            require(proc.poll() is None, f"{name} exited {proc.returncode}")
            match = re.search(pattern, (run / f"{name}.log").read_text())
            if match:
                return match
            time.sleep(.05)
        raise RuntimeError(f"{name} startup timed out")

    def stop_all():
        for name, proc in reversed(processes):
            forced = False
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=12)
                except subprocess.TimeoutExpired:
                    forced = True
                    proc.kill()
                    proc.wait(timeout=3)
            report["cleanup"].append({"name": name, "pid": proc.pid,
                                      "returncode": proc.returncode, "forced": forced,
                                      "reaped": proc.poll() is not None})
        for port in ports:
            with socket.socket() as sock:
                sock.settimeout(.5)
                closed = sock.connect_ex((HOST, port)) != 0
            report["cleanup"].append({"port": port, "closed": closed})

    def interrupt(_signum, _frame):
        raise KeyboardInterrupt("qualification interrupted")

    old_term = signal.signal(signal.SIGTERM, interrupt)
    try:
        report["tools"] = {tool: subprocess.check_output(command, text=True).strip()
                           for tool, command in {
                               "go": ["go", "version"], "openssl": ["openssl", "version"],
                               "python": ["python3", "--version"]}.items()}
        binary = run / "origin"
        shutil.copy2(source, binary)
        report["origin_sha256"] = digest(binary)
        require(digest(source) == report["origin_sha256"], "source changed during copy")
        with tempfile.TemporaryDirectory(prefix="scratch-", dir=run) as scratch_name:
            scratch = Path(scratch_name)
            try:
                proxy_source = run / "proxy.go"
                proxy_source.write_text(PROXY)
                subprocess.run(["gofmt", "-w", str(proxy_source)], check=True, timeout=10)
                env = os.environ.copy()
                env.update(GOCACHE=str(scratch / "cache"), GOPATH=str(scratch / "gopath"),
                           GOTMPDIR=str(scratch), GOENV="off", GO111MODULE="off",
                           GOTOOLCHAIN="local", GOPROXY="off", GOSUMDB="off",
                           GOTELEMETRY="off", CGO_ENABLED="0")
                proxy_binary = run / "proxy"
                with (run / "build.log").open("xb") as output:
                    subprocess.run(["go", "build", "-trimpath", "-o", str(proxy_binary),
                                    str(proxy_source)], cwd=run, env=env, stdout=output,
                                   stderr=subprocess.STDOUT, check=True, timeout=180)
                report["proxy_sha256"] = digest(proxy_binary)
                key, cert = scratch / "key.pem", run / "cert.pem"
                with (run / "certificate.log").open("xb") as output:
                    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048",
                                    "-nodes", "-keyout", str(key), "-out", str(cert),
                                    "-days", "1", "-subj", "/CN=loopback-qualification",
                                    "-addext", "subjectAltName=IP:127.0.0.1"],
                                   cwd=run, check=True, timeout=15, stdout=output, stderr=output)
                report["certificate_sha256"] = digest(cert)
                context = ssl.create_default_context(cafile=str(cert))
                with socket.socket() as sock:
                    sock.bind((HOST, 0))
                    origin_port = sock.getsockname()[1]
                ports.append(origin_port)
                config = run / "origin.json"
                config.write_text(json.dumps({"listen": f"{HOST}:{origin_port}",
                                              "apiEnabled": True, "publicOrigin": CANONICAL}))
                origin = spawn("origin", [str(binary), "-config", str(config)])
                wait_log(origin, "origin", rf"address={HOST}:{origin_port}\b")
                require(request(origin_port, "/readyz")[0] == 200, "origin not ready")
                proxy = spawn("proxy", [str(proxy_binary), f"{HOST}:{origin_port}", str(cert), str(key)])
                proxy_port = int(wait_log(proxy, "proxy", r"(?m)^127\.0\.0\.1:(\d+)$").group(1))
                ports.append(proxy_port)
                report["ports"] = {"origin": origin_port, "proxy": proxy_port}

                def get(path, headers=(), method="GET", body=None):
                    response = request(proxy_port, path, headers, method, context, body)
                    value = response[1].get("X-Qualification-Upstream-Sequence")
                    require(value is not None and value not in sequence, "no fresh upstream response")
                    sequence.add(value)
                    return response

                def tls_ok():
                    with socket.create_connection((HOST, proxy_port), timeout=5) as sock:
                        with context.wrap_socket(sock, server_hostname=HOST) as conn:
                            require(conn.version() in ("TLSv1.2", "TLSv1.3"), "unexpected TLS")
                            return {"version": conn.version(), "cipher": conn.cipher()[0],
                                    "san": conn.getpeercert()["subjectAltName"]}

                def tls_rejected(ctx, hostname):
                    with socket.create_connection((HOST, proxy_port), timeout=5) as sock:
                        try:
                            with ctx.wrap_socket(sock, server_hostname=hostname):
                                raise AssertionError("invalid certificate accepted")
                        except ssl.SSLCertVerificationError as exc:
                            return exc.verify_message

                check("tls-trusted-ip-san", tls_ok)
                check("tls-untrusted-certificate", lambda: tls_rejected(ssl.create_default_context(), HOST))
                check("tls-hostname-mismatch", lambda: tls_rejected(context, "wrong.invalid"))
                check("tls-readiness", lambda: baseline(get("/readyz"), "standard").decode())
                css_paths = {}
                article = "/en/blog/engine-fixture"
                for mode, prefix in MODES.items():
                    for profile in ("terminal", "lightweight", "enhanced"):
                        def representation():
                            path = prefix + article + "?view=" + profile
                            response = get(path)
                            body = baseline(response, mode)
                            require(response[1].get("X-Presentation") == profile, "wrong profile")
                            require(f'href="{prefix}/en/blog"'.encode() in body, "navigation namespace escaped")
                            direct = request(origin_port, path)
                            require(body == direct[2], "proxy changed representation bytes")
                            for key in (*POLICY, "Content-Security-Policy", "Cache-Control",
                                        "X-Privacy-Mode", "X-Robots-Tag", "Link"):
                                require(response[1].get_all(key) == direct[1].get_all(key),
                                        f"proxy changed {key}")
                            if profile != "terminal":
                                match = re.search(rb'href="([^"]+/base\.css)"', body)
                                require(match is not None, "fingerprinted CSS not found")
                                css = match.group(1).decode()
                                require(css.startswith(prefix + "/assets/"), "CSS namespace escaped")
                                css_paths[mode] = css
                                require(f'src="{prefix}{article}/assets/'.encode() in body, "media namespace escaped")
                            return {"bytes": len(body), "sha256": hashlib.sha256(body).hexdigest()}
                        check(f"privacy-{mode}-{profile}", representation)

                    for path in ("/api/v1/locales", "/en/search?q=markdown", "/en/blog/draft-fixture", "/debug/pprof/"):
                        expected = 404 if path.endswith("draft-fixture") or path.endswith("pprof/") else 200
                        check(f"policy-{mode}-{path}", lambda: len(baseline(get(prefix + path), mode, expected)))
                    if prefix:
                        def redirect():
                            response = get(prefix)
                            baseline(response, mode, 308)
                            require(response[1].get("Location") == prefix + "/", "redirect escaped namespace")
                            return response[1].get("Location")
                        check(f"redirect-{mode}", redirect)

                spoof = [("Host", "host-spoof.invalid"), ("Forwarded", "for=203.0.113.1;host=forwarded-spoof.invalid;proto=http"),
                         ("X-Forwarded-For", "203.0.113.2"), ("X-Forwarded-Host", "forwarded-spoof.invalid"),
                         ("X-Forwarded-Proto", "http"), ("X-Real-IP", "203.0.113.3"),
                         ("CF-Connecting-IP", "203.0.113.4"), ("X-Qualification-Probe", "forwarding")]

                def forwarding(via_proxy):
                    fetch = get if via_proxy else lambda path, headers: request(origin_port, path, headers)
                    response = fetch(article + "?view=enhanced", spoof)
                    body = baseline(response, "standard")
                    links = response[1].get("Link", "")
                    require(CANONICAL + article in links, "canonical origin absent")
                    require(not any(x in body + links.encode() for x in (b"host-spoof.invalid", b"forwarded-spoof.invalid")), "host injection")
                    if via_proxy:
                        log = (run / "proxy.log").read_text()
                        expected = 'forwarding for="127.0.0.1" host="host-spoof.invalid" proto="https" forwarded="" real="" cf=""'
                        require(expected in log, "fixture forwarding rewrite differs")
                    return links

                check("forwarding-direct-origin-distrust", lambda: forwarding(False))
                check("forwarding-proxy-rewrite-and-origin-distrust", lambda: forwarding(True))

                for mode in ("standard", "private"):
                    def cache_matrix():
                        path = css_paths[mode]
                        identity = get(path)
                        plain = baseline(identity, mode, no_store=False)
                        tag = identity[1].get("ETag")
                        require(tag and "private" in identity[1].get("Cache-Control", "")
                                and "public" not in identity[1].get("Cache-Control", ""), "not private cache")
                        encoded = get(path, [("Accept-Encoding", "gzip")])
                        baseline(encoded, mode, no_store=False)
                        require(encoded[1].get("Content-Encoding") == "gzip" and gzip.decompress(encoded[2]) == plain,
                                "gzip representation changed")
                        require(encoded[1].get("ETag") not in (None, tag), "encoding validator collision")
                        require("accept-encoding" in encoded[1].get("Vary", "").lower(), "Vary missing")
                        for method in ("GET", "HEAD"):
                            conditional = get(path, [("If-None-Match", "W/" + tag)], method)
                            require(conditional[0] == 304 and conditional[2] == b"" and conditional[1].get("ETag") == tag, "conditional failed")
                            baseline(conditional, mode, 304, no_store=False)
                        require(get(path, [("Accept-Encoding", "gzip"), ("If-None-Match", tag)])[0] == 200, "cross-encoding 304")
                        baseline(get(path, [("If-Match", '"wrong"')]), mode, 412)
                        baseline(get(path, [("Accept-Encoding", "*;q=0")]), mode, 406)
                        strict = get(css_paths["strict"], [("If-None-Match", tag)])
                        require(baseline(strict, "strict") == plain, "strict CSS changed")
                        return {"etag": tag, "gzip_etag": encoded[1].get("ETag")}
                    check(f"cache-conditional-{mode}", cache_matrix)

                    for name, credential in (
                        ("cookie", [("Cookie", "test=fixture")]),
                        ("authorization", [("Authorization", "Bearer fixture")]),
                        ("empty-cookie", [("Cookie", "")]),
                        ("empty-authorization", [("Authorization", "")]),
                        ("repeated-cookie", [("Cookie", ""), ("Cookie", "test=fixture")]),
                        ("repeated-authorization", [("Authorization", ""), ("Authorization", "Bearer fixture")]),
                    ):
                        def credential_bypass():
                            path = css_paths[mode]
                            tag = get(path)[1].get("ETag")
                            require(tag is not None, "baseline ETag missing")
                            response = get(path, credential + [("If-None-Match", tag)])
                            baseline(response, mode)
                            return response[1].get("Cache-Control")
                        check(f"credential-{mode}-{name}", credential_bypass)

                # The proxy may strip nominated end-to-end credentials as hop-by-hop
                # before the origin evaluates its cache policy.
                for mode in ("standard", "private"):
                    for key, value in (("Cookie", "test=fixture"),
                                       ("Authorization", "Bearer fixture")):
                        def nominated_credential():
                            path = css_paths[mode]
                            tag = get(path)[1].get("ETag")
                            headers = [(key, value), ("Connection", key), ("If-None-Match", tag)]
                            direct = request(origin_port, path, headers)
                            baseline(direct, mode)
                            proxied = get(path, headers)
                            code, h, _ = proxied
                            safe = code in (400, 403) or (code == 200 and h.get("Cache-Control") == "no-store"
                                                          and h.get("ETag") is None)
                            require(safe, f"direct=200/no-store; proxy={code}/{h.get('Cache-Control')}; ETag={h.get('ETag')}")
                            return {"direct": direct[0], "proxy": code}
                        check(f"connection-nominated-{mode}-{key.lower()}", nominated_credential)

                for mode, prefix in MODES.items():
                    for query in ("q=%zz", "q=one;two"):
                        def malformed_query():
                            path = prefix + "/en/search?" + query
                            direct = request(origin_port, path)
                            baseline(direct, mode, 400)
                            proxied = get(path)
                            require(proxied[0] == 400, f"direct=400; proxy={proxied[0]} (query normalized before origin)")
                            baseline(proxied, mode, 400)
                            return proxied[0]
                        check(f"query-normalization-{mode}-{query}", malformed_query)

                for mode, prefix in MODES.items():
                    for alias in ("/assets/base.css",):
                        check(f"alias-no-store-{mode}", lambda: len(baseline(get(prefix + alias, [("If-None-Match", "*")]), mode)))
                    for suffix in ("/%25", "/%00", "/%2e%2e/", "/a%5Cb", "//en/blog", "/%65n/blog", "/../en/blog", "/%E2%98%83"):
                        def malformed():
                            response = get(prefix + suffix)
                            baseline(response, mode, 400)
                            require(response[1].get("Location") is None, "malformed path redirected")
                            return response[0]
                        check(f"normalize-{mode}-{suffix}", malformed)
                    check(f"target-limit-{mode}", lambda: len(baseline(get(prefix + "/en/search?q=" + "a"*4100), mode, 414)))

                def raw_tls(payload, expected):
                    with socket.create_connection((HOST, proxy_port), timeout=5) as sock:
                        with context.wrap_socket(sock, server_hostname=HOST) as conn:
                            conn.sendall(payload)
                            with conn.makefile("rb") as reader:
                                line = reader.readline(1024).decode("ascii", "replace").strip()
                    require(line.split()[1:2] == [str(expected)], f"raw status: {line}")
                    return line

                for label, payload, expected in (
                    ("conflicting-length", b"GET / HTTP/1.1\r\nHost: example.test\r\nContent-Length: 1\r\nContent-Length: 2\r\n\r\n", 400),
                    ("invalid-header", b"GET /strict/ HTTP/1.1\r\nHost: example.test\r\nBad Header: x\r\n\r\n", 400),
                    ("invalid-escape", b"GET /strict/%zz HTTP/1.1\r\nHost: example.test\r\n\r\n", 400),
                    ("oversize-header", b"GET / HTTP/1.1\r\nHost: example.test\r\nX-Large: " + b"x"*40000 + b"\r\n\r\n", 431),
                ):
                    check(f"raw-parser-{label}", lambda: raw_tls(payload, expected))

                check("body-rejection", lambda: len(baseline(get("/strict/api/v1/locales", method="POST", body=b"fixture"), "strict", 400)))
                check("readiness-after-rejections", lambda: baseline(get("/readyz"), "standard").decode())
                report["hsts_present"] = get("/")[1].get("Strict-Transport-Security") is not None
                report["unique_upstream_responses"] = len(sequence)
                report["origin_source_unchanged"] = digest(source) == report["origin_sha256"]
                report["harness_sha256"] = digest(Path(__file__))
                report["proxy_source_sha256"] = digest(proxy_source)
            finally:
                stop_all()
                processes.clear()
                ports.clear()
    except (Exception, KeyboardInterrupt) as exc:
        report["fatal"] = f"{type(exc).__name__}: {exc}"
        print(report["fatal"], flush=True)
    finally:
        if processes:
            stop_all()
        signal.signal(signal.SIGTERM, old_term)
        report["counts"] = {status: sum(c["status"] == status for c in report["checks"])
                            for status in ("pass", "fail")}
        report["passed"] = (bool(report["checks"]) and not report["counts"]["fail"]
                            and "fatal" not in report and report.get("origin_source_unchanged")
                            and all(c.get("reaped", c.get("closed", False)) and not c.get("forced", False)
                                    for c in report["cleanup"]))
        (run / "report.json").write_text(json.dumps(report, indent=2) + "\n")
        print(json.dumps({"counts": report["counts"], "passed": report["passed"],
                          "cleanup": report["cleanup"]}), flush=True)
    return 0 if report["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
