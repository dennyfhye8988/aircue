#!/bin/bash
# Builds the companion app: TEAM=ABCDE12345 ./build.sh   Prints its path.
set -euo pipefail
cd "$(dirname "$0")"
: "${TEAM:?set TEAM to your Apple developer team}"
id="com.airswipe.setup.$(tr A-Z a-z <<<"$TEAM")"
mkdir -p build
# The developer disk image, as a cryptex for iOS 26.4 and later. The app installs it on the phone after a restart.
# Xcode's own copy names its build identity in a way the idevice library doesn't find, so this one is used.
if [ ! -f DDI/Restore/Image.dmg ]; then
  mkdir -p DDI/Restore
  for f in BuildManifest.plist Image.dmg Image.dmg.trustcache Image.dmg.cryptex_info Image.dmg.root_hash; do
    curl -sfL -o "DDI/Restore/$f" "https://raw.githubusercontent.com/doronz88/DeveloperDiskImage/main/PersonalizedImages/Xcode_iOS_DDI_Cryptex/$f"
  done
fi
# The idevice library (MIT, github.com/jkcoxson/idevice, commit 49e9584), built for iOS with a recent Rust:
#   cd idevice/ffi && BINDGEN_EXTRA_CLANG_ARGS="--sysroot=$(xcrun --sdk iphoneos --show-sdk-path)" IPHONEOS_DEPLOYMENT_TARGET=17.0 \
#     cargo build --release --target aarch64-apple-ios --no-default-features --features "aws-lc tunnel_tcp_stack cryptexd mobile_image_mounter"
# then copy target/aarch64-apple-ios/release/libidevice_ffi.a and ffi/idevice.h into idevice/ here.
# The pairing file, made once over USB with that repo's tools, goes in the app's Documents as pairing.plist:
#   idevice-tools --udid <UDID> remotepairing_lockdown pair airswipe-setup pairing.plist
[ -f idevice/libidevice_ffi.a ] || { echo "idevice/libidevice_ffi.a is missing; see build.sh" >&2; exit 1; }
xcodegen generate --quiet
xcodebuild build -project Companion.xcodeproj -scheme Companion -configuration Debug -derivedDataPath build -destination generic/platform=iOS \
  -allowProvisioningUpdates ARCHS=arm64 DEVELOPMENT_TEAM="$TEAM" APP_ID="$id" >build/build.log 2>&1 || { grep -E 'error:|error ' build/build.log | sort -u | head -20 >&2; exit 1; }
echo "$PWD/build/Build/Products/Debug-iphoneos/airswipe setup.app"
