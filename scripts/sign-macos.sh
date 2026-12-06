#!/bin/zsh
# Signs bin/goobmusic.app (made by `wails3 package`) as dev.goob.music with the Goob team's identity, so it can
# serve as a media source (GoobKit's contract: the App Group <TeamID>.dev.goob, the team checked on both sides).
#   GOOBMUSIC_SIGN_ID="<identity>" scripts/sign-macos.sh [path/to/GoobMusic.app]
#   GOOBMUSIC_SIGN_ID="<identity>" scripts/sign-macos.sh --tool <binary> <identifier>   (a development tool)
# GOOBMUSIC_SIGN_ID is a code-signing identity (SHA-1 or name) of the Goob team. The Team ID is read from it at
# signing time and written only into a temporary entitlements file outside the repository.
# Entitlement: com.apple.security.application-groups = [<TeamID>.dev.goob] (the media sources' runtime folder).
# libmpv and the Homebrew libraries it needs are copied into Contents/Frameworks first (scripts/bundle_libmpv.py)
# and signed with the same identity: the hardened runtime loads only the team's own libraries.
# --timestamp=none: this is a development signature. A release needs a Developer ID identity, a secure timestamp
# and notarisation (not set up).
set -euo pipefail
cd "${0:A:h}/.."
SIGN="${GOOBMUSIC_SIGN_ID:?set GOOBMUSIC_SIGN_ID to a code-signing identity of the Goob team}"

# codesign, showing its output only when it fails ("replacing existing signature" is expected)
sign() {
  local out
  out=$(codesign "$@" 2>&1) || { print -u2 -- "$out"; print -u2 "codesign failed: $*"; exit 1 }
}

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# the Team ID of the identity: sign a scratch copy of a tiny program and read it back
cp /usr/bin/true "$TMP/probe"
sign --force -s "$SIGN" "$TMP/probe"
TEAM=$(codesign -dv "$TMP/probe" 2>&1 | sed -n 's/^TeamIdentifier=//p')
[[ "$TEAM" =~ ^[A-Z0-9]{10}$ ]] || { echo "no Team ID in that identity's certificate" >&2; exit 1 }

ENT="$TMP/goob.entitlements"
cat > "$ENT" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>com.apple.security.application-groups</key><array><string>$TEAM.dev.goob</string></array>
</dict></plist>
PLIST

if [[ "${1:-}" == "--tool" ]]; then
  [[ -f "${2:-}" && -n "${3:-}" ]] || { echo "usage: $0 --tool <binary> <identifier>" >&2; exit 1 }
  sign --force --options runtime --timestamp=none --identifier "$3" --entitlements "$ENT" -s "$SIGN" "$2"
  echo "signed: $2 as $3"
  exit 0
fi

APP="${1:-bin/goobmusic.app}"
[[ -d "$APP" ]] || { echo "no $APP: run wails3 package first" >&2; exit 1 }
python3 scripts/bundle_libmpv.py "$APP"
for lib in "$APP"/Contents/Frameworks/*.dylib(N); do
  sign --force --options runtime --timestamp=none -s "$SIGN" "$lib"
done
sign --force --options runtime --timestamp=none --identifier dev.goob.music --entitlements "$ENT" -s "$SIGN" "$APP"
sign --verify --strict "$APP"
echo "signed: $APP as dev.goob.music"
