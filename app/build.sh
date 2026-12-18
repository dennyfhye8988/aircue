#!/bin/bash
# Builds the signed app: TEAM=ABCDE12345 ./build.sh   Prints its path.
# airswipe sets DESTINATION and PROVISIONING (empty: Xcode may not change the Apple account).
set -euo pipefail
cd "$(dirname "$0")"
: "${TEAM:?set TEAM to your Apple developer team}"
id="com.airswipe.app.$(tr A-Z a-z <<<"$TEAM")"
mkdir -p build
# The project is in the repository; xcodegen updates it after a change of project.yml.
if command -v xcodegen >/dev/null; then xcodegen generate --quiet; fi
xcodebuild build-for-testing -project Airswipe.xcodeproj -scheme Airswipe -derivedDataPath build \
  -destination "${DESTINATION:-generic/platform=iOS}" ${PROVISIONING--allowProvisioningUpdates} ARCHS=arm64 DEVELOPMENT_TEAM="$TEAM" APP_ID="$id" >build/build.log 2>&1 || { grep -E 'error:|error ' build/build.log | sort -u | head -20 >&2; exit 1; }
app=build/Build/Products/Debug-iphoneos/Airswipe-Runner.app
plist=/usr/libexec/PlistBuddy
# Without these copies iOS uses the ones in the developer disk image, and the app starts without a computer.
rm -rf "$app"/Frameworks
$plist -c "Set :CFBundleIdentifier $id.xctrunner" "$app/PlugIns/Airswipe.xctest/Info.plist"
$plist -c "Set :CFBundleDisplayName airswipe" "$app/Info.plist" 2>/dev/null || $plist -c "Add :CFBundleDisplayName string airswipe" "$app/Info.plist"
# Otherwise iOS thinks the app is made for a 320x480 screen.
$plist -c "Add :UILaunchScreen dict" "$app/Info.plist" 2>/dev/null || true
# airswipe://voice starts listening, for the Action button.
$plist -c "Delete :CFBundleURLTypes" "$app/Info.plist" 2>/dev/null || true
$plist -c "Add :CFBundleURLTypes array" -c "Add :CFBundleURLTypes:0 dict" -c "Add :CFBundleURLTypes:0:CFBundleURLName string airswipe" \
  -c "Add :CFBundleURLTypes:0:CFBundleURLSchemes array" -c "Add :CFBundleURLTypes:0:CFBundleURLSchemes:0 string airswipe" "$app/Info.plist"
# Voice: the microphone, also while other apps are in front.
$plist -c "Set :NSMicrophoneUsageDescription 'To hear tasks you say.'" "$app/Info.plist" 2>/dev/null || $plist -c "Add :NSMicrophoneUsageDescription string 'To hear tasks you say.'" "$app/Info.plist"
$plist -c "Add :NSSpeechRecognitionUsageDescription string 'To understand tasks you say, on this phone.'" "$app/Info.plist" 2>/dev/null || true
$plist -c "Print :UIBackgroundModes" "$app/Info.plist" 2>/dev/null | grep -q audio || { $plist -c "Add :UIBackgroundModes array" "$app/Info.plist" 2>/dev/null || true; $plist -c "Add :UIBackgroundModes: string audio" "$app/Info.plist"; }
# The certificate Xcode signed with, of this team.
codesign -d --extract-certificates=build/certificate "$app" 2>/dev/null
sign=$(shasum -a 1 build/certificate0 | awk '{print toupper($1)}')
codesign -f -s "$sign" "$app/PlugIns/Airswipe.xctest"
# A Keychain group shared with the companion app, where the OpenAI key can be entered.
$plist -c "Delete :AirswipeSharedKeychain" -c "Delete :AirswipeOwnKeychain" "$app/Info.plist" 2>/dev/null || true
$plist -c "Add :AirswipeSharedKeychain string $TEAM.com.airswipe.shared" -c "Add :AirswipeOwnKeychain string $TEAM.$id.xctrunner" "$app/Info.plist"
codesign -d --entitlements :- "$app" > build/entitlements.plist 2>/dev/null
$plist -c "Print :keychain-access-groups" build/entitlements.plist | grep -q "com.airswipe.shared" || $plist -c "Add :keychain-access-groups: string $TEAM.com.airswipe.shared" build/entitlements.plist
codesign -f -s "$sign" --entitlements build/entitlements.plist "$app"
codesign --verify --deep --strict "$app"
echo "$PWD/$app"
