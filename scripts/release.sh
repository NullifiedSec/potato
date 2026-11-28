#!/bin/sh
# Stage a native, immutable release locally; never activate or upload it.
set -eu
cd "$(dirname "$0")/.."
umask 022
export CGO_ENABLED=0 GOTOOLCHAIN=local
: "${GO:=go}"
"$GO" version
root=".build/releases"
mkdir -p "$root"
stage=$(mktemp -d "$root/.stage.XXXXXXXX")
trap 'rm -f "$stage/site" "$stage/config.json" "$stage/Containerfile" "$stage/BUILD.txt" "$stage/SHA256SUMS"; rmdir "$stage" 2>/dev/null || true' EXIT
trap 'exit 1' HUP INT TERM
"$GO" build -mod=readonly -trimpath -buildvcs=false -o "$stage/site" ./cmd/server
cp deploy/container.json "$stage/config.json"
cp deploy/Containerfile "$stage/Containerfile"
{
	"$GO" version
	"$GO" env GOOS GOARCH CGO_ENABLED
	"$GO" version -m "$stage/site" | sed '1d'
	printf 'Content SHA-256: '
	sha256sum internal/site/generated/content.json | cut -d' ' -f1
} > "$stage/BUILD.txt"
(cd "$stage" && sha256sum site config.json Containerfile BUILD.txt > SHA256SUMS && sha256sum -c SHA256SUMS)
id=$(sha256sum "$stage/SHA256SUMS" | cut -d' ' -f1)
dest="$root/$id"
# Never replace an existing artifact. A repeated identical release is a no-op.
if [ -e "$dest" ]; then
	(cd "$dest" && sha256sum -c SHA256SUMS)
	cmp "$stage/site" "$dest/site"
	cmp "$stage/config.json" "$dest/config.json"
	cmp "$stage/Containerfile" "$dest/Containerfile"
	cmp "$stage/BUILD.txt" "$dest/BUILD.txt"
else
	# GNU mv no-clobber protects against a concurrent creator.
	mv -T -n "$stage" "$dest"
	(cd "$dest" && sha256sum -c SHA256SUMS)
	cmp "$dest/SHA256SUMS" "$stage/SHA256SUMS" 2>/dev/null || [ ! -d "$stage" ]
fi
printf 'Local release: %s\n' "$dest"
