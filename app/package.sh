#!/bin/bash
# Builds build/aircue.ipa for everyone: ./package.sh   Needs Xcode, but no Apple account or team.
# It is only signed ad hoc. aircue, iloader or SideStore sign it again for a phone.
# PIN is the app's version. Raise it with every change to the app.
set -euo pipefail
cd "$(dirname "$0")"
pin=$(<PIN)
[[ "$pin" =~ ^[1-9][0-9]*$ ]] || { echo "PIN must be a whole number" >&2; exit 1; }
id=com.airswipe.app.xctrunner # from the old name; with another one, iOS would see another app
./runtime.sh
mkdir -p build
if command -v xcodegen >/dev/null; then xcodegen generate --quiet; fi
xcodebuild build-for-testing -project Aircue.xcodeproj -scheme Aircue -derivedDataPath build/package \
  -destination generic/platform=iOS ARCHS=arm64 APP_ID=com.airswipe.app CODE_SIGNING_ALLOWED=NO \
  DEBUG_INFORMATION_FORMAT=dwarf >build/package.log 2>&1 || { grep -E 'error:|error ' build/package.log | sort -u | head -20 >&2; exit 1; }
rm -rf build/ipa build/aircue.ipa
mkdir -p build/ipa/Payload
app=build/ipa/Payload/Aircue-Runner.app
cp -R build/package/Build/Products/Debug-iphoneos/Aircue-Runner.app "$app"
# Without these copies iOS uses the ones in the developer disk image, and the app starts without a computer.
rm -rf "$app/Frameworks" "$app"/PlugIns/*.dSYM
mkdir "$app/licenses" && cp NOTICE LICENSE-iCTRL "$app/licenses/" # those of Linux are in web/runtime

info() { plutil -replace "$@" "$app/Info.plist"; }
info CFBundleIdentifier -string "$id"
# iloader refuses a nested bundle whose ID doesn't start with the app's.
plutil -replace CFBundleIdentifier -string "$id.tests" "$app/PlugIns/Aircue.xctest/Info.plist"
info CFBundleDisplayName -string Aircue
info CFBundleVersion -string "$pin"
# Signing tools change the bundle ID, but keep this key. It tells aircue that this is its app.
info AirswipePin -string "$pin"
# Otherwise iOS thinks the app is made for a 320x480 screen.
info UILaunchScreen -json '{}'
# aircue://voice starts listening, for the Action button. Shortcuts from before the new name open airswipe://voice.
info CFBundleURLTypes -json '[{"CFBundleURLName": "aircue", "CFBundleURLSchemes": ["aircue", "airswipe"]}]'
# Voice: the microphone, also while other apps are in front.
info NSMicrophoneUsageDescription -string "To hear tasks you say."
info NSSpeechRecognitionUsageDescription -string "To understand tasks you say, on this phone."
# look: a picture for the model, when a task needs one.
info NSCameraUsageDescription -string "To look at something when you ask for it. The picture goes to the AI provider you chose."
info UIBackgroundModes -json '["audio"]'

# The page of Claude Code comes from this phone, over http://localhost.
info NSAppTransportSecurity -json '{"NSAllowsLocalNetworking": true}'

# The icon. Xcode makes this app itself, without a place for one. icon/draw.swift draws the pictures.
xcrun actool icon/Assets.xcassets --compile "$app" --app-icon AppIcon --platform iphoneos --minimum-deployment-target 26.0 \
  --target-device iphone --output-partial-info-plist build/icon.plist >build/icon.log || { cat build/icon.log >&2; exit 1; }
info CFBundleIcons -json "$(plutil -extract CFBundleIcons json -o - build/icon.plist)"

codesign -f -s - "$app/PlugIns/Aircue.xctest" 2>/dev/null
codesign -f -s - "$app" 2>/dev/null
codesign --verify --deep --strict "$app"
(cd build/ipa && zip -qryX ../aircue.ipa Payload)
echo "$PWD/build/aircue.ipa"
