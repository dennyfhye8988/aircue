#!/bin/sh
# Install or update airswipe from its GitHub releases. The repo is private, so this needs
# GitHub's gh tool, logged in to an account with access:
#
#   gh api repos/nicorobinreal/airswipe/contents/install.sh -H "Accept: application/vnd.github.raw" | sh
#
# For a certain version, end with: | sh -s v0.1.0
# `airswipe update` runs this same script, which is built into the program.
set -eu

main() {
  repo=github.com/nicorobinreal/airswipe
  bin="${AIRSWIPE_BIN:-$HOME/.local/bin}"
  version="${1:-}"
  export GH_PROMPT_DISABLED=1 GH_NO_UPDATE_NOTIFIER=1

  case "$(uname -s)-$(uname -m)" in
    Darwin-arm64) platform=darwin-arm64 ;;
    Linux-aarch64 | Linux-arm64) platform=linux-arm64 ;;
    Linux-x86_64) platform=linux-x64 ;;
    *) die "there is no build for $(uname -s) on $(uname -m)" ;;
  esac
  command -v gh >/dev/null || die "GitHub's gh tool is missing. Install it from https://cli.github.com, then run: gh auth login"
  [ -n "$version" ] || version="$(gh release view -R "$repo" --json tagName --jq .tagName)" ||
    die "can't read the releases. Check that you are online and that gh has access: gh auth status"

  mkdir -p "$bin"
  # In the same folder, so that the last step only renames.
  work="$(mktemp -d "$bin/.airswipe-install.XXXXXX")"
  trap 'rm -rf "$work"' EXIT
  trap 'exit 1' INT TERM HUP

  file="airswipe-$platform.tar.gz"
  echo "  downloading airswipe $version" >&2
  gh release download "$version" -R "$repo" -D "$work" -p "$file" -p SHA256SUMS || die "the download failed"
  (
    cd "$work"
    grep " $file\$" SHA256SUMS >expected || die "$file has no checksum"
    if command -v sha256sum >/dev/null; then sha256sum -c expected; else shasum -a 256 -c expected; fi >/dev/null 2>&1
  ) || die "the download is damaged; try again"
  tar -xzf "$work/$file" -C "$work"
  "$work/airswipe" --version >/dev/null || die "the new version doesn't run on this computer; nothing was changed"

  # A running program keeps its old file.
  # airswipe.ipa and airswipe-apple are for signing; releases before them don't have them.
  for f in airswipe.ipa airswipe-apple airswiped; do
    [ ! -e "$work/$f" ] || mv -f "$work/$f" "$bin/$f"
  done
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
