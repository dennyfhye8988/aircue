#!/bin/sh
# Fetch go-ios at the commit the patch was written for, and apply the patch.
set -eu
cd "$(dirname "$0")"
[ -e src ] && { echo "src already exists; delete it to start over" >&2; exit 1; }
git init -q src
git -C src fetch -q --depth 1 https://github.com/danielpaulus/go-ios ce32daee2115b3d25eebb1f23cfa892df0e82503
git -C src checkout -q FETCH_HEAD
git -C src apply ../go-ios.patch
