#!/bin/sh
# Install or update aircue from its releases:
#
#   curl -fsSL https://aircue.dev/install.sh | sh
#
# For a certain version, end with: | sh -s v0.4.0
# `aircue update` downloads this script from the release that it installs, and runs it with that
# version and with AIRCUE_BIN. Older versions do that too, so both must keep working.
#
# Up to 0.4.4, aircue was called airswipe. Those versions set AIRSWIPE_BIN, and get their updates through airswipe.dev. Where
# airswipe is installed, that command becomes a link to aircue.
#
# aircue.dev/releases redirects to GitHub's (site/public/_redirects), so the files can move without a new aircue.
# AIRCUE_RELEASES is another address for them, such as https://github.com/nicorobinreal/aircue/releases. It needs /latest, which redirects to an
# address that ends in the version, and /download/VERSION/FILE.
set -eu

main() {
  releases="${AIRCUE_RELEASES:-${AIRSWIPE_RELEASES:-https://aircue.dev/releases}}" # also in cli/src/update.ts
  bin="${AIRCUE_BIN:-${AIRSWIPE_BIN:-$HOME/.local/bin}}"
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
  work="$(mktemp -d "$bin/.aircue-install.XXXXXX")"
  trap 'rm -rf "$work"' EXIT
  trap 'exit 1' INT TERM HUP

  file="aircue-$platform.tar.gz"
  echo "  downloading aircue $version" >&2
  for f in "$file" SHA256SUMS; do
    curl -fsSL --retry 2 -o "$work/$f" "$releases/download/$version/$f" || die "the download failed"
  done
  (
    cd "$work"
    grep " $file\$" SHA256SUMS >expected || die "$file has no checksum"
    if command -v sha256sum >/dev/null; then sha256sum -c expected; else shasum -a 256 -c expected; fi >/dev/null 2>&1
  ) || die "the download is damaged; try again"
  tar -xzf "$work/$file" -C "$work"
  "$work/aircue" --version >/dev/null || die "the new version doesn't run on this computer; nothing was changed"

  # A running program keeps its old file.
  mv -f "$work/aircued" "$bin/aircued"
  mv -f "$work/aircue" "$bin/aircue"
  if [ -e "$bin/airswipe" ] || [ -L "$bin/airswipe" ]; then
    ln -s aircue "$work/airswipe" && mv -f "$work/airswipe" "$bin/airswipe"
    rm -f "$bin/airswiped"
    echo "  airswipe is now called aircue; the old command still works" >&2
  fi
  echo "  installed $("$bin/aircue" --version) in $bin" >&2
  case ":$PATH:" in
    *":$bin:"*) ;;
    *) echo "  $bin isn't in your PATH. Add this to your shell's settings: export PATH=\"$bin:\$PATH\"" >&2 ;;
  esac
}

die() {
  echo "aircue install: $*" >&2
  exit 1
}

main "$@" # last, so that a cut-off download of this script does nothing
