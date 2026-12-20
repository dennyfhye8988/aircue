#!/bin/bash
# Builds the companion app: TEAM=ABCDE12345 ./build.sh   Prints its path.
# airswipe sets DESTINATION and PROVISIONING (empty: Xcode may not change the Apple account).
set -euo pipefail
cd "$(dirname "$0")"
: "${TEAM:?set TEAM to your Apple developer team}"
id="com.airswipe.setup.$(tr A-Z a-z <<<"$TEAM")"
cache="${AIRSWIPE_CACHE:-$HOME/.cache/airswipe}"
mkdir -p build "$cache/downloads"

# fetch URL SHA256: downloads a file once into the cache, checked, and prints its path.
fetch() {
  local file="$cache/downloads/$2"
  if [ ! -f "$file" ]; then
    curl -sfL -o "$file.part" "$1" || { echo "can't download $1" >&2; return 1; }
    [ "$(shasum -a 256 "$file.part" | cut -d' ' -f1)" = "$2" ] || { rm -f "$file.part"; echo "$1 isn't the expected file" >&2; return 1; }
    mv "$file.part" "$file"
  fi
  echo "$file"
}

# The developer disk image, as a cryptex for iOS 26.4 and later. The daemon downloads the same files:
# daemon/internal/registry/image.go.
# Xcode's own copy names its build identity in a way the idevice library doesn't find, so this one is used.
ddi=https://raw.githubusercontent.com/doronz88/DeveloperDiskImage/a9ae4c1c47105d195d860badf04c0e2a835b99d8/PersonalizedImages/Xcode_iOS_DDI_Cryptex
mkdir -p DDI/Restore
while read -r f sum; do
  [ -f "DDI/Restore/$f" ] || cp "$(fetch "$ddi/$f" "$sum")" "DDI/Restore/$f"
done <<'EOF'
BuildManifest.plist 537391eb2f37e604fc693f422c1568af97220067853e663391ba3e8258569d6e
Image.dmg 500d4139f7963650e6c796d950267ed38909e7d183ad26bba073257529bfe173
Image.dmg.trustcache 2719aa3f1c99245432512116fb8a56d55ec224c706e545772d4c17c1233ac475
Image.dmg.cryptex_info 0180ee20ce5daa7978fe38f24c742361726789ea6af82c3c1d2afc480734a531
Image.dmg.root_hash 5f3281961396be5fe008e11641ffc25c7db24c11d3789ff0c4ff0fa6d47b94ca
EOF

# The idevice library (MIT, github.com/jkcoxson/idevice), from its release v0.1.68; idevice.h here is from
# the same release. A library built by hand in idevice/ is used instead, if there is one.
if [ ! -f idevice/libidevice_ffi.a ]; then
  lib="$cache/idevice-v0.1.68/libidevice_ffi.a"
  if [ ! -f "$lib" ]; then
    zip=$(fetch https://github.com/jkcoxson/idevice/releases/download/v0.1.68/idevice-xcframework-v0.1.68.zip \
      c9eccdd1942de756d746a2569d93302774ab0eff1cff314ec8118f768b3d8dc7)
    mkdir -p "$(dirname "$lib")"
    unzip -p "$zip" swift/IDevice.xcframework/ios-arm64/libidevice_ffi.a >"$lib.part"
    mv "$lib.part" "$lib"
    rm -f "$zip" # 200 MB, and the library is kept
  fi
  cp -c "$lib" idevice/ 2>/dev/null || cp "$lib" idevice/
fi

# The project is in the repository; xcodegen updates it after a change of project.yml.
if command -v xcodegen >/dev/null; then xcodegen generate --quiet; fi
xcodebuild build -project Companion.xcodeproj -scheme Companion -configuration Debug -derivedDataPath build \
  -destination "${DESTINATION:-generic/platform=iOS}" ${PROVISIONING--allowProvisioningUpdates} \
  ARCHS=arm64 DEVELOPMENT_TEAM="$TEAM" APP_ID="$id" >build/build.log 2>&1 || { grep -E 'error:|error ' build/build.log | sort -u | head -20 >&2; exit 1; }
echo "$PWD/build/Build/Products/Debug-iphoneos/airswipe setup.app"
