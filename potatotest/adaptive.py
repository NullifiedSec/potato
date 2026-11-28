#!/usr/bin/env python3
"""Local adaptive-runtime qualification. Mutates ONLY disposable test containers."""
import argparse
import hashlib
import json
import pathlib
import shutil
import socket
import subprocess
import time

import corpus
import runner

P = pathlib.Path

def image_for(out, binary, package, *, direct_port=None, cache_mib=0):
    ctx = out / "image"
    ctx.mkdir()
    shutil.copyfile(binary,ctx/"site")
    (ctx/"site").chmod(0o755)
    shutil.copyfile(package,ctx/"content.pack")
    sha=corpus.digest(package)
    (ctx/"config.json").write_text(json.dumps({"listen":f"127.0.0.1:{direct_port}" if direct_port else "0.0.0.0:8080","apiEnabled":True,
        "contentPackage":"/content.pack","contentSHA256":sha,"packedContent":True,"adaptiveMode":True,**({"packedCacheMiB":cache_mib} if cache_mib else {})}))
    (ctx/"Containerfile").write_text("FROM scratch\nCOPY --chown=65532:65532 site /site\n"
        "COPY --chown=65532:65532 config.json /config.json\nCOPY --chown=65532:65532 content.pack /content.pack\n"
        'USER 65532:65532\nEXPOSE 8080\nENTRYPOINT ["/site","-config","/config.json"]\n')
    tag="localhost/potato-adaptive:"+sha[:12]+"-"+corpus.digest(binary)[:12]+"-"+str(cache_mib)+"-"+str(direct_port or 8080)
    runner.command("podman","build","--network","none","--pull=never","-t",tag,str(ctx),timeout=90)
    return runner.command("podman","image","inspect","--format","{{.Id}}",tag)

def trial(image, out, articles, *, direct_port=None):
    r={"passed":False,"phases":[]}
    cid=None
    try:
        cid=runner.command("podman","run","-d","--pull=never","--read-only","--cap-drop=all",
            "--security-opt=no-new-privileges","--pids-limit=128","--cpus=4","--memory=512m","--memory-swap=512m",
            *(["--network=host"] if direct_port else ["-p","127.0.0.1::8080"]),image)
        pid=int(runner.command("podman","inspect","--format","{{.State.Pid}}",cid))
        runner.require(pid>0,"process exited")
        cg=runner.cgroup_for(pid)
        port=direct_port or int(runner.command("podman","port",cid,"8080/tcp").rsplit(":",1)[1])
        for _ in range(80):
            try:runner.request(port,{"path":"/readyz","contains":["ready"]});break
            except Exception:
                if not P(f"/proc/{pid}").exists():raise RuntimeError("process exited")
                time.sleep(.1)
        else:raise RuntimeError("readiness failed")
        routes=corpus.routes(articles)
        # Verify each tier before running the same mixed routes. Recovery is
        # observable in structured operator logs, not an externally mutable endpoint.
        def logs():return subprocess.run(["podman","logs",cid],check=True,capture_output=True,text=True,timeout=10).stderr
        def wait_tier(requests,connections):
            start=time.monotonic()
            while time.monotonic()-start<10:
                lines=[s for s in logs().splitlines() if "admission changed" in s or "adaptive admission ready" in s]
                if lines and f"requests={requests} " in lines[-1]+" " and f"connections={connections} " in lines[-1]+" ":
                    return time.monotonic()-start,lines[-1]
                time.sleep(.2)
            raise RuntimeError(f"expected {requests}/{connections}, actual logs: {logs()[-1000:]}")
        for name,cpu,mib,reqs,conns,workers,rate in [
            ("turbo",4,512,64,128,16,None),
            ("normal",1,128,16,32,8,None),
            ("survival",.25,32,1,8,1,10),
            ("recovered",4,512,64,128,16,None),
        ]:
            begin=time.monotonic()
            if name!="turbo":
                runner.command("podman","update",f"--cpus={cpu}",f"--memory={mib}m",f"--memory-swap={mib}m",cid)
            phase={"name":name,"limits":runner.limits(cg,cpu,mib)}
            r["phases"].append(phase)
            wait,line=wait_tier(reqs,conns)
            phase.update(seconds_to_tier=time.monotonic()-begin,admission_log=line,before=runner.sample(cg,pid))
            for spec in routes:runner.request(port,spec)
            phase["load"]=runner.load(port,routes,workers,5,rate,fail_fast=True)
            runner.require(phase["load"]["errors"]==0 and phase["load"]["successes"]>0,"load error")
            runner.request(port,{"path":"/readyz","contains":["ready"]})
            phase["after"]=runner.sample(cg,pid)
            runner.require(not phase["after"]["memory_events"].get("oom",0),"OOM event")
            print(name,phase["load"]["success_rps"],phase["seconds_to_tier"],flush=True)
            (out/"transition.json").write_text(json.dumps(r,indent=2))
        r["passed"]=True
    except Exception as exc:r["error"]=str(exc)
    finally:
        if cid:
            try:
                r["state"]=json.loads(runner.command("podman","inspect","--format","{{json .State}}",cid))
                (out/"server.log").write_text(subprocess.run(["podman","logs",cid],capture_output=True,text=True,timeout=10).stderr)
                if r["state"]["Running"]:runner.command("podman","stop","--time","12",cid,timeout=20)
                runner.command("podman","rm",cid);r["container_removed"]=True
            except Exception as exc:r["cleanup_error"]=str(exc);r["passed"]=False
    return r

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--output",type=P,required=True)
    p.add_argument("--binary",type=P,required=True)
    p.add_argument("--package",type=P,required=True)
    p.add_argument("--direct",action="store_true",help="host-network loopback only, bypass rootless port forwarding")
    p.add_argument("--cache-mib",type=int,default=0,choices=range(65))
    a=p.parse_args()
    out=a.output.resolve()
    port=None
    if a.direct:
        with socket.socket() as sock:
            sock.bind(("127.0.0.1",0));port=sock.getsockname()[1]
    image=image_for(out,a.binary.resolve(),a.package.resolve(),direct_port=port,cache_mib=a.cache_mib)
    r=trial(image,out,334,direct_port=port)
    r.update(direct=bool(port),cache_mib=a.cache_mib)
    r.update(binary_sha256=corpus.digest(a.binary),package_sha256=corpus.digest(a.package),image_id=image)
    (out/"transition.json").write_text(json.dumps(r,indent=2))
    print("PASS" if r["passed"] else r.get("error"),flush=True)
    raise SystemExit(0 if r["passed"] else 1)
if __name__=="__main__":main()
