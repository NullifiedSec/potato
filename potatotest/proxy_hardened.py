#!/usr/bin/env python3
"""Reference pre-rewrite ingress guard and loopback regression qualification."""
import argparse
import gzip
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import signal
import socket
import ssl
import subprocess
import sys
import tempfile
import time

# Reuse only read-only request/assertion helpers; never invoke the original main.
sys.dont_write_bytecode = True
from proxy_qualify import ROOT, HOST, CANONICAL, MODES, POLICY, baseline, digest, request, require

WORK = ROOT / ".build/worker-ingress"
ORIGINAL = ROOT / "potatotest/proxy_qualify.py"
PROXY = r'''
package main

import (
    "crypto/tls"
    "encoding/json"
    "fmt"
    "log"
    "net"
    "net/http"
    "net/http/httptrace"
    "net/http/httputil"
    "net/url"
    "os"
    "strings"
    "sync/atomic"
    "time"
)

type counters struct {
    attempts, writes, responses, rejected atomic.Uint64
}

type observedTransport struct {
    base http.RoundTripper
    counts *counters
}

func (t observedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
    t.counts.attempts.Add(1)
    trace := &httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) {
        if info.Err == nil { t.counts.writes.Add(1) }
    }}
    return t.base.RoundTrip(r.WithContext(httptrace.WithClientTrace(r.Context(), trace)))
}

// Inspect every Connection field before ReverseProxy strips nominated headers.
func prohibitedConnection(h http.Header) bool {
    for _, field := range h.Values("Connection") {
        for _, token := range strings.Split(field, ",") {
            switch strings.ToLower(strings.Trim(token, " \t")) {
            case "cookie", "authorization", "proxy-authorization":
                return true
            }
        }
    }
    return false
}

// These are local errors, not fabricated upstream responses. Keep them
// non-cacheable and preserve the privacy namespace for parsed paths.
func reject(w http.ResponseWriter, r *http.Request) {
    h := w.Header()
    mode := "standard"
    for _, candidate := range []string{"private", "strict"} {
        if r.URL.Path == "/" + candidate || strings.HasPrefix(r.URL.Path, "/" + candidate + "/") {
            mode = candidate
            h.Set("X-Robots-Tag", "noindex")
        }
    }
    h.Set("X-Privacy-Mode", mode)
    h.Set("Cache-Control", "no-store")
    h.Set("X-Content-Type-Options", "nosniff")
    h.Set("Referrer-Policy", "no-referrer")
    h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
    h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
    http.Error(w, "Invalid request", http.StatusBadRequest)
}

func guard(next http.Handler, c *counters) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        // ParseQuery reports malformed percent escapes and unescaped semicolons.
        // Discard partial values on error. Leave valid raw query bytes untouched.
        _, err := url.ParseQuery(r.URL.RawQuery)
        if prohibitedConnection(r.Header) || err != nil {
            c.rejected.Add(1)
            reject(w, r)
            return
        }
        next.ServeHTTP(w, r)
    })
}

func main() {
    target, err := url.Parse("http://" + os.Args[1])
    if err != nil { log.Fatal(err) }
    var c counters
    proxy := &httputil.ReverseProxy{
        Rewrite: func(r *httputil.ProxyRequest) {
            r.SetURL(target)
            // guard is the only entry to this proxy and has already parsed RawQuery
            // successfully with the same net/url grammar as the Go origin.
            // Restore only validated bytes: Go can reencode valid queries too.
            r.Out.URL.RawQuery = r.In.URL.RawQuery
            r.Out.Host = r.In.Host
            for _, key := range []string{"X-Real-IP", "CF-Connecting-IP", "True-Client-IP", "X-Forwarded-Port"} {
                r.Out.Header.Del(key)
            }
            r.SetXForwarded()
            if r.In.Header.Get("X-Qualification-Probe") == "forwarding" {
                log.Printf("forwarding for=%q host=%q proto=%q forwarded=%q real=%q cf=%q nominated=%q",
                    r.Out.Header.Get("X-Forwarded-For"), r.Out.Header.Get("X-Forwarded-Host"),
                    r.Out.Header.Get("X-Forwarded-Proto"), r.Out.Header.Get("Forwarded"),
                    r.Out.Header.Get("X-Real-IP"), r.Out.Header.Get("CF-Connecting-IP"),
                    r.Out.Header.Get("X-Qualification-Hop"))
            }
            if r.In.Header.Get("X-Qualification-Probe") == "query" {
                log.Printf("synthetic query preserved=%t", r.In.URL.RawQuery == r.Out.URL.RawQuery)
            }
        },
        Transport: observedTransport{base: &http.Transport{
            Proxy: nil, DisableCompression: true,
            DialContext: (&net.Dialer{Timeout: 2*time.Second}).DialContext,
            ResponseHeaderTimeout: 5*time.Second,
        }, counts: &c},
        ModifyResponse: func(r *http.Response) error {
            r.Header.Set("X-Qualification-Upstream-Sequence", fmt.Sprint(c.responses.Add(1)))
            return nil
        },
    }
    // Separate test-only control listener: never route client traffic through it.
    control, err := net.Listen("tcp", "127.0.0.1:0")
    if err != nil { log.Fatal(err) }
    stats := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if r.Method != http.MethodGet || r.URL.Path != "/stats" {
            http.NotFound(w, r)
            return
        }
        w.Header().Set("Content-Type", "application/json")
        _ = json.NewEncoder(w).Encode(map[string]uint64{
            "attempts": c.attempts.Load(), "writes": c.writes.Load(),
            "responses": c.responses.Load(), "rejected": c.rejected.Load(),
        })
    })
    go func() {
        log.Fatal((&http.Server{Handler: stats, ReadHeaderTimeout: 2*time.Second,
            ReadTimeout: 3*time.Second, WriteTimeout: 3*time.Second}).Serve(control))
    }()
    listener, err := net.Listen("tcp", "127.0.0.1:0")
    if err != nil { log.Fatal(err) }
    server := &http.Server{
        Handler: guard(proxy, &c), ReadHeaderTimeout: 3*time.Second,
        ReadTimeout: 5*time.Second, WriteTimeout: 5*time.Second,
        IdleTimeout: 5*time.Second, MaxHeaderBytes: 32<<10,
        TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12},
    }
    fmt.Printf("proxy=%s control=%s\n", listener.Addr(), control.Addr())
    log.Fatal(server.ServeTLS(listener, os.Args[2], os.Args[3]))
}
'''


def original_hashes():
    paths = [ORIGINAL, ROOT / "docs/PROXY-QUALIFICATION.md"]
    paths.extend(sorted(p for p in (ROOT / ".build/worker-proxy").rglob("*") if p.is_file()))
    return {str(p.relative_to(ROOT)): digest(p) for p in paths}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=ROOT / ".build/dialects-001/server")
    args = parser.parse_args()
    source = args.binary.resolve(strict=True)
    WORK.mkdir(mode=0o700, exist_ok=True)
    run = Path(tempfile.mkdtemp(prefix="run-", dir=WORK))
    print(f"Evidence: {run}", flush=True)
    report = {"scope": "generic hardened Go HTTP/1.1 ingress only",
              "checks": [], "cleanup": [], "source": str(source)}
    children, ports, sequences = [], {}, set()
    initial = original_hashes()
    report["original_artifacts_before"] = initial

    def check(name, test):
        item = {"name": name}
        try:
            item.update(status="pass", detail=test())
        except Exception as exc:
            item.update(status="fail", detail=f"{type(exc).__name__}: {exc}")
        report["checks"].append(item)
        print(f'{item["status"].upper()} {name}: {item["detail"]}', flush=True)

    def spawn(name, cmd):
        with (run / f"{name}.log").open("xb") as output:
            proc = subprocess.Popen(cmd, cwd=run, stdout=output, stderr=subprocess.STDOUT)
        children.append((name, proc))
        return proc

    def wait_log(proc, name, pattern):
        deadline = time.monotonic() + 12
        while time.monotonic() < deadline:
            require(proc.poll() is None, f"{name} exited {proc.returncode}")
            found = re.search(pattern, (run / f"{name}.log").read_text())
            if found:
                return found
            time.sleep(.05)
        raise RuntimeError(f"{name} startup timed out")

    def cleanup():
        for name, proc in reversed(children):
            forced = False
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=12)
                except subprocess.TimeoutExpired:
                    forced = True
                    proc.kill()
                    proc.wait(timeout=3)
            expected = 0 if name == "origin" else -signal.SIGTERM
            report["cleanup"].append({"name": name, "pid": proc.pid,
                                      "returncode": proc.returncode, "expected": expected,
                                      "forced": forced, "reaped": proc.poll() is not None,
                                      "proc_absent": not Path(f"/proc/{proc.pid}").exists()})
        for name, port in ports.items():
            with socket.socket() as sock:
                sock.settimeout(.5)
                closed = sock.connect_ex((HOST, port)) != 0
            report["cleanup"].append({"listener": name, "port": port, "closed": closed})
        children.clear()

    def interrupt(_signum, _frame):
        raise KeyboardInterrupt("qualification interrupted")

    old_term = signal.signal(signal.SIGTERM, interrupt)
    try:
        report["tools"] = {name: subprocess.check_output(cmd, text=True).strip() for name, cmd in (
            ("go", ["go", "version"]), ("openssl", ["openssl", "version"]), ("python", ["python3", "--version"]))}
        origin = run / "origin"
        shutil.copy2(source, origin)
        report["origin_sha256"] = digest(origin)
        require(digest(source) == report["origin_sha256"], "source changed during copy")
        with tempfile.TemporaryDirectory(prefix="scratch-", dir=run) as scratch_name:
            scratch = Path(scratch_name)
            try:
                proxy_source = run / "proxy.go"
                proxy_source.write_text(PROXY)
                subprocess.run(["gofmt", "-w", str(proxy_source)], check=True, timeout=10)
                env = os.environ.copy()
                env.update(GOCACHE=str(scratch / "cache"), GOPATH=str(scratch / "gopath"),
                           GOTMPDIR=str(scratch), GOENV="off", GO111MODULE="off", GOTOOLCHAIN="local",
                           GOPROXY="off", GOSUMDB="off", GOTELEMETRY="off", CGO_ENABLED="0")
                proxy_binary = run / "proxy"
                with (run / "build.log").open("xb") as output:
                    subprocess.run(["go", "build", "-trimpath", "-o", str(proxy_binary), str(proxy_source)],
                                   cwd=run, env=env, stdout=output, stderr=subprocess.STDOUT,
                                   check=True, timeout=180)
                cert, key = run / "cert.pem", scratch / "key.pem"
                with (run / "certificate.log").open("xb") as output:
                    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                                    "-keyout", str(key), "-out", str(cert), "-days", "1",
                                    "-subj", "/CN=loopback-ingress", "-addext", "subjectAltName=IP:127.0.0.1"],
                                   cwd=run, stdout=output, stderr=output, check=True, timeout=15)
                report["hashes"] = {p.name: digest(p) for p in (Path(__file__), proxy_source, proxy_binary, cert)}
                ctx = ssl.create_default_context(cafile=str(cert))
                with socket.socket() as sock:
                    sock.bind((HOST, 0))
                    ports["origin"] = sock.getsockname()[1]
                op = ports["origin"]
                config = run / "origin.json"
                config.write_text(json.dumps({"listen": f"{HOST}:{op}", "apiEnabled": True,
                                              "publicOrigin": CANONICAL}))
                proc = spawn("origin", [str(origin), "-config", str(config)])
                wait_log(proc, "origin", rf"address={HOST}:{op}\b")
                require(request(op, "/readyz")[0] == 200, "origin not ready")
                proc = spawn("proxy", [str(proxy_binary), f"{HOST}:{op}", str(cert), str(key)])
                match = wait_log(proc, "proxy", r"proxy=127\.0\.0\.1:(\d+) control=127\.0\.0\.1:(\d+)")
                ports.update(proxy=int(match[1]), control=int(match[2]))
                report["ports"] = dict(ports)
                pp, cp = ports["proxy"], ports["control"]

                def stats():
                    response = request(cp, "/stats")
                    require(response[0] == 200, f"stats unavailable: {response[0]}")
                    return json.loads(response[2])

                def fetch(path, headers=(), method="GET", body=None, rejected=False):
                    before = stats()
                    res = request(pp, path, headers, method, ctx, body)
                    after = stats()
                    delta = {k: after[k] - before[k] for k in before}
                    seq = res[1].get("X-Qualification-Upstream-Sequence")
                    if rejected:
                        require(delta == {"attempts": 0, "writes": 0, "responses": 0, "rejected": 1},
                                f"unexpected rejection delta: {delta}")
                        require(seq is None, "rejection has upstream sequence")
                    else:
                        require(delta == {"attempts": 1, "writes": 1, "responses": 1, "rejected": 0},
                                f"unexpected forwarding delta: {delta}")
                        require(seq == str(after["responses"]) and seq not in sequences, "upstream sequence invalid")
                        sequences.add(seq)
                    return res, delta

                def get(path, headers=(), method="GET", body=None):
                    return fetch(path, headers, method, body)[0]

                def reject_case(path, mode, headers=(), method="GET"):
                    response, delta = fetch(path, headers, method, rejected=True)
                    baseline(response, mode, 400)
                    require(response[1].get("Location") is None, "rejection redirected")
                    if method == "HEAD":
                        require(response[2] == b"", "HEAD rejection has body")
                    return {"status": response[0], "delta": delta}

                def tls_check(trust, hostname, succeeds):
                    with socket.create_connection((HOST, pp), timeout=5) as sock:
                        try:
                            with trust.wrap_socket(sock, server_hostname=hostname) as conn:
                                require(succeeds, "invalid certificate accepted")
                                return {"version": conn.version(), "cipher": conn.cipher()[0],
                                        "san": conn.getpeercert()["subjectAltName"]}
                        except ssl.SSLCertVerificationError as exc:
                            require(not succeeds, str(exc))
                            return exc.verify_message

                check("tls-trusted", lambda: tls_check(ctx, HOST, True))
                check("tls-untrusted", lambda: tls_check(ssl.create_default_context(), HOST, False))
                check("tls-hostname-mismatch", lambda: tls_check(ctx, "wrong.invalid", False))
                check("readiness-positive-counter-control", lambda: baseline(get("/readyz"), "standard").decode())
                article = "/en/blog/engine-fixture"
                css = {}
                for mode, prefix in MODES.items():
                    for profile in ("terminal", "lightweight", "enhanced"):
                        def representation():
                            path = prefix + article + "?view=" + profile
                            response = get(path)
                            body = baseline(response, mode)
                            direct = request(op, path)
                            require(body == direct[2], "proxy changed body")
                            for key in (*POLICY, "Content-Security-Policy", "Cache-Control",
                                        "X-Privacy-Mode", "X-Robots-Tag", "Link"):
                                require(response[1].get_all(key) == direct[1].get_all(key), f"changed {key}")
                            require(response[1].get("X-Presentation") == profile, "wrong profile")
                            require(f'href="{prefix}/en/blog"'.encode() in body, "navigation escaped")
                            if profile != "terminal":
                                match = re.search(rb'href="([^"]+/base\.css)"', body)
                                require(match is not None, "CSS missing")
                                css[mode] = match[1].decode()
                                require(css[mode].startswith(prefix + "/assets/"), "CSS escaped")
                                require(f'src="{prefix}{article}/assets/'.encode() in body, "media escaped")
                            return hashlib.sha256(body).hexdigest()
                        check(f"privacy-{mode}-{profile}", representation)
                    for route, status in (("/api/v1/locales", 200), ("/en/search?q=markdown", 200),
                                          ("/en/blog/draft-fixture", 404), ("/debug/pprof/", 404)):
                        check(f"policy-{mode}-{route}", lambda: len(baseline(get(prefix + route), mode, status)))
                    if prefix:
                        def redirect():
                            response = get(prefix)
                            baseline(response, mode, 308)
                            require(response[1].get("Location") == prefix + "/", "redirect escaped")
                            return response[1].get("Location")
                        check(f"redirect-{mode}", redirect)

                spoof = [("Host", "host-spoof.invalid"), ("Forwarded", "for=203.0.113.1;host=forwarded-spoof.invalid"),
                         ("X-Forwarded-For", "203.0.113.2"), ("X-Forwarded-Host", "forwarded-spoof.invalid"),
                         ("X-Forwarded-Proto", "http"), ("X-Real-IP", "203.0.113.3"),
                         ("CF-Connecting-IP", "203.0.113.4"), ("X-Qualification-Probe", "forwarding"),
                         ("Connection", "close, X-Qualification-Hop"), ("X-Qualification-Hop", "fixture")]

                def forwarding():
                    response = get(article + "?view=enhanced", spoof)
                    body = baseline(response, "standard")
                    links = response[1].get("Link", "")
                    require(CANONICAL + article in links, "canonical origin absent")
                    require(not any(x in body + links.encode() for x in (b"host-spoof.invalid", b"forwarded-spoof.invalid")),
                            "host injection")
                    expected = 'forwarding for="127.0.0.1" host="host-spoof.invalid" proto="https" forwarded="" real="" cf="" nominated=""'
                    require(expected in (run / "proxy.log").read_text(), "forwarding or benign hop stripping differs")
                    return links
                check("forwarding-spoof-and-benign-hop-stripping", forwarding)

                for mode, prefix in MODES.items():
                    if mode not in css:
                        raise RuntimeError(f"CSS prerequisite failed for {mode}")
                    path = css[mode]
                    def cache():
                        plain = get(path)
                        if mode == "strict":
                            baseline(plain, mode)
                            baseline(get(path, [("If-None-Match", "*")]), mode)
                            return "strict no-store"
                        body = baseline(plain, mode, no_store=False)
                        tag = plain[1].get("ETag")
                        require(tag and plain[1].get("Cache-Control") == "private, max-age=31536000, immutable",
                                "private immutable policy missing")
                        gz = get(path, [("Accept-Encoding", "gzip")])
                        baseline(gz, mode, no_store=False)
                        require(gz[1].get("Content-Encoding") == "gzip" and gzip.decompress(gz[2]) == body, "gzip mismatch")
                        require(gz[1].get("ETag") not in (None, tag), "encoding ETag collision")
                        require("accept-encoding" in gz[1].get("Vary", "").lower(), "Vary absent")
                        for method in ("GET", "HEAD"):
                            cond = get(path, [("If-None-Match", "W/" + tag)], method)
                            baseline(cond, mode, 304, no_store=False)
                            require(cond[2] == b"" and cond[1].get("ETag") == tag, "conditional failed")
                        require(get(path, [("Accept-Encoding", "gzip"), ("If-None-Match", tag)])[0] == 200,
                                "cross-encoding 304")
                        baseline(get(path, [("If-Match", '"wrong"')]), mode, 412)
                        baseline(get(path, [("Accept-Encoding", "*;q=0")]), mode, 406)
                        require(baseline(get(css["strict"], [("If-None-Match", tag)]), "strict") == body,
                                "strict cross-mode validator")
                        return tag
                    check(f"cache-conditional-{mode}", cache)
                    validator = get(path)[1].get("ETag") or "*"
                    for key, value in (("Cookie", "test=fixture"), ("Authorization", "Bearer fixture")):
                        for style, fields in (
                            ("ordinary", [(key, value)]),
                            ("empty", [(key, "")]),
                            ("repeated", [(key, ""), (key.lower(), value)]),
                            ("benign-connection", [(key, value), ("Connection", "close, X-Cookie-Extra"),
                                                   ("X-Cookie-Extra", "fixture")]),
                        ):
                            check(f"credential-pass-{mode}-{key}-{style}",
                                  lambda: len(baseline(get(path, fields + [("If-None-Match", validator)]), mode)))
                        for style, fields in (
                            ("canonical", [("Connection", key)]),
                            ("lowercase", [("connection", key.lower())]),
                            ("mixed-list", [("Connection", "close, \t" + key.swapcase() + " \t")]),
                            ("repeated-last", [("Connection", "close"), ("connection", key.lower())]),
                            ("repeated-first", [("Connection", key.upper()), ("Connection", "close")]),
                            ("absent-credential", [("Connection", key)]),
                        ):
                            credential = [] if style == "absent-credential" else [(key, value)]
                            def nomination():
                                headers = credential + fields + [("If-None-Match", validator)]
                                if style in ("canonical", "lowercase"):
                                    baseline(request(op, path, headers), mode)
                                return reject_case(path, mode, headers)
                            check(f"nomination-{mode}-{key}-{style}", nomination)
                    check(f"nomination-{mode}-proxy-authorization",
                          lambda: reject_case(path, mode, [("Connection", "pRoXy-AuThOrIzAtIoN")]))
                    check(f"nomination-{mode}-head",
                          lambda: reject_case(path, mode, [("Connection", "cookie")], "HEAD"))

                    for query in ("q=%zz", "q=one;two", "q=%", "q=%2", "q=valid&other=%GG",
                                  "q=valid&other=a;b"):
                        def malformed():
                            target = prefix + "/en/search?" + query
                            baseline(request(op, target), mode, 400)
                            return reject_case(target, mode)
                        check(f"malformed-query-{mode}-{query}", malformed)
                    check(f"malformed-query-{mode}-ignored-route",
                          lambda: reject_case(prefix + article + "?ignored=%zz", mode))
                    for query in ("q=markdown", "q=one%3Btwo", "q=a%26b%3Dc", "q=%25",
                                  "q=a+b", "q=%E0%A6%AC", "q=", "q=markdown&view=terminal",
                                  "q=markdown&other=x&other=y"):
                        def valid():
                            target = prefix + "/en/search?" + query
                            response = get(target, [("X-Qualification-Probe", "query")])
                            body = baseline(response, mode)
                            direct = request(op, target)
                            require(direct[0] == 200 and body == direct[2], "valid query changed")
                            require((run / "proxy.log").read_text().splitlines()[-1].endswith("synthetic query preserved=true"),
                                    "raw query changed")
                            return len(body)
                        check(f"valid-query-{mode}-{query}", valid)
                    # Query grammar is not application semantics: duplicates and
                    # invalid decoded UTF-8 remain origin-side validation.
                    for query in ("q=one&q=two", "q=%FF"):
                        check(f"origin-query-validation-{mode}-{query}",
                              lambda: len(baseline(get(prefix + "/en/search?" + query), mode, 400)))
                    check(f"alias-{mode}", lambda: len(baseline(get(prefix + "/assets/base.css", [("If-None-Match", "*")]), mode)))
                    for suffix in ("/%25", "/%00", "/%2e%2e/", "/a%5Cb", "//en/blog", "/%65n/blog", "/../en/blog", "/%E2%98%83"):
                        def bad_path():
                            response = get(prefix + suffix)
                            baseline(response, mode, 400)
                            require(response[1].get("Location") is None, "malformed path redirected")
                            return response[0]
                        check(f"path-{mode}-{suffix}", bad_path)
                    check(f"target-limit-{mode}", lambda: len(baseline(get(prefix + "/en/search?q=" + "a"*4100), mode, 414)))

                def raw_parser(payload, status):
                    before = stats()
                    with socket.create_connection((HOST, pp), timeout=5) as sock:
                        with ctx.wrap_socket(sock, server_hostname=HOST) as conn:
                            conn.sendall(payload)
                            with conn.makefile("rb") as reader:
                                line = reader.readline(1024).decode("ascii", "replace").strip()
                    require(line.split()[1:2] == [str(status)], line)
                    require(stats() == before, "parser rejection reached guard or transport")
                    return line

                for label, payload, status in (
                    ("conflicting-length", b"GET / HTTP/1.1\r\nHost: example.test\r\nContent-Length: 1\r\nContent-Length: 2\r\n\r\n", 400),
                    ("invalid-header", b"GET /strict/ HTTP/1.1\r\nHost: example.test\r\nBad Header: x\r\n\r\n", 400),
                    ("invalid-path-escape", b"GET /strict/%zz HTTP/1.1\r\nHost: example.test\r\n\r\n", 400),
                    ("oversize-header", b"GET / HTTP/1.1\r\nHost: example.test\r\nX-Large: " + b"x"*40000 + b"\r\n\r\n", 431),
                ):
                    check(f"parser-{label}", lambda: raw_parser(payload, status))
                check("body-rejection", lambda: len(baseline(get("/strict/api/v1/locales", method="POST", body=b"fixture"), "strict", 400)))
                check("readiness-final", lambda: baseline(get("/readyz"), "standard").decode())
                report["hsts_present"] = get("/")[1].get("Strict-Transport-Security") is not None
                report["final_counters"] = stats()
                report["unique_upstream_sequences"] = len(sequences)
                check("counter-reconciliation", lambda: require(
                    report["final_counters"]["attempts"] == report["final_counters"]["writes"]
                    == report["final_counters"]["responses"] == len(sequences), "upstream counters differ"))
            finally:
                cleanup()
    except (Exception, KeyboardInterrupt) as exc:
        report["fatal"] = f"{type(exc).__name__}: {exc}"
        print(report["fatal"], flush=True)
    finally:
        if children:
            cleanup()
        signal.signal(signal.SIGTERM, old_term)
        report["original_artifacts_after"] = original_hashes()
        report["original_artifacts_unchanged"] = initial == report["original_artifacts_after"]
        report["origin_source_unchanged"] = digest(source) == report.get("origin_sha256")
        report["scratch_removed"] = not any(run.glob("scratch-*"))
        report["counts"] = {s: sum(c["status"] == s for c in report["checks"]) for s in ("pass", "fail")}
        report["passed"] = (bool(report["checks"]) and not report["counts"]["fail"] and "fatal" not in report
                            and report["original_artifacts_unchanged"] and report["origin_source_unchanged"]
                            and report["scratch_removed"] and all(
                                c["reaped"] and c["proc_absent"] and not c["forced"] and c["returncode"] == c["expected"]
                                if "pid" in c else c["closed"] for c in report["cleanup"]))
        (run / "report.json").write_text(json.dumps(report, indent=2) + "\n")
        print(json.dumps({k: report.get(k) for k in ("counts", "passed", "final_counters", "cleanup",
                                                    "original_artifacts_unchanged", "scratch_removed")}), flush=True)
    return 0 if report["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
