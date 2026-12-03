#!/bin/sh
set -eu
dst=web/vendor/device-screen
version=$(GOWORK=off ${GO:-go} list -m -f '{{.Version}}' github.com/holtdroid/holtdroid)
dir=$(GOWORK=off ${GO:-go} mod download -json "github.com/holtdroid/holtdroid@$version" | sed -n 's/^[[:space:]]*"Dir": "\(.*\)",$/\1/p')
src=$dir/web/packages/device-screen
test -f "$src/package.json" || { echo "no web/packages/device-screen in holtdroid $version" >&2; exit 1; }
rm -rf "$dst"
mkdir -p "$dst"
cp -R "$src/." "$dst/"
chmod -R u+w "$dst"
find "$dst" -name '*.test.ts' -delete
echo "$version" > "$dst/HOLTDROID_VERSION"
