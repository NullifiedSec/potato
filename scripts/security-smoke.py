#!/usr/bin/env python3
"""Bounded security smoke test of the local engine only; no external traffic."""
import http.client
import json
import pathlib
import socket
import subprocess
import tempfile
import time

P = pathlib.Path

def main():
    with tempfile.TemporaryDirectory(prefix="security-smoke-", dir=".build") as tmp:
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        config = P(tmp) / "config.json"
        config.write_text(json.dumps({"listen": f"127.0.0.1:{port}", "apiEnabled": True,
                                      "publicOrigin": "https://example.test"}))
        proc = subprocess.Popen(["./bin/site", "-config", str(config)],
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        clients = []

        def get(path):
            conn = http.client.HTTPConnection("127.0.0.1", port, timeout=2)
            try:
                conn.request("GET", path)
                res = conn.getresponse()
                return res.status, res.headers, res.read()
            finally:
                conn.close()

        def raw(request):
            with socket.create_connection(("127.0.0.1", port), timeout=2) as conn:
                conn.sendall(request)
                return conn.recv(4096)

        try:
            for _ in range(50):
                try:
                    if get("/readyz")[0] == 200:
                        break
                except OSError:
                    pass
                time.sleep(.05)
            else:
                raise RuntimeError("startup failed")
            checks = 0
            for prefix in ("", "/private", "/strict"):
                for route in ("/en/blog/draft-fixture", "/en/blog/scheduled-fixture",
                              "/api/v1/en/articles/draft-fixture", "/api/v1/en/articles/scheduled-fixture",
                              "/debug/pprof/", "/api/v1/docs"):
                    assert get(prefix + route)[0] == 404, route
                    checks += 1
                for route in ("/%25", "/%00", "/%2e%2e/", "/a%5Cb", "//en/blog"):
                    assert get(prefix + route)[0] == 400, route
                    checks += 1
            for request, status in [
                (b"GET / HTTP/1.1\r\nHost: localhost\r\nX-Large: " + b"x"*40000 + b"\r\n\r\n", b"431"),
                (b"GET /strict/api/v1/locales HTTP/1.1\r\nHost: localhost\r\nContent-Length: 10\r\n\r\n", b"400"),
                (b"POST /api/v1/locales HTTP/1.1\r\nHost: localhost\r\nContent-Length: 10\r\n\r\n", b"400"),
                (b"GET / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 1\r\nContent-Length: 2\r\n\r\n", b"400"),
                (b"GET /strict/ HTTP/1.1\r\nHost: localhost\r\nBad Header: x\r\n\r\n", b"400"),
            ]:
                response = raw(request)
                assert status in response.split(b"\r\n", 1)[0], response[:120]
                checks += 1
            print("Live rejection checks:", checks)
            # This intentionally fills the *local test process's* socket budget.
            for _ in range(128):
                conn = socket.create_connection(("127.0.0.1", port), timeout=1)
                conn.sendall(b"GET /healthz HTTP/1.1\r\n")
                clients.append(conn)
            time.sleep(.15)
            extra = socket.create_connection(("127.0.0.1", port), timeout=1)
            clients.append(extra)
            extra.sendall(b"GET /healthz HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n")
            extra.settimeout(.25)
            try:
                data = extra.recv(4096)
                raise AssertionError(("extra socket served prematurely", data[:80]))
            except socket.timeout:
                pass
            clients[0].close()
            extra.settimeout(2)
            assert b"200 OK" in extra.recv(4096)
            print("128 accepted socket limit exercised; queued request served after slot release")
            for conn in clients:
                conn.close()
            clients.clear()
            assert get("/readyz")[0] == 200
            print("Readiness recovered; " + next(s for s in P(f"/proc/{proc.pid}/status").read_text().splitlines()
                                                 if s.startswith("VmRSS:")))
        finally:
            for conn in clients:
                conn.close()
            proc.terminate()
            _, err = proc.communicate(timeout=12)
            assert proc.returncode == 0, (proc.returncode, err)
            print("Graceful shutdown; application log:", err.decode().strip())

if __name__ == "__main__":
    main()
