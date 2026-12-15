#!/bin/sh
# Fetch go-ios at the commit the patch was written for, and apply the patch.
set -eu
cd "$(dirname "$0")"
[ -e go-ios ] && { echo "go-ios already exists; delete it to start over" >&2; exit 1; }
git init -q go-ios
git -C go-ios fetch -q --depth 1 https://github.com/danielpaulus/go-ios ce32daee2115b3d25eebb1f23cfa892df0e82503
git -C go-ios checkout -q FETCH_HEAD
git -C go-ios apply ../go-ios.patch
