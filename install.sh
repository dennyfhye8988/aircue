#!/bin/sh
# Install or update airswipe from its releases:
#
#   curl -fsSL https://airswipe.dev/install.sh | sh
#
# For a certain version, end with: | sh -s v0.4.0
# `airswipe update` downloads this script from the release that it installs, and runs it with that
# version and with AIRSWIPE_BIN. Older versions do that too, so both must keep working. Up to 0.1.4,
# they run their own copy, which only installs airswipe and airswiped: put new files inside those.
#
# airswipe.dev/releases redirects to GitHub's (site/public/_redirects), so the files can move without a new airswipe.
# AIRSWIPE_RELEASES is another address for them, such as https://github.com/nicorobinreal/airswipe/releases. It needs /latest, which redirects to an
# address that ends in the version, and /download/VERSION/FILE.
set -eu

main() {
  releases="${AIRSWIPE_RELEASES:-https://airswipe.dev/releases}" # also in cli/src/update.ts
  bin="${AIRSWIPE_BIN:-$HOME/.local/bin}"
  version="${1:-}"

  case "$(uname -s)-$(uname -m)" in
    Darwin-arm64) platform=darwin-arm64 ;;
    Linux-aarch64 | Linux-arm64) platform=linux-arm64 ;;
    Linux-x86_64) platform=linux-x64 ;;
    *) die "there is no build for $(uname -s) on $(uname -m)" ;;
  esac
  command -v curl >/dev/null || die "curl is missing; install it first"
  if [ -z "$version" ]; then
    version="$(curl -fsSL -o /dev/null -w '%{url_effective}' "$releases/latest")" || die "can't reach $releases. Check that you are online"
    version="${version##*/}"
  fi
  case "$version" in
    v[0-9]*.[0-9]*.[0-9]*) ;;
    *) die "there is no release called $version" ;;
  esac

  mkdir -p "$bin"
  # In the same folder, so that the last step only renames.
  work="$(mktemp -d "$bin/.airswipe-install.XXXXXX")"
  trap 'rm -rf "$work"' EXIT
  trap 'exit 1' INT TERM HUP

  file="airswipe-$platform.tar.gz"
  echo "  downloading airswipe $version" >&2
  for f in "$file" SHA256SUMS; do
    curl -fsSL --retry 2 -o "$work/$f" "$releases/download/$version/$f" || die "the download failed"
  done
  (
    cd "$work"
    grep " $file\$" SHA256SUMS >expected || die "$file has no checksum"
    if command -v sha256sum >/dev/null; then sha256sum -c expected; else shasum -a 256 -c expected; fi >/dev/null 2>&1
  ) || die "the download is damaged; try again"
  tar -xzf "$work/$file" -C "$work"
  "$work/airswipe" --version >/dev/null || die "the new version doesn't run on this computer; nothing was changed"

  # A running program keeps its old file.
  mv -f "$work/airswiped" "$bin/airswiped"
  mv -f "$work/airswipe" "$bin/airswipe"
  echo "  installed $("$bin/airswipe" --version) in $bin" >&2
  case ":$PATH:" in
    *":$bin:"*) ;;
    *) echo "  $bin isn't in your PATH. Add this to your shell's settings: export PATH=\"$bin:\$PATH\"" >&2 ;;
  esac
}

die() {
  echo "airswipe install: $*" >&2
  exit 1
}

main "$@" # last, so that a cut-off download of this script does nothing
