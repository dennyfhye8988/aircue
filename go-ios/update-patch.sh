#!/bin/sh
# Save the changes made in src/ to go-ios.patch.
set -eu
cd "$(dirname "$0")"
git -C src add -A -N .
git -C src diff > go-ios.patch
