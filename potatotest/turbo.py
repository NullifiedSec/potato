#!/usr/bin/env python3
"""High-resource qualification: local-only, fixed hard limits, repeated runs."""
import argparse
import json
import os
from pathlib import Path
import socket
import statistics
import subprocess
import time

import adaptive
import corpus
import runner

def trial(out, binary, package, client, cache_mib, cases, seconds):
    out.mkdir()
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    image=adaptive.image_for(out,binary,package,direct_port=port,cache_mib=cache_mib)
    result={"cache_mib":cache_mib,"image":image,"rows":[],"passed":False}
    cid=None
    try:
        cid=runner.command("podman","run","-d","--pull=never","--network=host","--read-only","--cap-drop=all",
            "--security-opt=no-new-privileges","--pids-limit=128","--cpus=8","--memory=1024m","--memory-swap=1024m",image)
        pid=int(runner.command("podman","inspect","--format","{{.State.Pid}}",cid))
        cg=runner.cgroup_for(pid)
        for _ in range(100):
            try:runner.request(port,{"path":"/readyz","contains":["ready"]});break
            except Exception:
                if not Path(f"/proc/{pid}").exists():raise RuntimeError("server exited")
                time.sleep(.05)
        else:raise RuntimeError("readiness failed")
        for spec in corpus.routes(334):runner.request(port,spec)
        for cpus,workers,mode in cases:
            runner.command("podman","update",f"--cpus={cpus}",cid)
            lim=runner.limits(cg,cpus,1024)
            # Allow Go CPU quota refresh and admission recovery before sampling.
            time.sleep(4)
            def load(n):
                env=dict(os.environ,GOMAXPROCS="4")
                cmd=[str(client),"-port",str(port),"-workers",str(workers),"-mode",mode,"-seconds",str(n)]
                p=subprocess.run(cmd,capture_output=True,text=True,env=env,timeout=n+10)
                r=json.loads(p.stdout)
                runner.require(p.returncode==0 and not r["Errors"] and r["Successes"]>0,str(r))
                return r
            load(1)
            for repeat in range(2):
                before=runner.sample(cg,pid)
                r=load(seconds)
                after=runner.sample(cg,pid)
                runner.require(after["memory_events"]["oom"]==0,"OOM")
                runner.request(port,{"path":"/readyz","contains":["ready"]})
                row={"cpus":cpus,"workers":workers,"mode":mode,"repeat":repeat+1,"limits":lim,
                     "load":r,"before":before,"after":after,
                     "server_cpu_seconds":(after["cpu_stat"]["usage_usec"]-before["cpu_stat"]["usage_usec"])/1e6}
                result["rows"].append(row)
                print(f"cache={cache_mib} cpu={cpus} clients={workers} {mode} trial={repeat+1} rps={r['SuccessRPS']:.0f} p95={r['P95MS']:.2f} server-cpu={row['server_cpu_seconds']/r['DurationSeconds']:.2f}",flush=True)
                (out/"report.json").write_text(json.dumps(result,indent=2))
        result["passed"]=True
    except Exception as e:result["error"]=str(e)
    finally:
        if cid:
            try:
                (out/"server.log").write_text(subprocess.run(["podman","logs",cid],capture_output=True,text=True,timeout=10).stderr)
                result["state"]=json.loads(runner.command("podman","inspect","--format","{{json .State}}",cid))
                if result["state"]["Running"]:runner.command("podman","stop","--time","12",cid,timeout=20)
                runner.command("podman","rm",cid)
                result["container_removed"]=True
            except Exception as e:result["cleanup_error"]=str(e);result["passed"]=False
        (out/"report.json").write_text(json.dumps(result,indent=2))
    return result

def main():
    p=argparse.ArgumentParser(description=__doc__)
    for n in ("output","binary","package","client"):p.add_argument("--"+n,type=Path,required=True)
    p.add_argument("--seconds",type=int,default=3,choices=range(1,11))
    a=p.parse_args()
    out=a.output.resolve()
    binary,package,client=(x.resolve() for x in (a.binary,a.package,a.client))
    cases=[(1,8,"mixed"),(2,8,"mixed"),(4,8,"mixed"),(8,8,"mixed"),(4,32,"mixed"),(8,32,"mixed"),(4,32,"articles")]
    report={"binary_sha256":corpus.digest(binary),"package_sha256":corpus.digest(package),"client_sha256":corpus.digest(client),
            "seconds":a.seconds,"network":"direct loopback HTTP/1.1 keepalive","host":os.uname().machine,"trials":[]}
    for cache,selected in [(0,cases),(8,[(4,32,"mixed"),(4,32,"articles")])]:
        r=trial(out/f"cache-{cache}",binary,package,client,cache,selected,a.seconds)
        report["trials"].append(r)
        (out/"report.json").write_text(json.dumps(report,indent=2))
        if not r["passed"]:raise RuntimeError(r.get("error",r.get("cleanup_error")))
if __name__=="__main__":main()
