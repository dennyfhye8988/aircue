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
# The app as it is distributed, and the program that talks to Apple, go inside airswiped. Releases build them on other
# computers and put them in parts/ (or AIRSWIPE_PARTS), as the app needs a Mac and Rust doesn't build for other systems here.
parts="${AIRSWIPE_PARTS:-parts}"
inside=../daemon/internal/parts/files
rm -f "$inside/airswipe.ipa" "$inside/airswipe-apple" "$out/airswipe.ipa" "$out/airswipe-apple" # the last two: from older builds
if [ -e "$parts/airswipe.ipa" ]; then cp "$parts/airswipe.ipa" "$inside/"
elif [ "$(uname -s)" = Darwin ]; then
  [ -z "$(find ../app -newer ../app/build/airswipe.ipa -type f -not -path '*/build/*' 2>/dev/null | head -1)" ] && [ -e ../app/build/airswipe.ipa ] || ../app/package.sh >/dev/null
  cp ../app/build/airswipe.ipa "$inside/"
fi
if [ $# -eq 2 ]; then
  if [ -e "$parts/airswipe-apple-$1-$2" ]; then cp "$parts/airswipe-apple-$1-$2" "$inside/airswipe-apple"; fi
elif command -v cargo >/dev/null; then
  (cd ../apple && cargo build --release --locked --quiet)
  cp ../apple/target/release/airswipe-apple "$inside/"
fi
if [ ! -e "$inside/airswipe.ipa" ] || [ ! -e "$inside/airswipe-apple" ]; then
  echo "without the app or airswipe-apple, \`airswipe login\` and \`install\` won't work" >&2
  [ -z "${AIRSWIPE_VERSION:-}" ] || exit 1 # a release must have both
fi
(cd ../daemon && CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$version" -o "../cli/$out/airswiped" ./cmd/airswiped)
node_modules/.bin/bun build --compile ${target:-} --define "VERSION=\"$version\"" src/main.ts --outfile "$out/airswipe" >/dev/null
echo "built $version in $(pwd)/$out"
