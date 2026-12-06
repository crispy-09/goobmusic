#!/bin/zsh
# Signs bin/goobmusic.app (made by `wails3 package`) as dev.goob.music with the Goob team's identity, so it can
# serve as a media source (GoobKit's contract: the App Group <TeamID>.dev.goob, the team checked on both sides).
#   GOOBMUSIC_SIGN_ID="<identity>" scripts/sign-macos.sh [path/to/GoobMusic.app]
# GOOBMUSIC_SIGN_ID is a code-signing identity (SHA-1 or name) of the Goob team. The Team ID is read from it at
# signing time and written only into build/darwin/goob.entitlements (not kept in git), never into the repository.
# Entitlement: com.apple.security.application-groups = [<TeamID>.dev.goob] (the media sources' runtime folder).
# libmpv and the Homebrew libraries it needs are copied into Contents/Frameworks first (scripts/bundle_libmpv.py)
# and signed with the same identity: the hardened runtime loads only the team's own libraries.
set -euo pipefail
cd "${0:A:h}/.."
APP="${1:-bin/goobmusic.app}"
SIGN="${GOOBMUSIC_SIGN_ID:?set GOOBMUSIC_SIGN_ID to a code-signing identity of the Goob team}"
[[ -d "$APP" ]] || { echo "no $APP: run wails3 package first" >&2; exit 1 }

# the Team ID of the identity: sign a scratch copy of a tiny program and read it back
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
cp /usr/bin/true "$TMP/probe"
codesign --force -s "$SIGN" "$TMP/probe" 2>/dev/null
TEAM=$(codesign -dv "$TMP/probe" 2>&1 | sed -n 's/^TeamIdentifier=//p')
[[ "$TEAM" =~ ^[A-Z0-9]{10}$ ]] || { echo "no Team ID in that identity's certificate" >&2; exit 1 }

ENT=build/darwin/goob.entitlements
cat > "$ENT" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>com.apple.security.application-groups</key><array><string>$TEAM.dev.goob</string></array>
</dict></plist>
PLIST
python3 scripts/bundle_libmpv.py "$APP"
for lib in "$APP"/Contents/Frameworks/*.dylib; do
  codesign --force --options runtime --timestamp=none -s "$SIGN" "$lib" 2>/dev/null
done
codesign --force --options runtime --timestamp=none --identifier dev.goob.music --entitlements "$ENT" -s "$SIGN" "$APP"
codesign --verify --strict "$APP"
echo "signed: $APP as dev.goob.music"
