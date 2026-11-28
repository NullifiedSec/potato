#!/bin/sh
# Fetch exactly the pinned npm tarball; extract only its standalone browser JS.
set -eu
cd "$(dirname "$0")/.."
mkdir -p .build/scalar
tmp=$(mktemp -d .build/scalar/.download.XXXXXXXX)
trap 'rm -f "$tmp/scalar-api-reference-1.83.0.tgz" "$tmp/standalone.js"; rmdir "$tmp" 2>/dev/null || true' EXIT
trap 'exit 1' HUP INT TERM
npm pack --silent @scalar/api-reference@1.83.0 --ignore-scripts --pack-destination "$tmp" >/dev/null
python3 - "$tmp" <<'PY'
import base64, hashlib, pathlib, sys, tarfile
tmp=pathlib.Path(sys.argv[1])
archive=tmp/'scalar-api-reference-1.83.0.tgz'
expected='99bmpoQ+BB1SrRvJGrWeJ3E05GOeIV8hpyqzrVXGL4kTdHbBIzHwVM4DsUWFkqpREGQE9C+cvTm+f4DnLdMvIA=='
assert base64.b64encode(hashlib.sha512(archive.read_bytes()).digest()).decode()==expected, 'npm archive integrity mismatch'
with tarfile.open(archive,'r:gz') as tar:
 member=tar.getmember('package/dist/browser/standalone.js')
 assert member.isfile() and member.size==4654135
 data=tar.extractfile(member).read()
dest=pathlib.Path('.build/scalar/standalone-1.83.0.js')
try:
 with dest.open('xb') as f:f.write(data)
except FileExistsError:
 assert dest.read_bytes()==data,'existing Scalar bundle differs; inspect it'
print(str(dest.resolve()))
print('SHA-256:',hashlib.sha256(data).hexdigest())
PY
