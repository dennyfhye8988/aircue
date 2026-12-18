#!/bin/bash
# Builds the signed app: TEAM=ABCDE12345 ./build.sh   Prints its path.
set -euo pipefail
cd "$(dirname "$0")"
: "${TEAM:?set TEAM to your Apple developer team}"
id="com.airswipe.app.$(tr A-Z a-z <<<"$TEAM")"
mkdir -p build
xcodegen generate --quiet
xcodebuild build-for-testing -project Airswipe.xcodeproj -scheme Airswipe -derivedDataPath build -destination generic/platform=iOS \
  -allowProvisioningUpdates ARCHS=arm64 DEVELOPMENT_TEAM="$TEAM" APP_ID="$id" >build/build.log 2>&1 || { grep -E 'error:|error ' build/build.log | sort -u | head -20 >&2; exit 1; }
app=build/Build/Products/Debug-iphoneos/Airswipe-Runner.app
plist=/usr/libexec/PlistBuddy
# Without these copies iOS uses the ones in the developer disk image, and the app starts without a computer.
rm -rf "$app"/Frameworks
$plist -c "Set :CFBundleIdentifier $id.xctrunner" "$app/PlugIns/Airswipe.xctest/Info.plist"
$plist -c "Set :CFBundleDisplayName airswipe" "$app/Info.plist" 2>/dev/null || $plist -c "Add :CFBundleDisplayName string airswipe" "$app/Info.plist"
# Otherwise iOS thinks the app is made for a 320x480 screen.
$plist -c "Add :UILaunchScreen dict" "$app/Info.plist" 2>/dev/null || true
sign=$(security find-identity -v -p codesigning | awk '/Apple Development/{print $2; exit}')
codesign -f -s "$sign" "$app/PlugIns/Airswipe.xctest" 2>/dev/null
codesign -f -s "$sign" --preserve-metadata=entitlements "$app" 2>/dev/null
codesign --verify --deep --strict "$app"
echo "$PWD/$app"
