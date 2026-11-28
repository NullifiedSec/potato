#!/usr/bin/env python3
"""Kill only a compiler spawned by this test; verify durable resume."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import signal
import subprocess
import time

def digest(path):
    h=hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda:f.read(65536),b""):h.update(chunk)
    return h.hexdigest()

def rss(pid):
    try:
        for line in Path(f"/proc/{pid}/status").read_text().splitlines():
            if line.startswith("VmHWM:"):return int(line.split()[1])*1024
    except (FileNotFoundError,ProcessLookupError):pass
    return 0

def main():
    p=argparse.ArgumentParser(description=__doc__)
    for key in ("output","tool","supervisor","root","reference"):p.add_argument("--"+key,type=Path,required=True)
    p.add_argument("--memory-mib",type=int,default=128,choices=(64,80,96,128))
    a=p.parse_args()
    out=a.output.resolve();out.mkdir()
    cp=out/"checkpoints";dest=out/"result.pack"
    tool=a.tool.resolve();supervisor=a.supervisor.resolve()
    cg=Path("/sys/fs/cgroup")/next(x[3:].lstrip("/") for x in Path("/proc/self/cgroup").read_text().splitlines() if x.startswith("0::"))
    limits={k:(cg/k).read_text().strip() for k in ("memory.max","memory.swap.max","cpu.max")}
    r={"passed":False,"limits":limits,"supervisor_peak_rss_bytes":0,"sampled_worker_peak_rss_bytes":0}
    # A hard-capped qualification scope must be created by the caller.
    assert limits["memory.max"]==str(a.memory_mib*1048576) and limits["memory.swap.max"]=="0"
    assert limits["cpu.max"].split()[0]!="max" and int(limits["cpu.max"].split()[0])/int(limits["cpu.max"].split()[1])==.5
    start=time.monotonic()
    with (out/"worker.log").open("wb") as log:
        proc=subprocess.Popen([str(supervisor),"-tool",str(tool),"-root",str(a.root.resolve()),"-output",str(dest),"-checkpoints",str(cp),"-workers","1","-step","30"],stdout=log,stderr=subprocess.STDOUT,env=dict(os.environ,GOMAXPROCS="1",GOMEMLIMIT="32MiB"))
        killed=False
        try:
            while proc.poll() is None:
                r["supervisor_peak_rss_bytes"]=max(r["supervisor_peak_rss_bytes"],rss(proc.pid))
                try:children=Path(f"/proc/{proc.pid}/task/{proc.pid}/children").read_text().split()
                except FileNotFoundError:children=[]
                # Go may fork from a non-main thread.
                if not children:
                    for task in Path(f"/proc/{proc.pid}/task").glob("*/children"):
                        try:children+=task.read_text().split()
                        except FileNotFoundError:pass
                for child in set(children):
                    pid=int(child)
                    try:
                        if Path(f"/proc/{pid}/exe").resolve()!=tool:continue
                        r["sampled_worker_peak_rss_bytes"]=max(r["sampled_worker_peak_rss_bytes"],rss(pid))
                        count=len(list(cp.glob("*.json")))
                        if not killed and count>=3 and count<30:
                            os.kill(pid,signal.SIGKILL);killed=True;r["checkpoints_before_kill"]=count;r["interrupted_pid"]=pid
                    except (ProcessLookupError,FileNotFoundError):pass
                if time.monotonic()-start>180:raise TimeoutError("supervisor exceeded test timeout")
                time.sleep(.025)
            r["exit"]=proc.returncode
            assert killed,"worker interruption not exercised"
            assert proc.returncode==0,"supervisor failed"
        finally:
            if proc.poll() is None:
                proc.terminate()
                try:proc.wait(timeout=10)
                except subprocess.TimeoutExpired:proc.kill();proc.wait()
    r["seconds"]=time.monotonic()-start
    text=(out/"worker.log").read_text()
    assert "Worker interrupted by SIGKILL" in text and "workers=1 step=1 retries=1" in text
    assert "reused=true" in text
    r["checkpoints"]=len(list(cp.glob("*.json")))
    r["sha256"]=digest(dest);r["reference_sha256"]=digest(a.reference)
    assert r["sha256"]==r["reference_sha256"],"nonidentical output"
    subprocess.run([str(tool),"content","verify-pack",str(dest),r["sha256"]],check=True,env=dict(os.environ,GOMAXPROCS="1",GOMEMLIMIT="32MiB"))
    r["cgroup_peak_bytes"]=int((cg/"memory.peak").read_text())
    r["events"]={k:int(v) for k,v in (x.split() for x in (cg/"memory.events").read_text().splitlines())}
    assert r["events"]["oom"]==0
    r["passed"]=True
    (out/"report.json").write_text(json.dumps(r,indent=2))
    print(json.dumps(r,indent=2),flush=True)
if __name__=="__main__":main()
