#!/bin/sh
# Builds Kairos-for-Mac.zip, on any system and without a C compiler:
#   sh mac/package.sh <folder for the zip>
set -eu
out=$(cd "$1" && pwd)
cd "$(dirname "$0")/.."
if [ -e extension/kairos-pairing.txt ]; then
  echo "Package from a clean checkout without a browser pairing." >&2
  exit 1
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
kit="$work/Kairos for Mac"
mkdir -p "$kit/program"
for chip in arm64:apple amd64:intel; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=${chip%:*} go build -trimpath -tags timetzdata -ldflags '-s -w' \
    -o "$kit/program/kairos-${chip#*:}" ./cmd/kairos
done
cp -R extension mac/setup.sh mac/*.command "mac/Start here.txt" installers/installed.txt LICENSE "$kit/"
chmod +x "$kit/"*.command
rm -f "$work/Kairos-for-Mac.zip"
(cd "$work" && zip -qr -X Kairos-for-Mac.zip "Kairos for Mac")
cp "$work/Kairos-for-Mac.zip" "$out/"
