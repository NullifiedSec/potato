#!/usr/bin/env python3
"""Bounded local heavy packed-content benchmark; no shared writes or network."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import random
import resource
import shutil
import socket
import struct
import subprocess
import sys
import time
import urllib.parse
import zlib

sys.dont_write_bytecode = True
import runner

ROOT = Path(__file__).resolve().parent.parent
BASE = ROOT / ".build/worker-heavy"
MIB = 1048576
FENCE = chr(96) * 3
TEXT = {
    "en": ("Engineering field notes", "Measurement and reproducibility",
           "A reliable system distinguishes observed latency from expected latency. "
           "The workload includes indexing, serialization, storage and delivery. "
           "Each observation records the input, the configuration and the uncertainty. "
           "A cold read and a warm read are not interchangeable; compare equivalent conditions."),
    "bn": ("প্রকৌশল গবেষণার নোট", "পরিমাপ ও পুনরুৎপাদন",
           "নির্ভরযোগ্য ব্যবস্থায় প্রত্যাশিত ও বাস্তবে পরিমাপ করা বিলম্ব আলাদা রাখা হয়। "
           "এই পরীক্ষায় সূচি, তথ্য সংরক্ষণ, রূপান্তর এবং পরিবেশন অন্তর্ভুক্ত। "
           "প্রতিটি পর্যবেক্ষণের সঙ্গে ইনপুট, বিন্যাস ও অনিশ্চয়তা লেখা হয়। "
           "প্রথমবার ও পরবর্তীবার পড়ার ফল সমান নয়; একই অবস্থায় তুলনা করা উচিত।"),
    "ar": ("ملاحظات هندسية ميدانية", "القياس وإعادة التجربة",
           "يميز النظام الموثوق بين زمن الاستجابة المتوقع والزمن المقاس فعلياً. "
           "يشمل الاختبار الفهرسة والتخزين وتحويل البيانات وتسليم المحتوى. "
           "نسجل المدخلات والإعدادات وعدم اليقين لكل ملاحظة. "
           "تختلف القراءة الأولى عن القراءة اللاحقة ولذلك نقارن الظروف المتكافئة."),
}
def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()

def save(path, data):
    path.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n")

def available():
    return int(next(x.split()[1] for x in Path("/proc/meminfo").read_text().splitlines()
                    if x.startswith("MemAvailable:"))) * 1024

def guard():
    runner.require(available() >= 1536*MIB, "host MemAvailable below 1.5 GiB")
    runner.require(shutil.disk_usage(BASE).free >= 4*1024*MIB, "free disk below 4 GiB")

def fence(kind, body):
    return FENCE + kind + "\n" + body + "\n" + FENCE + "\n\n"

def png(path, seed, width, height):
    # Deterministic chart-like raster with smooth regions, grid and textured areas.
    rng = random.Random(seed)
    rows = bytearray()
    for y in range(height):
        rows.append(0)
        for x in range(width):
            noise = rng.randrange(12)
            band = (x // 64 + y // 48 + seed) % 5
            if x % 80 < 2 or y % 60 < 2:
                rows.extend((40, 50, 65))
            else:
                rows.extend(((x//4 + band*19 + noise)%256,
                             (y//3 + band*27 + noise)%256,
                             (90+band*23+noise)%256))
    def chunk(kind, data):
        return struct.pack(">I", len(data))+kind+data+struct.pack(">I", zlib.crc32(kind+data))
    path.write_bytes(b"\x89PNG\r\n\x1a\n"+chunk(b"IHDR", struct.pack(">IIBBBBB",width,height,8,2,0,0,0))
                     +chunk(b"IDAT",zlib.compress(rows,6))+chunk(b"IEND",b""))

def generate(source, count):
    source.mkdir()
    for n in range(count):
        guard()
        slug = f"heavy-{n:04d}"
        article = source / slug
        article.mkdir()
        assets = article / "assets"
        assets.mkdir()
        png(assets/"overview.png", n*2, 640, 360)
        png(assets/"detail.png", n*2+1, 480, 270)
        locales = {}
        for lang, (title, section, prose) in TEXT.items():
            locales[lang] = {"source":lang+".md","title":f"{title} {n:04d}"}
            body = [f"heavyidentifier{n:04d} heavypotato\n\n", fence("potato-toc","nested"),
                    f"![{title} overview](assets/overview.png)\n\n",
                    "Inline model: \\(x^2+1\\).\n\n",
                    fence("math",r"\sum_{i=1}^n i = \frac{n(n+1)}{2}"),
                    fence("mermaid","flowchart TD\nA[Source] --> B[Compile]\nA --> C[Validate]"),
                    fence("dot",'digraph Pipeline {\nA [label="Source"];\nB [label="Storage"];\nA -> B;\n}'),
                    fence("plantuml","@startuml\nparticipant Client\nparticipant Server\nClient -> Server: Heavy sequence\nServer --> Client: Reply\n@enduml"),
                    fence("potato-callout",json.dumps({"kind":"note","title":"Synthetic fixture","body":section},ensure_ascii=False))]
            for j in range(24):
                body.append(f"## {section} {j+1:02d}\n\n")
                for k in range(5):
                    body.append(f"{prose} **{n:04d}-{j:02d}-{k:02d}**. "
                                f"Sample {n*1000+j*5+k}, cohort {j%7}, window {k+1}.\n\n")
                if j%4==0:
                    body.append("| Metric | Count | Window |\n| --- | ---: | ---: |\n"+
                                "".join(f"| sample-{r} | {n*73+j*11+r} | {r+1} |\n" for r in range(10))+"\n")
                    body.append(fence("go",f"func sample{j}(values []int) int {{\n    total := {n+j}\n    for _, value := range values {{\n        total += value\n    }}\n    return total\n}}"))
                if j==12:
                    body.append(f"![{title} detail](assets/detail.png)\n\n")
            body.append(f"## {section} final\n\nheavyend{n:04d}\n")
            (article/(lang+".md")).write_text("".join(body),encoding="utf-8")
        save(article/"metadata.json",{"id":slug,"status":"published","author":"Synthetic fixture",
            "dialect":"rich","locales":locales,"render":"ssg","indexable":True,
            "publication":{"publishAt":"2020-01-01T00:00:00Z"}})
    files = list(source.rglob("*"))
    md = [p.stat().st_size for p in files if p.suffix==".md"]
    return {"source_bytes":sum(p.stat().st_size for p in files if p.is_file()),
            "markdown_bytes":sum(md),"min_article_bytes":min(md),"max_article_bytes":max(md),
            "image_bytes":sum(p.stat().st_size for p in files if p.suffix==".png"),
            "images":count*2,"entries":count*3}

def scope(unit,cpu,mib,cmd):
    return ["systemd-run","--user","--scope","--quiet",f"--unit={unit}",
            f"-pCPUQuota={int(cpu*100)}%",f"-pMemoryMax={mib}M","-pMemorySwapMax=0",
            "-pTasksMax=128","--",*map(str,cmd)]

def stop(unit):
    subprocess.run(["systemctl","--user","stop",unit],capture_output=True,timeout=15)

def compile_child(work):
    cg=runner.cgroup_for(os.getpid())
    limits=runner.limits(cg,1,768)
    start=time.monotonic()
    env=dict(os.environ,GOMAXPROCS="1")
    with (work/"compile.log").open("wb") as log:
        try:
            p=subprocess.run([str(BASE/"site-tool"),"content","--root",str(work/"source"),
                "--workers","1","pack",str(work/"content.pack"),str(work/"checkpoints")],
                env=env,stdout=log,stderr=subprocess.STDOUT,timeout=180)
            code=p.returncode
        except subprocess.TimeoutExpired:
            code=124
    save(work/"compile-metrics.json",{"seconds":time.monotonic()-start,"exit":code,
        "max_single_child_rss_bytes":resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss*1024,
        "limits":limits,"cgroup":runner.sample(cg,os.getpid())})
    return code

def compile_case(work):
    unit=f"potato-heavy-{os.getpid()}-{work.name}-compile.scope"
    with (work/"scope.log").open("wb") as log:
        p=subprocess.Popen(scope(unit,1,768,[sys.executable,__file__,"--compile-child",work]),
                           stdout=log,stderr=subprocess.STDOUT)
        try:
            deadline=time.monotonic()+190
            while p.poll() is None:
                guard()
                if time.monotonic()>deadline:
                    raise RuntimeError("compile scope deadline")
                time.sleep(.25)
            return p.returncode
        finally:
            if p.poll() is None:
                stop(unit)
                p.wait(timeout=15)

def serve_child(work):
    (work/"pid").write_text(str(os.getpid()))
    os.execv(str(BASE/"server"),[str(BASE/"server"),"-config",str(work/"config.json")])

def spec(name,path,contains=(),excludes=(),encoding="identity"):
    return {"name":name,"path":path,"contains":list(contains),"excludes":list(excludes),
            "headers":{"Accept-Encoding":encoding},"expect_headers":{"Cache-Control":"no-store"},
            "absent_headers":["Set-Cookie"]}

def trial(work,package,sha,n,cpu,mib,seconds):
    work.mkdir()
    guard()
    with socket.socket() as sock:
        sock.bind(("127.0.0.1",0))
        port=sock.getsockname()[1]
    save(work/"config.json",{"listen":f"127.0.0.1:{port}","apiEnabled":True,
         "packedContent":True,"contentPackage":str(package),"contentSHA256":sha,"packedCacheMiB":0})
    unit=f"potato-heavy-{os.getpid()}-{work.parent.name}-{work.name}.scope"
    result={"cpu":cpu,"memory_mib":mib,"passed":False,"port":port}
    with (work/"server.log").open("wb") as log:
        started=time.monotonic()
        p=subprocess.Popen(scope(unit,cpu,mib,[sys.executable,__file__,"--serve-child",work]),
                           stdout=log,stderr=subprocess.STDOUT)
        try:
            for _ in range(100):
                if p.poll() is not None:
                    raise RuntimeError("server exited before readiness")
                if (work/"pid").exists():
                    try:
                        pid=int((work/"pid").read_text())
                        cg=runner.cgroup_for(pid)
                        result["limits"]=runner.limits(cg,cpu,mib)
                        runner.request(port,{"path":"/readyz","contains":["ready"]})
                        break
                    except (OSError,ValueError,RuntimeError):
                        pass
                time.sleep(.1)
            else:
                raise RuntimeError("readiness/limit verification failed")
            result["startup_seconds"]=time.monotonic()-started
            result["before"]=runner.sample(cg,pid)
            routes=[]
            checks=[]
            # Validate every locale of first/middle/last article, all profiles.
            for i in sorted({0,n//2,n-1}):
                for lang in TEXT:
                    slug=f"heavy-{i:04d}"
                    marker=f"heavyend{i:04d}"
                    base=f"/strict/{lang}/blog/{slug}"
                    for view in ("terminal","lightweight","enhanced"):
                        terminal=view=="terminal"
                        s=spec(f"{lang}-{view}",base+"?view="+view,
                            (marker,"<table","<pre","Heavy sequence")+
                            (() if terminal else ("<math","<svg","<img")),
                            ("<math","<svg","<img") if terminal else ())
                        response=runner.request(port,s)
                        parser=runner.Resources()
                        parser.feed(response["body"].decode())
                        images=[u for u in parser.urls if "/assets/" in u and u.endswith(".png")]
                        if terminal:
                            runner.require(not parser.urls,"terminal contains resources")
                        else:
                            runner.require(len(set(images))>=2,"missing local image URLs")
                        gz=runner.request(port,{**s,"headers":{"Accept-Encoding":"gzip"}})
                        runner.require(gz["body"]==response["body"],"gzip/identity mismatch")
                        for u in set(images):
                            runner.require(u.startswith("/strict/"),"non-strict image URL")
                            img=runner.request(port,spec("image",u))
                            runner.require(img["headers"].get("content-type","").startswith("image/png")
                                           and img["body"].startswith(b"\x89PNG\r\n\x1a\n"),"invalid PNG")
                        checks.append({"path":s["path"],"identity_bytes":response["wire_bytes"],
                            "gzip_bytes":gz["wire_bytes"],"gzip_encoding":gz["headers"].get("content-encoding"),
                            "image_count":len(set(images))})
                    if i in (0,n-1):
                        routes.append(spec(f"article-{lang}",base+"?view=lightweight",(marker,),encoding="gzip"))
            last=f"heavy-{n-1:04d}"
            for lang in TEXT:
                s=spec(f"search-{lang}",f"/strict/{lang}/search?q="+urllib.parse.quote(f"heavyidentifier{n-1:04d}"),
                       (f"/strict/{lang}/blog/{last}",))
                runner.request(port,s)
                routes.append(s)
            result["checks"]=checks
            result["route_count"]=len(routes)
            guard()
            result["paced"]=runner.load(port,routes,2,seconds,20,fail_fast=True)
            if result["paced"]["errors"]:
                raise RuntimeError("paced errors; stress skipped")
            guard()
            result["stress"]=runner.load(port,routes,4,seconds,None,fail_fast=True)
            result["after"]=runner.sample(cg,pid)
            runner.limits(cg,cpu,mib)
            runner.request(port,{"path":"/readyz","contains":["ready"]})
            result["passed"]=all(result[k]["errors"]==0 and result[k]["successes"]>0 for k in ("paced","stress")) and not any(
                result["after"]["memory_events"].get(k,0) for k in ("oom","oom_kill"))
        except Exception as exc:
            result["error"]=str(exc)
        finally:
            if p.poll() is None:
                stop(unit)
                p.wait(timeout=15)
            result["scope_exit"]=p.returncode
    save(work/"result.json",result)
    return result

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--counts",type=int,nargs="+",default=[3,9])
    parser.add_argument("--seconds",type=int,default=4,choices=range(3,11))
    parser.add_argument("--run",default="run-001")
    args=parser.parse_args()
    if not all(1<=x<=12 for x in args.counts) or sorted(set(args.counts))!=args.counts:
        parser.error("counts must be ascending, unique, 1..12")
    if not args.run.startswith("run-") or not args.run[4:].isdigit():
        parser.error("run must be run-NNN")
    out=BASE/args.run
    out.mkdir()
    report={"binary_sha256":digest(BASE/"server"),"compiler_sha256":digest(BASE/"site-tool"),
            "harness_sha256":digest(Path(__file__)),"runner_sha256":digest(ROOT/"potatotest/runner.py"),
            "host":runner.platform.platform(),"available_start_bytes":available(),
            "disk_free_start_bytes":shutil.disk_usage(BASE).free,"seconds":args.seconds,"cases":[]}
    save(out/"report.json",report)
    for n in args.counts:
        row={"articles":n}
        report["cases"].append(row)
        work=out/str(n)
        work.mkdir()
        try:
            row.update(generate(work/"source",n))
            print("compile",n,row["markdown_bytes"],flush=True)
            row["compile_scope_exit"]=compile_case(work)
            if (work/"compile-metrics.json").exists():
                row["compile"]=json.loads((work/"compile-metrics.json").read_text())
            runner.require(row["compile_scope_exit"]==0,"pack failed")
            package=work/"content.pack"
            sha=digest(package)
            row.update(package_bytes=package.stat().st_size,package_sha256=sha)
            verify=runner.command(str(BASE/"site-tool"),"content","verify-pack",str(package),sha,timeout=30)
            row["verify"]=verify
            runner.require(verify==f"Verified {n*3} packed entries","entry count mismatch")
            row["trials"]=[]
            for cpu,mib in ((1,128),(.25,64)):
                t=trial(work/f"cpu-{cpu}-ram-{mib}",package,sha,n,cpu,mib,args.seconds)
                row["trials"].append(t)
                save(out/"report.json",report)
                print("trial",n,cpu,mib,t["passed"],t.get("error",""),flush=True)
                if not t["passed"]:
                    break
            if not all(t["passed"] for t in row["trials"]):
                break
        except Exception as exc:
            row["error"]=str(exc)
            print("stopped:",exc,flush=True)
            break
        finally:
            save(out/"report.json",report)
    print(out/"report.json",flush=True)
    return 0 if len(report["cases"])==len(args.counts) and all(
        "error" not in r and len(r.get("trials",[]))==2 and all(t["passed"] for t in r["trials"])
        for r in report["cases"]) else 1

if __name__=="__main__":
    if len(sys.argv)==3 and sys.argv[1]=="--compile-child":
        sys.exit(compile_child(Path(sys.argv[2])))
    if len(sys.argv)==3 and sys.argv[1]=="--serve-child":
        serve_child(Path(sys.argv[2]))
    sys.exit(main())
