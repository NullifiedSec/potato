#!/usr/bin/env python3
"""Explicit build-only staging of trusted local assets; never changes source files."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import tempfile
import xml.etree.ElementTree as ET

HERE=Path(__file__).resolve().parent
MAX_INPUT=8<<20
MAX_OUTPUT=8<<20
SVG_NS="http://www.w3.org/2000/svg"
SVG_TAGS={"svg","g","path","rect","circle","ellipse","line","polyline","polygon","title","desc"}
SVG_ATTRS={"viewBox","width","height","x","y","x1","x2","y1","y2","cx","cy","r","rx","ry","d","points","fill","stroke","stroke-width","stroke-linecap","stroke-linejoin","fill-rule","clip-rule","opacity","fill-opacity","stroke-opacity","transform"}
NUMERIC=re.compile(r"^[0-9eE+.,% -]+$")
PATH_DATA=re.compile(r"^[MmZzLlHhVvCcSsQqTtAa0-9eE+., -]+$")
TRANSFORM=re.compile(r"^(?:(?:matrix|translate|scale|rotate|skewX|skewY)\([0-9eE+., -]+\)\s*)+$")
PAINT=re.compile(r"^(?:none|currentColor|#[0-9a-fA-F]{3,8}|[a-zA-Z]{1,24})$")
def command(args,*,data=None,timeout=30):
    return subprocess.run(args,input=data,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=timeout,check=True).stdout
def read_regular(path,cap=MAX_INPUT):
    info=path.lstat()
    if not stat.S_ISREG(info.st_mode) or not 0<info.st_size<=cap:raise ValueError("expected bounded regular input")
    with path.open("rb") as f:data=f.read(cap+1)
    if len(data)>cap:raise ValueError("input too large")
    return data
def safe_svg(raw):
    if len(raw)>256*1024:raise ValueError("SVG too large")
    # Explicitly exclude declarations, processing instructions, entities and
    # arbitrary namespaces. No foreign content, CSS, animation or references.
    if b"<!" in raw or b"<?" in raw or b"\x00" in raw:raise ValueError("SVG declarations not permitted")
    root=ET.fromstring(raw.decode("utf-8","strict"))
    if root.tag!="{"+SVG_NS+"}svg":raise ValueError("expected namespaced SVG root")
    count=0
    def check(el,depth):
        nonlocal count
        count+=1
        if depth>16 or count>512:raise ValueError("SVG complexity cap")
        tag=el.tag.removeprefix("{"+SVG_NS+"}")
        if tag not in SVG_TAGS or el.tag!="{"+SVG_NS+"}"+tag:raise ValueError("unsupported SVG element")
        if tag=="svg" and depth!=0:raise ValueError("nested SVG")
        if (el.text or "").strip() and tag not in {"title","desc"}:raise ValueError("unexpected text")
        if (el.tail or "").strip():raise ValueError("unexpected tail")
        if tag in {"title","desc"} and len(el):raise ValueError("nested text")
        for k,v in el.attrib.items():
            if k not in SVG_ATTRS or len(v)>8192:raise ValueError("unsupported SVG attribute")
            if k in {"fill","stroke"}:ok=bool(PAINT.fullmatch(v))
            elif k=="d":ok=bool(PATH_DATA.fullmatch(v))
            elif k=="transform":ok=bool(TRANSFORM.fullmatch(v))
            elif k in {"stroke-linecap","stroke-linejoin","fill-rule","clip-rule"}:ok=v in {"butt","round","square","miter","bevel","nonzero","evenodd"}
            else:ok=bool(NUMERIC.fullmatch(v))
            if not ok:raise ValueError("unsupported SVG attribute value")
            if k not in {"fill","stroke","stroke-linecap","stroke-linejoin","fill-rule","clip-rule"}:
                for number in re.findall(r"[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?",v):
                    if abs(float(number))>1_000_000:raise ValueError("SVG geometry exceeds budget")
        for child in el:check(child,depth+1)
    check(root,0)
    ET.register_namespace("",SVG_NS)
    return ET.tostring(root,encoding="utf-8",short_empty_elements=True)
def css(path,raw):
    if path.suffix not in {".scss",".css"}:raise ValueError("expected CSS or SCSS")
    # Trusted local build input, imports resolved by Sass. No runtime JS.
    result=command(["node",str(HERE/"style.cjs"),str(path.resolve())],timeout=30)
    if read_regular(path)!=raw:raise ValueError("stylesheet changed during compilation")
    if not result or len(result)>MAX_OUTPUT:raise ValueError("invalid CSS output")
    return [("css",result,{})]
def image(path,raw,work):
    fmt={".png":"PNG",".jpg":"JPEG",".jpeg":"JPEG"}.get(path.suffix.lower())
    if fmt is None:raise ValueError("only PNG/JPEG input accepted")
    # Trusted local input only. Explicit coder selection avoids SVG and URL delegates.
    limits=["-limit","thread","2","-limit","memory","128MiB","-limit","map","256MiB","-limit","disk","0","-limit","width","4096","-limit","height","4096"]
    def info(data,coder):
        lines=command(["magick","identify",*limits,"-ping","-format","%w %h %m\n",coder+":-"],data=data).decode().splitlines()
        if len(lines)!=1:raise ValueError("expected one raster frame")
        w,h,actual=lines[0].split()
        w,h=int(w),int(h)
        if actual!=coder or not 0<w<=4096 or not 0<h<=4096 or w*h>12_000_000:raise ValueError("invalid image dimensions or format")
        return w,h
    info(raw,fmt)
    oriented=command(["magick",*limits,fmt+":-","-auto-orient","-format","%w %h %[opaque]","info:"],data=raw).decode().split()
    if len(oriented)!=3:raise ValueError("expected one oriented frame")
    w,h=int(oriented[0]),int(oriented[1])
    if not 0<w<=4096 or not 0<h<=4096 or w*h>12_000_000:raise ValueError("oriented dimensions exceed budget")
    transparent=oriented[2].lower()=="false"
    rows=[]
    widths=sorted({min(w,n) for n in (480,960,w)})
    for width in widths:
        for ext,coder,quality in [("png" if fmt=="PNG" else "jpg",fmt,"82"),("webp","WEBP","80"),("avif","AVIF","55")]:
            # ImageMagick's AVIF coder may identify the file as HEIC.
            output=work/("candidate."+ext)
            command(["magick",*limits,fmt+":-","-auto-orient","-strip","-resize",f"{width}x>","-quality",quality,coder+":"+str(output)],data=raw,timeout=45)
            data=read_regular(output,MAX_OUTPUT)
            if ext=="avif":
                if data[4:8]!=b"ftyp" or b"avif" not in data[8: min(len(data),int.from_bytes(data[:4],"big"))]:raise ValueError("not AVIF")
                command(["avifdec","--info",str(output)],timeout=30)
            actual=command(["magick","identify",*limits,"-ping","-format","%w %h %m\n",str(output)]).decode().splitlines()
            if len(actual)!=1:raise ValueError("invalid derivative frame count")
            ww,hh,kind=actual[0].split();ww,hh=int(ww),int(hh)
            if kind not in ({"AVIF","HEIC"} if ext=="avif" else {coder}) or not 0<ww<=width or not 0<hh<=4096:raise ValueError("invalid derivative")
            # Force a full decode, not just header inspection.
            opaque=command(["magick",*limits,str(output),"-format","%[opaque]","info:"],timeout=30).decode().lower()
            if transparent and opaque!="false":raise ValueError("derivative lost transparency")
            rows.append((ext,data,{"width":ww,"height":hh,"mime":{"png":"image/png","jpg":"image/jpeg","webp":"image/webp","avif":"image/avif"}[ext]}))
    return rows
def font(path,raw,work,unicodes):
    if path.suffix.lower() not in {".ttf",".otf"}:raise ValueError("expected TTF or OTF")
    if raw[:4] not in {b"\x00\x01\x00\x00",b"OTTO"}:raise ValueError("expected single SFNT font")
    source=work/("font"+path.suffix.lower());source.write_bytes(raw)
    if unicodes:
        if not re.fullmatch(r"U\+[0-9A-Fa-f]{1,6}(?:-[0-9A-Fa-f]{1,6})?(?:,U\+[0-9A-Fa-f]{1,6}(?:-[0-9A-Fa-f]{1,6})?)*",unicodes):raise ValueError("expected explicit U+ ranges")
        # Compile a small helper against the installed HarfBuzz subset API.
        # No new runtime dependency; explicit ranges, layout closure, cmap check.
        flags=command(["pkg-config","--cflags","--libs","harfbuzz-subset"]).decode()
        import shlex
        helper=work/"subset"
        command(["cc","-std=c11","-O2","-Wall","-Wextra","-Werror",str(HERE/"subset.c"),"-o",str(helper),*shlex.split(flags)],timeout=30)
        subset=work/("subset"+path.suffix.lower())
        detail=command([str(helper),str(source),str(subset),unicodes],timeout=30).decode().strip()
        command(["woff2_compress",str(subset)])
        dest=subset.with_suffix(".woff2")
    else:
        detail="full source font"
        command(["woff2_compress",str(source)])
        dest=source.with_suffix(".woff2")
    data=read_regular(dest,MAX_OUTPUT)
    if data[:4]!=b"wOF2":raise ValueError("invalid WOFF2 output")
    command(["woff2_decompress",str(dest)])
    return [("woff2",data,{"subset":bool(unicodes),"unicodeRanges":unicodes or "all source glyphs","coverage":detail})]
def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("kind",choices=("css","image","svg","font"))
    parser.add_argument("source",type=Path)
    parser.add_argument("output",type=Path,help="new output directory; never overwrite")
    parser.add_argument("--unicodes",help="font subset ranges; requires HarfBuzz development library")
    a=parser.parse_args()
    if a.unicodes and a.kind!="font":parser.error("--unicodes is font-only")
    if a.output.exists() or a.output.is_symlink():parser.error("output already exists")
    raw=read_regular(a.source)
    with tempfile.TemporaryDirectory(prefix="asset-stage-") as tmp:
        work=Path(tmp)
        if a.kind=="css":rows=css(a.source,raw)
        elif a.kind=="image":rows=image(a.source,raw,work)
        elif a.kind=="font":rows=font(a.source,raw,work,a.unicodes)
        else:rows=[("svg",safe_svg(raw),{})]
        if read_regular(a.source)!=raw:raise ValueError("source changed during build")
        # A manifest is the completion marker. Output is never implicitly served.
        a.output.mkdir(mode=0o700)
        manifest={"kind":a.kind,"sourceSHA256":hashlib.sha256(raw).hexdigest(),"sourceBytes":len(raw),"assets":[]}
        seen=set()
        for ext,data,meta in rows:
            digest=hashlib.sha256(data).hexdigest()
            name=digest+"."+ext
            if name in seen:continue
            seen.add(name)
            with (a.output/name).open("xb") as f:f.write(data)
            manifest["assets"].append({"file":name,"sha256":digest,"bytes":len(data),**meta})
        with (a.output/"manifest.json").open("x") as f:json.dump(manifest,f,indent=2);f.write("\n")
        print(json.dumps(manifest,indent=2))
if __name__=="__main__":main()
