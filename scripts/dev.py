#!/usr/bin/env python3
"""Loopback-only development rebuild supervisor. No production activation."""
import argparse
import hashlib
import http.client
import json
import os
from pathlib import Path
import signal
import stat
import subprocess
import tempfile
import time

ROOT=Path(__file__).resolve().parent.parent
SKIP={"generated","node_modules","__pycache__"}
def fingerprint(root):
    h=hashlib.sha256()
    paths=[root/"go.mod",root/"go.sum",root/"Makefile"]
    for folder in ("cmd","internal","content","documentation","tools/math"):
        for parent,dirs,files in os.walk(root/folder,followlinks=False):
            dirs[:]=sorted(d for d in dirs if d not in SKIP)
            for name in sorted(files):
                if name.endswith("_templ.go"):continue
                paths.append(Path(parent)/name)
    # Actual installed math implementation participates, not all node_modules.
    paths.append(root/"tools/math/node_modules/katex/dist/katex.js")
    for p in sorted(paths):
        if not p.exists():continue
        info=p.lstat()
        if not stat.S_ISREG(info.st_mode):raise ValueError(f"nonregular watched input: {p.relative_to(root)}")
        h.update(str(p.relative_to(root)).encode()+b"\0")
        with p.open("rb") as f:
            digest=hashlib.sha256()
            for chunk in iter(lambda:f.read(65536),b""):digest.update(chunk)
        h.update(digest.digest())
    return h.hexdigest()

def stop(proc,timeout=15):
    if proc is None:return
    if proc.poll() is None:
        try:os.killpg(proc.pid,signal.SIGTERM)
        except ProcessLookupError:pass
        try:proc.wait(timeout=timeout)
        except subprocess.TimeoutExpired:
            try:os.killpg(proc.pid,signal.SIGKILL)
            except ProcessLookupError:pass
            proc.wait(timeout=5)

class Developer:
    def __init__(self,root,port,go,interval):
        self.root=root;self.port=port;self.go=go;self.interval=interval
        self.server=None;self.command=None;self.stopping=False
    def close(self,*_):
        self.stopping=True
        if self.command and self.command.poll() is None:
            try:os.killpg(self.command.pid,signal.SIGTERM)
            except ProcessLookupError:pass
    def execute(self,args):
        self.command=subprocess.Popen(args,cwd=self.root,start_new_session=True)
        try:
            deadline=time.monotonic()+180
            while self.command.poll() is None:
                if self.stopping or time.monotonic()>=deadline:
                    stop(self.command,5);return False
                time.sleep(.1)
            return self.command.returncode==0 and not self.stopping
        finally:stop(self.command,5);self.command=None
    def launch(self,binary,config):
        p=subprocess.Popen([str(binary),"-config",str(config)],cwd=self.root,start_new_session=True)
        deadline=time.monotonic()+12
        while not self.stopping and time.monotonic()<deadline and p.poll() is None:
            c=http.client.HTTPConnection("127.0.0.1",self.port,timeout=.25)
            try:
                c.request("GET","/readyz")
                r=c.getresponse()
                if r.status==200 and r.read(32)==b"ready\n" and p.poll() is None:
                    # A preexisting server could answer the probe during a bind failure.
                    time.sleep(.15)
                    if p.poll() is None:return p
            except (OSError,http.client.HTTPException):pass
            finally:c.close()
            time.sleep(.1)
        stop(p);return None
    def run(self,work):
        config=work/"config.json"
        config.write_text(json.dumps({"listen":f"127.0.0.1:{self.port}"}))
        current=None;attempted=None;serial=0
        try:
            while not self.stopping:
                try:key=fingerprint(self.root)
                except (OSError,ValueError) as exc:
                    print(f"dev: source scan failed: {exc}",flush=True);time.sleep(self.interval);continue
                if self.server and self.server.poll() is not None:
                    print("dev: server exited; edit a source file to retry",flush=True)
                    self.server=None
                if key!=attempted:
                    time.sleep(self.interval)
                    try:
                        if fingerprint(self.root)!=key:continue
                    except (OSError,ValueError):continue
                    attempted=key;serial+=1
                    candidate=work/f"server-{serial}"
                    print(f"dev: rebuilding {serial}",flush=True)
                    ok=self.execute([self.go,"run","github.com/a-h/templ/cmd/templ@v0.3.1118","generate"])
                    if ok:ok=self.execute([self.go,"run","./cmd/site","generate"])
                    if ok:ok=self.execute([self.go,"build","-mod=readonly","-trimpath","-o",str(candidate),"./cmd/server"])
                    if self.stopping:break
                    if not ok:
                        print("dev: build failed; previous server retained",flush=True)
                    else:
                        try:stable=fingerprint(self.root)==key
                        except (OSError,ValueError):stable=False
                        if not stable:
                            print("dev: inputs changed during build; retrying",flush=True);attempted=None
                        else:
                            stop(self.server);self.server=None
                            self.server=self.launch(candidate,config)
                            if self.server:
                                previous=current;current=candidate
                                print(f"dev: ready http://127.0.0.1:{self.port} generation={serial}",flush=True)
                                if previous:previous.unlink(missing_ok=True)
                            else:
                                print("dev: candidate startup failed; restoring previous executable",flush=True)
                                if current and not self.stopping:self.server=self.launch(current,config)
                    if candidate!=current:candidate.unlink(missing_ok=True)
                time.sleep(self.interval)
        finally:stop(self.server)

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port",type=int,default=8080)
    parser.add_argument("--interval",type=float,default=.75)
    args=parser.parse_args()
    if not 1<=args.port<=65535 or not .25<=args.interval<=10:parser.error("invalid port or poll interval")
    (ROOT/".build").mkdir(exist_ok=True)
    # Bind check before expensive build; the actual server still owns bind.
    import socket
    with socket.socket() as s:s.bind(("127.0.0.1",args.port))
    dev=Developer(ROOT,args.port,os.environ.get("GO","go"),args.interval)
    signal.signal(signal.SIGTERM,dev.close);signal.signal(signal.SIGINT,dev.close)
    with tempfile.TemporaryDirectory(prefix="dev-",dir=ROOT/".build") as work:dev.run(Path(work))
if __name__=="__main__":main()
