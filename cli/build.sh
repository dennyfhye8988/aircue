#!/bin/sh
# Build dist/aircue (CLI) and dist/aircued (service) with the same version. The CLI
# replaces a running service of another version, so every build gets its own.
# Releases set AIRCUE_VERSION.
# For another computer: ./build.sh linux arm64 (or x64), which writes to dist/linux-arm64.
set -eu
cd "$(dirname "$0")"
version="${AIRCUE_VERSION:-0.0.0-dev.$(date +%Y%m%d%H%M%S)}"
out=dist
if [ $# -eq 2 ]; then
  out="dist/$1-$2"
  export GOOS="$1" GOARCH="$2"
  [ "$2" = x64 ] && GOARCH=amd64
  target="--target=bun-$1-$2"
fi
mkdir -p "$out"
# The app as it is distributed, and the program that talks to Apple, go inside aircued. Releases build them on other
# computers and put them in parts/ (or AIRCUE_PARTS), as the app needs a Mac and Rust doesn't build for other systems here.
parts="${AIRCUE_PARTS:-parts}"
inside=../daemon/internal/parts/files
rm -f "$inside/aircue.ipa" "$inside/aircue-apple" "$out/aircue.ipa" "$out/aircue-apple" # the last two: from older builds
if [ -e "$parts/aircue.ipa" ]; then cp "$parts/aircue.ipa" "$inside/"
elif [ "$(uname -s)" = Darwin ]; then
  [ -z "$(find ../app -newer ../app/build/aircue.ipa -type f -not -path '*/build/*' 2>/dev/null | head -1)" ] && [ -e ../app/build/aircue.ipa ] || ../app/package.sh >/dev/null
  cp ../app/build/aircue.ipa "$inside/"
fi
if [ $# -eq 2 ]; then
  if [ -e "$parts/aircue-apple-$1-$2" ]; then cp "$parts/aircue-apple-$1-$2" "$inside/aircue-apple"; fi
elif command -v cargo >/dev/null; then
  (cd ../apple && cargo build --release --locked --quiet)
  cp ../apple/target/release/aircue-apple "$inside/"
fi
if [ ! -e "$inside/aircue.ipa" ] || [ ! -e "$inside/aircue-apple" ]; then
  echo "without the app or aircue-apple, \`aircue login\` and \`install\` won't work" >&2
  [ -z "${AIRCUE_VERSION:-}" ] || exit 1 # a release must have both
fi
(cd ../daemon && CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$version" -o "../cli/$out/aircued" ./cmd/aircued)
node_modules/.bin/bun build --compile ${target:-} --define "VERSION=\"$version\"" src/main.ts --outfile "$out/aircue" >/dev/null
echo "built $version in $(pwd)/$out"
