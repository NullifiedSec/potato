#!/usr/bin/env python3
"""Compare file-backed packages with prior corpus workload; local only."""
import argparse
import concurrent.futures
import hashlib
import json
import pathlib
import shutil
import subprocess
import time
import http.client

import corpus
import runner

P=pathlib.Path

def image_for(work,binary,package,sha,survival):
    ctx=work/("survival-image" if survival else "normal-image")
    ctx.mkdir()
    shutil.copyfile(binary,ctx/"site");(ctx/"site").chmod(0o755)
    shutil.copyfile(package,ctx/"content.pack")
    (ctx/"config.json").write_text(json.dumps({"listen":"0.0.0.0:8080","apiEnabled":True,
        "contentPackage":"/content.pack","contentSHA256":sha,"packedContent":True,"survivalMode":survival}))
    (ctx/"Containerfile").write_text("FROM scratch\nCOPY --chown=65532:65532 site /site\n"
        "COPY --chown=65532:65532 config.json /config.json\nCOPY --chown=65532:65532 content.pack /content.pack\n"
        'USER 65532:65532\nEXPOSE 8080\nENTRYPOINT ["/site","-config","/config.json"]\n')
    tag="localhost/potato-packed:"+sha[:12]+"-"+corpus.digest(binary)[:12]+("-survival" if survival else "")
    if subprocess.run(["podman","image","exists",tag]).returncode!=0:
        runner.command("podman","build","--network","none","--pull=never","-t",tag,str(ctx),timeout=90)
    return runner.command("podman","image","inspect","--format","{{.Id}}",tag)

def survival_trial(image,articles,cpu,mib):
    r={"cpu":cpu,"memory_mib":mib,"survival":True,"passed":False}
    cid=None
    try:
        cid=runner.command("podman","run","-d","--pull=never","--read-only","--cap-drop=all",
            "--security-opt=no-new-privileges","--pids-limit=128",f"--cpus={cpu}",
            f"--memory={mib}m",f"--memory-swap={mib}m","-p","127.0.0.1::8080",image)
        pid=int(runner.command("podman","inspect","--format","{{.State.Pid}}",cid))
        runner.require(pid>0,"process exited before observation")
        cg=runner.cgroup_for(pid);r["limits"]=runner.limits(cg,cpu,mib)
        port=int(runner.command("podman","port",cid,"8080/tcp").rsplit(":",1)[1])
        for _ in range(80):
            try:runner.request(port,{"path":"/readyz","contains":["ready"]});break
            except Exception:
                if not P(f"/proc/{pid}").exists():raise RuntimeError("process exited")
                time.sleep(.1)
        else:raise RuntimeError("not ready")
        r["before"]=runner.sample(cg,pid)
        routes=corpus.routes(articles)
        # A single client deliberately leaves time for the foreground worker.
        r["serial"]=runner.load(port,routes,1,5,10,fail_fast=True)
        def one(i):
            spec=routes[i%len(routes)]
            c=http.client.HTTPConnection("127.0.0.1",port,timeout=5)
            try:
                c.request("GET",spec["path"]);resp=c.getresponse();body=resp.read(runner.MAX_BODY+1)
                if resp.status==503:
                    runner.require(resp.getheader("Retry-After")=="1","missing retry hint")
                else:
                    runner.require(resp.status==200 and all(m.encode() in body for m in spec["contains"]),"invalid response")
                return resp.status
            finally:c.close()
        with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
            statuses=list(pool.map(one,range(100)))
        r["overload"]={"successes":statuses.count(200),"busy":statuses.count(503)}
        for spec in routes:runner.request(port,spec)
        runner.request(port,{"path":"/readyz","contains":["ready"]})
        r["after"]=runner.sample(cg,pid)
        r["passed"]=r["serial"]["errors"]==0 and r["serial"]["successes"]>0 and r["overload"]["successes"]>0 and not r["after"]["memory_events"].get("oom",0)
    except Exception as e:r["error"]=str(e)
    finally:
        if cid:
            try:
                r["state"]=json.loads(runner.command("podman","inspect","--format","{{json .State}}",cid))
                if r["state"]["Running"]:runner.command("podman","stop","--time","12",cid,timeout=20)
                runner.command("podman","rm",cid);r["container_removed"]=True
            except Exception as e:r["cleanup_error"]=str(e);r["passed"]=False
    return r

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--output",type=P,required=True)
    p.add_argument("--binary",type=P,required=True)
    p.add_argument("--entries",type=int,nargs="+",required=True)
    a=p.parse_args();out=a.output.resolve();binary=a.binary.resolve()
    report={"binary_sha256":corpus.digest(binary),"trials":[]}
    for n in a.entries:
        work=out/str(n);package=work/"content.pack"
        # Existing independently verified packer artifacts are published atomically.
        for _ in range(300):
            if package.exists():break
            time.sleep(1)
        else:raise RuntimeError("package not built")
        sha=corpus.digest(package)
        image=image_for(work,binary,package,sha,False)
        for cpu,mib in [(1.,128),(.25,64)]:
            r=corpus.trial(image,n//3,cpu,mib,5);r.update(entries=n,image_id=image,package_sha256=sha)
            report["trials"].append(r);corpus.save(out,report)
            print(n,cpu,mib,r["passed"],r.get("error"),flush=True)
        if n==1002:
            image=image_for(work,binary,package,sha,True)
            for cpu,mib in [(.1,32),(.25,24),(.25,16)]:
                r=survival_trial(image,n//3,cpu,mib);r.update(entries=n,image_id=image,package_sha256=sha)
                report["trials"].append(r);corpus.save(out,report)
                print("survival",n,cpu,mib,r["passed"],r.get("error"),flush=True)
if __name__=="__main__":main()
