"""Independent, local-only OpenAPI document and response qualification.

Requires the pinned developer-only validation environment. No external
requests, writes to the API, or production activation.
"""
import argparse
import hashlib
import http.client
import json
from pathlib import Path
import re
import socket
import subprocess
import tempfile
import time

from jsonschema import Draft202012Validator
from openapi_spec_validator import validate
from referencing import Registry

SCHEMA_SHA = "da01ba28852cac0de53893797cb8d1942bc3b05084f526dcc216717dec314ed0"

def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()

def load_json(path):
    def unique(pairs):
        obj = {}
        for key, value in pairs:
            if key in obj:
                raise ValueError("duplicate JSON key")
            obj[key] = value
        return obj
    return json.loads(path.read_bytes(), object_pairs_hook=unique)

def local_refs(obj):
    if isinstance(obj, dict):
        for key, value in obj.items():
            if key == "$ref" and not (isinstance(value, str) and value.startswith("#/components/schemas/")):
                raise ValueError("unexpected nonlocal reference")
            local_refs(value)
    elif isinstance(obj, list):
        for value in obj:
            local_refs(value)

def qualify(binary, spec_path, schema_path, output):
    if digest(schema_path) != SCHEMA_SHA:
        raise ValueError("official schema hash mismatch")
    spec = load_json(spec_path)
    local_refs(spec)
    validate(spec)
    Draft202012Validator(load_json(schema_path)).validate(spec)
    # Negative controls exercise document and DTO rejection.
    bad = dict(spec)
    del bad["info"]
    if Draft202012Validator(load_json(schema_path)).is_valid(bad):
        raise AssertionError("invalid document accepted")
    schemas = spec["components"]["schemas"]
    validators = {}
    for name in schemas:
        wrapped = {"$schema": "https://json-schema.org/draft/2020-12/schema",
                   "components": {"schemas": schemas},
                   "$ref": "#/components/schemas/" + name}
        validators[name] = Draft202012Validator(wrapped, registry=Registry(),
                                                format_checker=Draft202012Validator.FORMAT_CHECKER)
    if validators["Article"].is_valid({"id":"invalid"}):
        raise AssertionError("invalid DTO accepted")
    output.mkdir(mode=0o700)
    checks = []
    with tempfile.TemporaryDirectory(dir=output) as temp:
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        cfg = Path(temp) / "config.json"
        cfg.write_text(json.dumps({"listen":f"127.0.0.1:{port}", "apiEnabled":True}))
        logpath = output / "server.log"
        with logpath.open("xb") as log:
            proc = subprocess.Popen([str(binary.resolve()), "-config", str(cfg)], stdout=log, stderr=subprocess.STDOUT)
            def request(method, path, headers=None):
                c = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
                try:
                    c.request(method, path, headers=headers or {})
                    r = c.getresponse()
                    return r.status, r.read(), dict(r.getheaders())
                finally:
                    c.close()
            try:
                for _ in range(100):
                    if proc.poll() is not None:
                        raise RuntimeError("server exited")
                    if re.search(rf"address=127\.0\.0\.1:{port}\b", logpath.read_text()):
                        break
                    time.sleep(.05)
                else:
                    raise RuntimeError("startup timeout")
                cases = [
                    ("GET", "/locales", 200, "Locales", {}),
                    ("GET", "/en/articles?limit=1", 200, "Page", {}),
                    ("GET", "/en/articles/engine-fixture", 200, "Article", {}),
                    ("GET", "/en/search?q=engine", 200, "Page", {}),
                    ("GET", "/bn/articles", 200, "Page", {}),
                    ("GET", "/ar/articles", 200, "Page", {}),
                    ("GET", "/en/search", 400, "Problem", {}),
                    ("GET", "/en/articles?limit=51", 400, "Problem", {}),
                    ("GET", "/en/articles?limit=1&limit=2", 400, "Problem", {}),
                    ("GET", "/en/search?q=%zz", 400, "Problem", {}),
                    ("GET", "/en/articles/missing-article", 404, "Problem", {}),
                    ("GET", "/zz/articles", 404, "Problem", {}),
                    ("POST", "/locales", 405, "Problem", {}),
                    ("HEAD", "/locales", 200, None, {}),
                    ("HEAD", "/en/articles", 200, None, {}),
                    ("HEAD", "/en/articles/engine-fixture", 200, None, {}),
                    ("HEAD", "/en/search?q=engine", 200, None, {}),
                    ("HEAD", "/en/articles/missing-article", 404, None, {}),
                    ("GET", "/locales", 406, None, {"Accept-Encoding":"identity;q=0"}),
                ]
                for prefix in ("", "/private", "/strict"):
                    status, body, headers = request("GET", prefix + "/api/v1/openapi.json")
                    assert status == 200 and json.loads(body) == spec, "served spec differs"
                    checks.append({"prefix":prefix,"path":"/openapi.json","status":status})
                    for method, path, expected, schema, req_headers in cases:
                        status, body, headers = request(method, prefix + "/api/v1" + path, req_headers)
                        assert status == expected, (method, prefix, path, status, body[:200])
                        assert headers.get("Cache-Control") == "no-store"
                        assert headers.get("X-Robots-Tag") == "noindex"
                        assert "Set-Cookie" not in headers
                        if schema:
                            assert headers.get("Content-Type") == ("application/problem+json" if expected >= 400 else "application/json")
                            data = json.loads(body)
                            validators[schema].validate(data)
                            if schema == "Problem":
                                assert data["status"] == expected
                            if schema == "Article":
                                assert data["url"].startswith(prefix + "/en/blog/")
                            if schema == "Page":
                                for article in data["items"]:
                                    assert article["url"].startswith(prefix + "/" + article["locale"] + "/blog/")
                        else:
                            assert not body
                        checks.append({"prefix":prefix,"method":method,"path":path,"status":status,"schema":schema})
            finally:
                proc.terminate()
                try:
                    proc.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait(timeout=5)
                    raise
            assert proc.returncode == 0
        with socket.socket() as sock:
            sock.settimeout(.5)
            assert sock.connect_ex(("127.0.0.1", port)) != 0
    report = {"passed":True, "checks":checks,"document_validators":["openapi-spec-validator","jsonschema Draft202012Validator"],
              "negative_controls":2,"binary_sha256":digest(binary),"spec_sha256":digest(spec_path),
              "official_schema_sha256":digest(schema_path),"port_closed":True}
    (output / "report.json").write_text(json.dumps(report,indent=2)+"\n")
    print("Passed", len(checks), "live API checks and independent document validation")

if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("binary", type=Path)
    p.add_argument("spec", type=Path)
    p.add_argument("schema", type=Path)
    p.add_argument("output", type=Path)
    a = p.parse_args()
    qualify(a.binary,a.spec,a.schema,a.output)
