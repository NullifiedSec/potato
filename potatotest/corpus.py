#!/usr/bin/env python3
"""Synthetic corpus and exploratory resource-floor tests; local only."""
import argparse
import hashlib
import json
import pathlib
import shutil
import subprocess
import time
import urllib.parse
from datetime import datetime, timezone

import runner

P = pathlib.Path
TEXT = {
    "en": ("Synthetic potato article", "A synthetic engineering article about memory, indexes, and native delivery."),
    "bn": ("পরীক্ষামূলক আলুর নিবন্ধ", "মেমরি ও অনুসন্ধান নিয়ে পরীক্ষামূলক বাংলা নিবন্ধ।"),
    "ar": ("مقال البطاطا التجريبي", "مقال عربي تجريبي عن الذاكرة والبحث وتسليم المحتوى."),
}

def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()

def save(output, report):
    (output / "report.json").write_text(json.dumps(report, indent=2, ensure_ascii=False) + "\n")

def generate(root, articles):
    root.mkdir()
    for n in range(articles):
        slug = f"synthetic-{n:05d}"
        article = root / slug
        article.mkdir()
        locales = {}
        for locale, (title, text) in TEXT.items():
            locales[locale] = {"source": locale + ".md", "title": f"{title} {n:05d}"}
            (article / (locale + ".md")).write_text(
                f"## {title}\n\n{text}\n\ncorpuspotato identifier{n:05d} cohort{n%10}.\n\n"
                f"- Publication policy\n- Index lookup\n- Native HTML\n\n"
                f"**{text}**\n\n| Metric | Fixture |\n| --- | --- |\n| Number | {n} |\n",
                encoding="utf-8")
        (article / "metadata.json").write_text(json.dumps({
            "id": slug, "status": "published", "author": "Synthetic fixture",
            "dialect": "extended", "locales": locales,
            "publication": {"publishAt": "2020-01-01T00:00:00Z"},
        }, ensure_ascii=False), encoding="utf-8")

def build(tool, output, articles):
    work = output / str(articles * 3)
    work.mkdir()
    root = work / "source"
    generate(root, articles)
    package = work / "content.json"
    begin = time.monotonic()
    peak = 0
    with (work / "compile.log").open("wb") as log:
        proc = subprocess.Popen([str(tool), "content", "--root", str(root), "package", str(package)],
                                stdout=log, stderr=subprocess.STDOUT)
        while proc.poll() is None:
            try:
                for line in P(f"/proc/{proc.pid}/status").read_text().splitlines():
                    if line.startswith("VmHWM:"):
                        peak = max(peak, int(line.split()[1]) * 1024)
            except FileNotFoundError:
                pass
            if time.monotonic() - begin > 240:
                proc.kill()
                proc.wait()
                break
            time.sleep(.05)
    result = {"articles": articles, "entries": articles * 3, "compile_seconds": time.monotonic()-begin,
              "sampled_compiler_peak_rss_bytes": peak, "exit": proc.returncode,
              "log": (work / "compile.log").read_text()[-2000:]}
    if proc.returncode == 0:
        result.update(package_bytes=package.stat().st_size, package_sha256=digest(package))
        subprocess.run([str(tool), "content", "verify", str(package), result["package_sha256"]], check=True)
    return result

def image_for(output, row, binary):
    work = output / str(row["entries"])
    shutil.copyfile(binary, work / "site")
    (work / "site").chmod(0o755)
    (work / "config.json").write_text(json.dumps({"listen":"0.0.0.0:8080", "apiEnabled":True,
        "contentPackage":"/content.json", "contentSHA256":row["package_sha256"]}))
    (work / "Containerfile").write_text("FROM scratch\nCOPY --chown=65532:65532 site /site\n"
        "COPY --chown=65532:65532 config.json /config.json\n"
        "COPY --chown=65532:65532 content.json /content.json\nUSER 65532:65532\nEXPOSE 8080\n"
        'ENTRYPOINT ["/site","-config","/config.json"]\n')
    tag = "localhost/potato-corpus:" + row["package_sha256"][:12] + "-" + digest(binary)[:12]
    # A separate build context excludes the generated source tree.
    ctx = work / "image"
    ctx.mkdir()
    for name in ("site", "config.json", "content.json", "Containerfile"):
        shutil.copyfile(work / name, ctx / name)
        (ctx / name).chmod((work / name).stat().st_mode & 0o777)
    if subprocess.run(["podman","image","exists",tag]).returncode != 0:
        runner.command("podman","build","--network","none","--pull=never","-t",tag,str(ctx),timeout=90)
    return runner.command("podman","image","inspect","--format","{{.Id}}",tag)

def routes(articles):
    last = f"synthetic-{articles-1:05d}"
    middle = f"synthetic-{articles//2:05d}"
    q = urllib.parse.quote("corpuspotato identifier"+f"{articles-1:05d}")
    return [
        {"name":"article-first","path":"/strict/en/blog/synthetic-00000?view=terminal","contains":["identifier00000"]},
        {"name":"article-last","path":"/strict/ar/blog/"+last+"?view=lightweight","contains":["identifier"+f"{articles-1:05d}"]},
        {"name":"search-unique","path":"/strict/en/search?q="+q,"contains":["/strict/en/blog/"+last]},
        {"name":"search-common","path":"/strict/bn/search?q=corpuspotato","contains":["/strict/bn/blog/synthetic-00000"]},
        {"name":"api-detail","path":"/strict/api/v1/en/articles/"+middle,"contains":[middle]},
        {"name":"api-search","path":"/strict/api/v1/en/search?q=corpuspotato&limit=20","contains":["synthetic-00000"]},
        {"name":"ssr","path":"/demo/ssr?view=terminal","contains":["Rendered on request"]},
    ]

def trial(image, articles, cpu, mib, seconds):
    result={"cpu":cpu,"memory_mib":mib,"passed":False,"operational":False}
    cid=None
    try:
        start=time.monotonic()
        cid=runner.command("podman","run","-d","--pull=never","--read-only","--cap-drop=all",
            "--security-opt=no-new-privileges","--pids-limit=128",f"--cpus={cpu}",
            f"--memory={mib}m",f"--memory-swap={mib}m","-p","127.0.0.1::8080",image)
        pid=int(runner.command("podman","inspect","--format","{{.State.Pid}}",cid))
        if pid <= 0: raise RuntimeError("container exited before observation")
        cg=runner.cgroup_for(pid)
        result["limits"]=runner.limits(cg,cpu,mib)
        port=int(runner.command("podman","port",cid,"8080/tcp").rsplit(":",1)[1])
        for _ in range(80):
            try:
                runner.request(port,{"path":"/readyz","contains":["ready"]})
                break
            except Exception:
                if not P(f"/proc/{pid}").exists(): raise RuntimeError("process exited during startup")
                time.sleep(.1)
        else: raise RuntimeError("readiness failed")
        result["startup_seconds"]=time.monotonic()-start
        result["before"]=runner.sample(cg,pid)
        checks=routes(articles)
        for spec in checks:
            r=runner.request(port,spec)
            runner.require(r["headers"]["cache-control"]=="no-store","cache policy regression")
        runner.request(port,{"path":"/strict/en/blog/not-present","status":404})
        result["functional_checks"]=len(checks)+1
        result["paced"]=runner.load(port,checks,4,seconds,40,fail_fast=True)
        if result["paced"]["errors"]:
            raise RuntimeError("paced load failed; stress phase skipped")
        result["stress"]=runner.load(port,checks,8,seconds,None,fail_fast=True)
        result["after"]=runner.sample(cg,pid)
        runner.limits(cg,cpu,mib)
        runner.request(port,{"path":"/readyz","contains":["ready"]})
        events=result["after"]["memory_events"]
        result["operational"]=all(result[p]["errors"]==0 and result[p]["successes"]>0 for p in ("paced","stress")) and not events.get("oom",0) and not events.get("oom_kill",0)
        result["gates"]={
            "readiness_rss_under_20mib":result["before"]["process_rss_bytes"]<20*1048576,
            "no_oom_or_http_errors":result["operational"],
            "paced_90pct":result["paced"]["successes"]>=seconds*40*.90,
            "all_paced_routes_p95_under_10ms":all(
                result["paced"]["routes"].get(s["name"],{}).get("samples",0)>=20
                and result["paced"]["routes"][s["name"]]["p95_ms"]<10 for s in checks),
        }
        result["passed"]=all(result["gates"].values())
    except Exception as e:
        result["error"]=str(e)
    finally:
        if cid:
            try:
                result["state"]=json.loads(runner.command("podman","inspect","--format","{{json .State}}",cid))
                if result["state"]["Running"]: runner.command("podman","stop","--time","12",cid,timeout=20)
                runner.command("podman","rm",cid)
                result["container_removed"]=True
            except Exception as e:
                result["cleanup_error"]=str(e)
    return result

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--output",type=P,required=True)
    p.add_argument("--binary",type=P,required=True)
    p.add_argument("--articles",type=int,nargs="+",default=[10,50,100,334])
    p.add_argument("--seconds",type=int,default=5,choices=range(5,31))
    a=p.parse_args()
    if not all(1<=n<=1000 for n in a.articles): p.error("article count must be 1..1000")
    a.output.mkdir(parents=True)
    output=a.output.resolve()
    binary=a.binary.resolve()
    tool=output/"site-tool"
    subprocess.run(["go","build","-trimpath","-o",str(tool),"./cmd/site"],check=True)
    report={"utc":datetime.now(timezone.utc).isoformat(),"binary_sha256":digest(binary),
            "tool_sha256":digest(tool),"harness_sha256":digest(P(__file__)),
            "runner_sha256":digest(P(runner.__file__)),"host":runner.platform.platform(),"rootless":runner.command("podman","info","--format","{{.Host.Security.Rootless}}"),
            "seconds_per_phase":a.seconds,"builds":[],"trials":[]}
    runner.require(report["rootless"]=="true","rootless Podman required")
    save(output,report)
    for n in a.articles:
        print("Compiling",n*3,"localized entries",flush=True)
        row=build(tool,output,n)
        report["builds"].append(row)
        save(output,report)
        print(json.dumps(row),flush=True)
    good=[r for r in report["builds"] if r["exit"]==0]
    for row in good:
        image=image_for(output,row,binary)
        row["image_id"]=image
        save(output,report)
        # Standard profiles across all accepted corpora. Smaller quota and memory
        # are exploratory, never substitutes for standard qualification gates.
        profiles=[(1.,128),(.25,64)]
        if row is good[0]: profiles.extend([(.25,32),(.25,24),(.25,16),(.25,8),(.1,24)])
        for cpu,mib in profiles:
            print("Trial",row["entries"],cpu,mib,flush=True)
            r=trial(image,row["articles"],cpu,mib,a.seconds)
            r["entries"]=row["entries"]
            report["trials"].append(r)
            save(output,report)
            print(json.dumps({k:v for k,v in r.items() if k not in ("paced","stress","state")}),flush=True)
    print("Report:",output/"report.json",flush=True)

if __name__=="__main__":
    main()
