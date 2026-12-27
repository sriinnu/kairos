#!/bin/sh
# Builds everything a person downloads:
#   sh installers/build.sh <folder> [kairos.exe]
# Kairos-Setup.exe, Kairos-for-Mac.zip and the package for both stores. Without a
# kairos.exe it is built here. Needs go, zip, nsis, python3 with Pillow, and
# gcc-mingw-w64-x86-64.
set -eu
out=$(cd "$1" && pwd)
exe=${2:+$(cd "$(dirname "$2")" && pwd)/$(basename "$2")}
cd "$(dirname "$0")/.."
if [ -e extension/kairos-pairing.txt ]; then
  echo "Package from a clean checkout without a browser pairing." >&2
  exit 1
fi
version=$(sed -n 's/.*"version": "\(.*\)".*/\1/p' extension/manifest.json)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

if [ -z "$exe" ]; then
  exe="$work/kairos.exe"
  GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc go build -trimpath -tags timetzdata \
    -ldflags '-s -w -extldflags "-static"' -o "$exe" ./cmd/kairos
fi

from="$work/windows"
mkdir "$from"
cp "$exe" "$from/kairos.exe"
cp -R extension installers/installed.txt "$from/"
cp LICENSE "$from/LICENSE.txt"
python3 installers/windows/images.py extension/icons "$from"
makensis -V2 -NOCD "-DVERSION=$version" "-DFROM=$from" "-DOUT=$out/Kairos-Setup.exe" installers/windows/setup.nsi

# The stores give their own ID and refuse a package with "key".
cp -R extension "$work/store"
rm -f "$work/store/README.md" "$work/store/"*.test.js
python3 - "$work/store/manifest.json" <<'PY'
import json, sys
with open(sys.argv[1], encoding='utf-8') as file:
    manifest = json.load(file)
del manifest['key']
with open(sys.argv[1], 'w', encoding='utf-8') as file:
    json.dump(manifest, file, indent=2, ensure_ascii=False)
PY
rm -f "$out/kairos-extension-$version.zip"
(cd "$work/store" && zip -qr -X "$out/kairos-extension-$version.zip" .)

sh mac/package.sh "$out"
