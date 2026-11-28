#!/usr/bin/env python3
"""Live packed activation qualification, isolated rootless container only."""
import argparse
import concurrent.futures
import hashlib
import http.client
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import threading
import time

import corpus
import runner

ROUTES = [
    "/strict/en/blog/synthetic-00000?view=terminal",
    "/private/ar/blog/synthetic-00333?view=lightweight",
    "/en/blog/synthetic-00333",
    "/en/blog",
    "/strict/en/search?q=identifier00333",
    "/strict/api/v1/en/articles/synthetic-00333",
    "/api/v1/en/articles?offset=320",
    "/sitemap.xml",
    "/en/feed.xml",
    "/en/rss.xml",
    "/strict/sitemap.xml",
    "/readyz",
]
def get(port,path):
    c=http.client.HTTPConnection("127.0.0.1",port,timeout=5)
    try:
        c.request("GET",path,headers={"Accept-Encoding":"identity","User-Agent":"POTATOTEST++"})
        r=c.getresponse();body=r.read(runner.MAX_BODY+1)
        runner.require(len(body)<=runner.MAX_BODY,"body cap")
        runner.require(r.getheader("Cache-Control")=="no-store","cache policy")
        runner.require(r.getheader("Set-Cookie") is None,"cookie")
        headers=tuple(r.getheader(k) for k in ("Content-Type","X-Privacy-Mode","X-Robots-Tag","Content-Language","Content-Encoding","Link"))
        return (r.status,hashlib.sha256(body).hexdigest(),headers)
    finally:c.close()

def run(out,binary,a,b):
    out=out.resolve()
    staged=out/"staged";staged.mkdir(mode=0o755)
    image=out/"image";image.mkdir()
    shutil.copyfile(binary,image/"site");(image/"site").chmod(0o755)
    (image/"Containerfile").write_text('FROM scratch\nCOPY --chown=65532:65532 site /site\nUSER 65532:65532\nENTRYPOINT ["/site","-config","/packages/config.json"]\n')
    binary_sha=corpus.digest(binary)
    tag="localhost/potato-reload:"+binary_sha[:16]
    runner.command("podman","build","--network","none","--pull=never","-t",tag,str(image),timeout=90)
    digests={}
    for name,source in [("a",a),("b",b)]:
        dst=staged/(name+".pack");shutil.copyfile(source,dst);dst.chmod(0o444)
        digests[name]=corpus.digest(dst)
    with socket.socket() as s:s.bind(("127.0.0.1",0));port=s.getsockname()[1]
    base={"listen":f"127.0.0.1:{port}","apiEnabled":True,"publicOrigin":"https://example.test","packedContent":True,"adaptiveMode":True,"packedCacheMiB":8,"liveReload":True}
    def config(name,**override):
        cfg=dict(base,contentPackage="/packages/"+name+".pack",contentSHA256=digests[name]);cfg.update(override)
        tmp=staged/"config.next"
        with tmp.open("x") as f:json.dump(cfg,f);f.flush();os.fsync(f.fileno())
        tmp.chmod(0o644);os.replace(tmp,staged/"config.json")
    config("a")
    r={"passed":False,"binary_sha256":binary_sha,"packages":digests,"phases":[]}
    cid=None
    try:
        cid=runner.command("podman","run","-d","--pull=never","--network=host","--read-only","--cap-drop=all","--security-opt=no-new-privileges","--pids-limit=128","--cpus=4","--memory=512m","--memory-swap=512m","-v",str(staged)+":/packages:ro",tag)
        pid=int(runner.command("podman","inspect","--format","{{.State.Pid}}",cid));r["pid"]=pid
        cg=runner.cgroup_for(pid);r["initial_limits"]=runner.limits(cg,4,512)
        def logs():return subprocess.run(["podman","logs",cid],check=True,capture_output=True,text=True,timeout=10).stderr
        for _ in range(100):
            try:
                if get(port,"/readyz")[0]==200:break
            except OSError:pass
            time.sleep(.05)
        else:raise RuntimeError("readiness failed")
        def capture():return {path:get(port,path) for path in ROUTES}
        def phase(name,expected,**overrides):
            config(name,**overrides)
            old=len(logs().splitlines());start=time.monotonic()
            runner.command("podman","kill","--signal","HUP",cid)
            for _ in range(100):
                new=logs().splitlines()[old:]
                if any(expected in line for line in new):
                    r["phases"].append({"requested":name,"expected_log":expected,"seconds":time.monotonic()-start})
                    runner.require(int(runner.command("podman","inspect","--format","{{.State.Pid}}",cid))==pid,"PID changed")
                    return
                if any("content reload rejected" in line for line in new):raise RuntimeError("unexpected rejection: "+str(new))
                time.sleep(.05)
            raise RuntimeError("activation not observed")
        first=capture()
        runner.require(first[ROUTES[1]][0]==200 and first[ROUTES[5]][0]==200,"A not active")
        phase("b","content generation activated")
        second=capture()
        runner.require(second[ROUTES[1]][0]==404 and second[ROUTES[5]][0]==404,"B not active")
        runner.require(first[ROUTES[0]]==second[ROUTES[0]],"shared representation changed unexpectedly")
        runner.require(first[ROUTES[7]]!=second[ROUTES[7]],"sitemap did not change")
        phase("a","content generation activated")
        runner.require(capture()==first,"rollback not identical")
        phase("b","content reload rejected",contentSHA256="0"*64)
        runner.require(capture()==first,"invalid digest changed live site")
        phase("b","content reload rejected",apiEnabled=False)
        runner.require(capture()==first,"config drift changed live site")
        runner.command("podman","update","--memory=64m","--memory-swap=64m",cid)
        r["low_limits"]=runner.limits(cg,4,64)
        phase("b","reload requires at least 128 MiB")
        runner.require(capture()==first,"low-resource rejection changed site")
        runner.command("podman","update","--memory=512m","--memory-swap=512m",cid)
        r["restored_limits"]=runner.limits(cg,4,512)
        # Allow admission hysteresis before introducing concurrent traffic.
        time.sleep(4)
        stop=threading.Event()
        def worker(index):
            n=0
            while not stop.is_set():
                path=ROUTES[(n+index)%len(ROUTES)]
                try:
                    value=get(port,path)
                    runner.require(value in (first[path],second[path]),"mixed or invalid generation: "+path)
                    n+=1
                except Exception as exc:
                    stop.set();return n,str(exc)
            return n,None
        with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
            fs=[pool.submit(worker,i) for i in range(4)]
            try:
                for name in ("b","a","b","a"):
                    phase(name,"content generation activated")
                    runner.require(capture()==(first if name=="a" else second),"post-activation mismatch")
                    time.sleep(.35)
            finally:stop.set()
            rows=[f.result() for f in fs]
        r["concurrent_successes"]=sum(n for n,_ in rows);r["errors"]=[err for _,err in rows if err]
        runner.require(not r["errors"] and r["concurrent_successes"]>0,"concurrent correctness failed")
        r["after"]=runner.sample(cg,pid)
        runner.require(r["after"]["memory_events"]["oom"]==0,"OOM")
        r["passed"]=True
    except Exception as e:r["error"]=str(e)
    finally:
        if cid:
            try:
                (out/"server.log").write_text(subprocess.run(["podman","logs",cid],capture_output=True,text=True,timeout=10).stderr)
                r["state"]=json.loads(runner.command("podman","inspect","--format","{{json .State}}",cid))
                if r["state"]["Running"]:runner.command("podman","stop","--time","15",cid,timeout=22)
                runner.command("podman","rm",cid);r["container_removed"]=True
            except Exception as e:r["cleanup_error"]=str(e);r["passed"]=False
        (out/"report.json").write_text(json.dumps(r,indent=2))
    print(json.dumps(r,indent=2),flush=True)
    return r["passed"]
if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    for name in ("output","binary","package-a","package-b"):p.add_argument("--"+name,type=Path,required=True)
    args=p.parse_args()
    raise SystemExit(0 if run(args.output,args.binary,args.package_a,args.package_b) else 1)
