#!/bin/sh
# Build dist/airswipe (CLI) and dist/airswiped (service) with the same version. The CLI
# replaces a running service of another version, so every build gets its own.
# Releases set AIRSWIPE_VERSION.
# For another computer: ./build.sh linux arm64 (or x64), which writes to dist/linux-arm64.
set -eu
cd "$(dirname "$0")"
version="${AIRSWIPE_VERSION:-0.0.0-dev.$(date +%Y%m%d%H%M%S)}"
out=dist
if [ $# -eq 2 ]; then
  out="dist/$1-$2"
  export GOOS="$1" GOARCH="$2"
  [ "$2" = x64 ] && GOARCH=amd64
  target="--target=bun-$1-$2"
fi
mkdir -p "$out"
# The source of the phone apps, which the CLI builds and signs on a Mac. Without downloads and builds.
COPYFILE_DISABLE=1 tar -czf dist/apps.tar.gz -C .. --exclude build --exclude DDI --exclude libidevice_ffi.a \
  --exclude xcuserdata --exclude .DS_Store app companion
(cd ../daemon && CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$version" -o "../cli/$out/airswiped" ./cmd/airswiped)
node_modules/.bin/bun build --compile ${target:-} --define "VERSION=\"$version\"" src/main.ts --outfile "$out/airswipe" >/dev/null
echo "built $version in $(pwd)/$out"
