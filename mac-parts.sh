#!/bin/bash
# Builds what a release needs a Mac for, the phone app and airswipe-apple, and saves it on GitHub:
#   ./mac-parts.sh
# The release workflow then takes it from there, and doesn't wait for one of GitHub's Macs. Needs Xcode, Rust and gh.
#
# It is saved in a draft release, which only people who can write to the repository see. The name has a hash of the
# folders app/ and apple/, so it fits every version with the same ones, and no other.
#   ./mac-parts.sh name      prints that name
#   ./mac-parts.sh get DIR   downloads the parts to DIR, and fails if there are none
set -euo pipefail
cd "$(dirname "$0")"
root=$PWD
repo=${GITHUB_REPOSITORY:-nicorobinreal/airswipe}
files=(airswipe.ipa airswipe-apple-darwin-arm64)
name=mac-parts-$(git rev-parse HEAD:app HEAD:apple | git hash-object --stdin | cut -c1-16)
die() { echo "mac-parts: $*" >&2; exit 1; }

case "${1:-}" in
  name) echo "$name"; exit ;;
  get)
    mkdir -p "${2:?a folder}"
    gh release download "$name" -R "$repo" -D "$2" --clobber
    cd "$2"
    for f in "${files[@]}"; do grep -q "  $f\$" SHA256SUMS || die "$name has no $f"; done
    shasum -a 256 -c SHA256SUMS
    rm SHA256SUMS
    exit ;;
  "") ;;
  *) die "unknown command: $1" ;;
esac

[ "$(uname -s)-$(uname -m)" = Darwin-arm64 ] || die "this needs a Mac with Apple silicon"
[ -z "$(git status --porcelain -- app apple)" ] || die "app/ or apple/ has changes; commit them first"
if gh release view "$name" -R "$repo" >/dev/null 2>&1; then echo "$name is already saved"; exit; fi

# A clean copy of the commit, so that nothing else gets in, and outside the home folder: programs keep the paths that
# they were built from.
work=$(mktemp -d /private/tmp/airswipe-parts.XXXXXX)
trap 'git -C "$root" worktree remove --force "$work/src" 2>/dev/null || true; rm -rf "$work"' EXIT
git worktree add -q --detach "$work/src" HEAD
mkdir "$work/parts"
echo "building the phone app and airswipe-apple" >&2
cargo=${CARGO_HOME:-$HOME/.cargo}
(cd "$work/src/apple" && RUSTFLAGS="--remap-path-prefix=$cargo=/cargo --remap-path-prefix=$(rustc --print sysroot)=/rust --remap-path-prefix=$work/src=/airswipe" CFLAGS="-ffile-prefix-map=$cargo=/cargo" cargo build --release --locked --quiet) &
rust=$!
"$work/src/app/package.sh" >/dev/null 2>"$work/app.log" || { cat "$work/app.log" >&2; wait "$rust" || true; die "the phone app doesn't build"; }
wait "$rust" || die "airswipe-apple doesn't build"
cp "$work/src/app/build/airswipe.ipa" "$work/parts/"
cp "$work/src/apple/target/release/airswipe-apple" "$work/parts/airswipe-apple-darwin-arm64"

mkdir "$work/look"
unzip -q "$work/parts/airswipe.ipa" -d "$work/look"
cp "$work/parts/airswipe-apple-darwin-arm64" "$work/look/"
found=$(grep -rlaF "$HOME" "$work/look" || true)
[ -z "$found" ] || die "these have the path of your home folder in them: $found"
("$work/parts/airswipe-apple-darwin-arm64" 2>&1 || true) | grep -q '"code":"usage"' || die "airswipe-apple doesn't start"

(cd "$work/parts" && shasum -a 256 "${files[@]}" > SHA256SUMS)
gh release create "$name" -R "$repo" --draft --title "$name" "$work"/parts/* --notes "Not a version: parts for the release workflow, see mac-parts.sh. Leave it a draft.

Commit $(git rev-parse HEAD), $(xcodebuild -version | tr '\n' ' '), $(rustc --version)" >/dev/null
echo "saved $name"
