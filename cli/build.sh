#!/bin/sh
# Build dist/airswipe (CLI) and dist/airswiped (service) with the same version. The CLI
# replaces a running service of another version, so every build gets its own.
set -eu
cd "$(dirname "$0")"
version="$(node -p 'require("./package.json").version')-dev.$(date +%Y%m%d%H%M%S)"
mkdir -p dist
(cd ../daemon && CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$version" -o ../cli/dist/airswiped ./cmd/airswiped)
node_modules/.bin/bun build --compile --define "VERSION=\"$version\"" src/main.ts --outfile dist/airswipe >/dev/null
echo "built $version in $(pwd)/dist"
