#!/usr/bin/env bash
# Builds GoobMusic from this checkout and installs it for the current user (macOS and Linux).
# Run `scripts/install.sh --help` for the options. No sudo: everything goes into folders the user owns.
set -eu
set -o pipefail

# ---- what differs between the Goob apps ----
APP_NAME=GoobMusic
BIN_NAME=goobmusic
BUNDLE_ID=dev.goob.music
SIGN_VAR=GOOBMUSIC_SIGN_ID
NEEDS_MPV=1
LINUX_TAGS=gtk3
DESKTOP_COMMENT="Music player for a Subsonic or Navidrome server"
DESKTOP_CATEGORIES="AudioVideo;Audio;Player;"
# ---------------------------------------------

GOOBKIT_URL=https://github.com/crispy-09/goobkit.git
WAILS_VERSION=v3.1.0
GO_MIN_MINOR=26 # Go 1.26 or newer

REPO=$(cd "$(dirname "$0")/.." && pwd -P)
KIT="$(dirname "$REPO")/GoobKit"
OPTIONS_FILE="$REPO/.install-options"
SIGN_ID=${!SIGN_VAR:-}

say() { printf '%s\n' "$*"; }
die() { printf 'install.sh: %s\n' "$*" >&2; exit 1; }

usage() {
	cat <<EOF
Usage: scripts/install.sh [options]

Builds $APP_NAME from this checkout (a production build) and installs it for you.
GoobKit must sit next to this folder as ../GoobKit; if it is missing, the script offers to clone it.

  macOS   ~/Applications/$APP_NAME.app (--system: /Applications/$APP_NAME.app),
          signed ad hoc, or with your own identity when $SIGN_VAR is set
          (then through scripts/sign-macos.sh): a team's, or a certificate you made yourself
          (GoobBar's README, "No Apple developer account? Make your own signing certificate").
  Linux   the program in ~/.local/opt/goob/$BIN_NAME, a launcher in ~/.local/share/applications/,
          the icon in ~/.local/share/icons/hicolor/512x512/apps/.

Options:
  --prefix DIR   macOS: the folder the app goes into (instead of ~/Applications).
                 Linux: the prefix instead of ~/.local (DIR/opt/goob, DIR/share/...).
  --system       macOS only: install into /Applications.
  --uninstall    Remove what this script installed (with the same --prefix / --system, or the ones
                 remembered from the last install). Settings, downloads and logins are kept; the
                 script says where they are.
  --yes          Don't ask before cloning GoobKit.
  --help         Show this.

The options of the last install are remembered in .install-options, for scripts/update.sh.
EOF
}

# ---- options ----
PREFIX=""
SYSTEM=0
UNINSTALL=0
YES=0
while [ $# -gt 0 ]; do
	case "$1" in
	--prefix)
		if [ $# -lt 2 ] || [ -z "$2" ]; then die "--prefix needs a folder"; fi
		PREFIX=$2
		shift 2
		;;
	--prefix=*)
		PREFIX=${1#--prefix=}
		[ -n "$PREFIX" ] || die "--prefix needs a folder"
		shift
		;;
	--system) SYSTEM=1; shift ;;
	--uninstall) UNINSTALL=1; shift ;;
	--yes | -y) YES=1; shift ;;
	--help | -h) usage; exit 0 ;;
	*) die "unknown option: $1 (see --help)" ;;
	esac
done

OS=$(uname -s)
case "$OS" in
Darwin | Linux) ;;
*) die "$OS isn't supported by this script. Windows: see README.md, \"Install\" (a manual, untested path)." ;;
esac

[ -n "$PREFIX" ] && [ "$SYSTEM" = 1 ] && die "use either --prefix or --system, not both"
[ "$SYSTEM" = 1 ] && [ "$OS" != Darwin ] && die "--system is for macOS; on Linux use --prefix"

# An uninstall without a location takes the one remembered from the last install.
if [ "$UNINSTALL" = 1 ] && [ -z "$PREFIX" ] && [ "$SYSTEM" = 0 ] && [ -f "$OPTIONS_FILE" ]; then
	while IFS= read -r line; do
		case "$line" in
		--system) SYSTEM=1 ;;
		--prefix=*) PREFIX=${line#--prefix=} ;;
		esac
	done <"$OPTIONS_FILE"
fi

# Absolute prefix (it is written into the launcher and the remembered options).
if [ -n "$PREFIX" ]; then
	case "$PREFIX" in
	/*) ;;
	*) PREFIX="$(pwd -P)/$PREFIX" ;;
	esac
	# Tidy away "..": the folder itself, or else its parent, may already exist.
	if [ -d "$PREFIX" ]; then
		PREFIX=$(cd "$PREFIX" && pwd -P)
	elif [ -d "$(dirname "$PREFIX")" ]; then
		PREFIX="$(cd "$(dirname "$PREFIX")" && pwd -P)/$(basename "$PREFIX")"
	fi
fi

# ---- where things go ----
if [ "$OS" = Darwin ]; then
	if [ -n "$PREFIX" ]; then
		APPS_DIR=$PREFIX
	elif [ "$SYSTEM" = 1 ]; then
		APPS_DIR=/Applications
	else
		APPS_DIR="$HOME/Applications"
	fi
	DEST_APP="$APPS_DIR/$APP_NAME.app"
	DEST_EXE="$DEST_APP/Contents/MacOS/$BIN_NAME"
else
	BASE=${PREFIX:-$HOME/.local}
	DEST_EXE="$BASE/opt/goob/$BIN_NAME"
	DEST_DESKTOP="$BASE/share/applications/$BIN_NAME.desktop"
	DEST_ICON="$BASE/share/icons/hicolor/512x512/apps/$BIN_NAME.png"
fi

# Is the installed copy running? Only a process started from the path we would replace counts.
running() {
	if [ "$OS" = Linux ]; then
		for p in /proc/[0-9]*; do
			exe=$(readlink "$p/exe" 2>/dev/null) || continue
			case "$exe" in "$DEST_EXE" | "$DEST_EXE (deleted)") return 0 ;; esac
		done
		return 1
	fi
	# macOS: match the start of the command line exactly (pgrep takes an extended regular expression)
	pattern=$(printf '%s' "$DEST_EXE" | sed 's/[][\.*^$+?(){}|]/\\&/g')
	pgrep -f -- "^$pattern( |\$)" >/dev/null 2>&1
}

refuse_if_running() {
	if running; then
		die "$APP_NAME is running from $DEST_EXE. Quit it (its menu or tray icon: Quit) and run this again."
	fi
}

where_data_lives() {
	say ""
	say "Kept (this script never deletes them):"
	if [ "$OS" = Darwin ]; then
		say "  settings, the kept queue, unsent likes and plays: ~/Library/Application Support/$APP_NAME/"
		say "  downloads for offline listening: ~/.$BIN_NAME/ (or the folder chosen in Settings > Downloads)"
		say "  the server login and scrobbling logins: the login keychain, items named $BUNDLE_ID"
		say "  the suite theme shared by the Goob apps: ~/Library/Application Support/Goob/config/"
		say "    (a team-signed build keeps it in the Goob App Group's container instead)"
		say "  If Open at login was on, turn it off in Settings > General before removing the app,"
		say "  or remove $APP_NAME from System Settings > General > Login Items."
	else
		say "  settings, the kept queue, unsent likes and plays: \${XDG_CONFIG_HOME:-~/.config}/$APP_NAME/"
		say "  downloads for offline listening: ~/.$BIN_NAME/ (or the folder chosen in Settings > Downloads)"
		say "  the MPRIS cover: \${XDG_CACHE_HOME:-~/.cache}/$APP_NAME/"
		say "  the server login and scrobbling logins: the Secret Service keyring, service $BUNDLE_ID"
		say "  the suite theme shared by the Goob apps: \${XDG_CONFIG_HOME:-~/.config}/goob/"
		say "  Open at login, if it was on: \${XDG_CONFIG_HOME:-~/.config}/autostart/$BIN_NAME.desktop"
	fi
}

# ---- uninstall ----
if [ "$UNINSTALL" = 1 ]; then
	refuse_if_running
	removed=0
	if [ "$OS" = Darwin ]; then
		if [ -d "$DEST_APP" ]; then
			id=$(/usr/libexec/PlistBuddy -c "Print :CFBundleIdentifier" "$DEST_APP/Contents/Info.plist" 2>/dev/null || true)
			[ "$id" = "$BUNDLE_ID" ] || die "$DEST_APP isn't $APP_NAME ($BUNDLE_ID); left alone"
			rm -rf -- "$DEST_APP"
			say "removed $DEST_APP"
			removed=1
		fi
	else
		if [ -f "$DEST_DESKTOP" ]; then
			if grep -q '^X-Goob-Installed-By=install.sh$' "$DEST_DESKTOP"; then
				rm -f -- "$DEST_DESKTOP"
				say "removed $DEST_DESKTOP"
				removed=1
			else
				say "left $DEST_DESKTOP alone: this script didn't write it"
			fi
		fi
		for f in "$DEST_EXE" "$DEST_ICON"; do
			if [ -f "$f" ]; then
				rm -f -- "$f"
				say "removed $f"
				removed=1
			fi
		done
		rmdir "$(dirname "$DEST_EXE")" 2>/dev/null || true # opt/goob, only if empty
		if command -v update-desktop-database >/dev/null 2>&1; then
			update-desktop-database "$(dirname "$DEST_DESKTOP")" >/dev/null 2>&1 || true
		fi
	fi
	[ "$removed" = 1 ] || say "nothing of $APP_NAME was installed there"
	rm -f -- "$OPTIONS_FILE"
	where_data_lives
	exit 0
fi

# ---- prerequisites ----
missing=""
need() { missing="$missing
  - $*"; }

if [ "$OS" = Linux ]; then
	WAILS_INSTALL="go install -tags gtk3 github.com/wailsapp/wails/v3/cmd/wails3@$WAILS_VERSION"
else
	WAILS_INSTALL="go install github.com/wailsapp/wails/v3/cmd/wails3@$WAILS_VERSION"
fi

command -v git >/dev/null 2>&1 || need "git (macOS: xcode-select --install; Linux: your package manager)"

if command -v go >/dev/null 2>&1; then
	gov=$(go env GOVERSION 2>/dev/null | sed 's/^go//')
	gomaj=$(printf '%s' "$gov" | cut -d. -f1)
	gomin=$(printf '%s' "$gov" | cut -d. -f2)
	case "$gomaj$gomin" in *[!0-9]* | "") gomaj=0 gomin=0 ;; esac
	if [ "$gomaj" -lt 1 ] || { [ "$gomaj" = 1 ] && [ "$gomin" -lt "$GO_MIN_MINOR" ]; }; then
		need "Go 1.$GO_MIN_MINOR or newer (found $gov): https://go.dev/dl/"
	fi
	# The Wails CLI usually lands in Go's bin folder, which may not be on PATH.
	GOBIN_DIR=$(go env GOBIN)
	[ -n "$GOBIN_DIR" ] || GOBIN_DIR="$(go env GOPATH | cut -d: -f1)/bin"
	PATH="$PATH:$GOBIN_DIR"
	export PATH
else
	need "Go 1.$GO_MIN_MINOR or newer: https://go.dev/dl/ (macOS: brew install go)"
fi

if command -v node >/dev/null 2>&1 && command -v npm >/dev/null 2>&1; then
	nv=$(node -p 'process.versions.node' 2>/dev/null || echo 0.0.0)
	nmaj=$(printf '%s' "$nv" | cut -d. -f1)
	nmin=$(printf '%s' "$nv" | cut -d. -f2)
	if [ "$nmaj" -lt 20 ] || { [ "$nmaj" = 20 ] && [ "$nmin" -lt 19 ]; } || { [ "$nmaj" = 22 ] && [ "$nmin" -lt 12 ]; } || [ "$nmaj" = 21 ]; then
		need "Node.js 20.19+ or 22.12+ (found $nv; Vite needs it): https://nodejs.org/"
	fi
else
	need "Node.js 20.19+ or 22.12+ with npm: https://nodejs.org/ (macOS: brew install node)"
fi

if command -v wails3 >/dev/null 2>&1; then
	wv=$(wails3 version 2>&1 | head -n 1 | tr -d '[:space:]')
	[ "$wv" = "$WAILS_VERSION" ] || need "the Wails CLI $WAILS_VERSION (found ${wv:-an unknown version}): $WAILS_INSTALL"
else
	need "the Wails CLI $WAILS_VERSION: $WAILS_INSTALL"
fi

if [ "$OS" = Darwin ]; then
	xcode-select -p >/dev/null 2>&1 || need "the Xcode command line tools: xcode-select --install"
	if [ "$NEEDS_MPV" = 1 ]; then
		if [ ! -e /opt/homebrew/lib/libmpv.dylib ] && [ ! -e /usr/local/lib/libmpv.dylib ]; then
			if command -v brew >/dev/null 2>&1; then
				need "libmpv: brew install mpv"
			else
				need "libmpv from Homebrew: install Homebrew (https://brew.sh), then brew install mpv"
			fi
		fi
		command -v python3 >/dev/null 2>&1 || need "python3 (comes with the Xcode command line tools)"
	fi
else
	pkgs_deb="build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev"
	pkgs_rpm="gcc pkgconf-pkg-config gtk3-devel webkit2gtk4.1-devel"
	pkgs_arch="gcc pkgconf gtk3 webkit2gtk-4.1"
	if [ "$NEEDS_MPV" = 1 ]; then
		pkgs_deb="$pkgs_deb libmpv-dev"
		pkgs_rpm="$pkgs_rpm mpv-libs-devel"
		pkgs_arch="$pkgs_arch mpv"
	fi
	sys_missing=""
	command -v cc >/dev/null 2>&1 || command -v gcc >/dev/null 2>&1 || sys_missing="$sys_missing a C compiler,"
	if command -v pkg-config >/dev/null 2>&1; then
		pkg-config --exists gtk+-3.0 || sys_missing="$sys_missing GTK 3 (gtk+-3.0),"
		pkg-config --exists webkit2gtk-4.1 || sys_missing="$sys_missing WebKitGTK 4.1 (webkit2gtk-4.1),"
		if [ "$NEEDS_MPV" = 1 ]; then
			pkg-config --exists mpv || sys_missing="$sys_missing libmpv (mpv),"
		fi
	else
		sys_missing="$sys_missing pkg-config (and the libraries can't be checked without it),"
	fi
	if [ -n "$sys_missing" ]; then
		need "development packages:${sys_missing%,}. Install them with one of:
      Debian/Ubuntu: sudo apt install $pkgs_deb
      Fedora:        sudo dnf install $pkgs_rpm  (mpv-libs-devel is in RPM Fusion)
      Arch:          sudo pacman -S $pkgs_arch"
	fi
fi

if [ -n "$missing" ]; then
	say "Missing before $APP_NAME can be built:$missing" >&2
	exit 1
fi

# ---- GoobKit, next to this folder as ../GoobKit (the name and its case matter) ----
is_goobkit() { [ -f "$1/ui/package.json" ] && [ -f "$1/go/theme/go.mod" ]; }

if [ -d "$KIT" ] && is_goobkit "$KIT"; then
	# On a case-insensitive disk (macOS) ../goobkit passes the test above; the folder still has to be called GoobKit.
	[ -n "$(find "$(dirname "$REPO")" -maxdepth 1 -name GoobKit -type d)" ] ||
		die "the GoobKit folder next to this one must be named exactly GoobKit (found another spelling); rename it"
	say "GoobKit: $KIT"
elif [ -e "$KIT" ]; then
	die "$KIT exists but isn't GoobKit. Move it aside, or put a GoobKit checkout there ($GOOBKIT_URL)."
else
	for other in "$(dirname "$REPO")"/[Gg][Oo][Oo][Bb][Kk][Ii][Tt]; do
		[ -d "$other" ] && die "found $other: the folder must be named exactly GoobKit (rename it)"
	done
	if [ "$YES" != 1 ]; then
		if [ ! -t 0 ]; then
			die "GoobKit isn't at $KIT. Clone it there ($GOOBKIT_URL), or run again with --yes to let this script do it."
		fi
		printf 'GoobKit is needed at %s.\nClone %s there now? [y/N] ' "$KIT" "$GOOBKIT_URL"
		read -r answer
		case "$answer" in
		y | Y | yes | Yes) ;;
		*) die "not cloned. Put a GoobKit checkout at $KIT and run this again." ;;
		esac
	fi
	git clone "$GOOBKIT_URL" "$KIT"
fi

refuse_if_running

# ---- build ----
say ""
say "Building $APP_NAME (a production build)..."
(cd "$KIT" && npm ci --no-audit --no-fund)
(cd "$REPO/frontend" && npm ci --no-audit --no-fund)
cd "$REPO"
if [ "$OS" = Darwin ]; then
	wails3 package
	BUILT_APP="$REPO/bin/$BIN_NAME.app"
	[ -d "$BUILT_APP" ] || die "the build didn't make $BUILT_APP"
else
	wails3 build EXTRA_TAGS="$LINUX_TAGS"
	BUILT_EXE="$REPO/bin/$BIN_NAME"
	[ -x "$BUILT_EXE" ] || die "the build didn't make $BUILT_EXE"
fi

# ---- sign (macOS) ----
# codesign, showing its output only when it fails ("replacing existing signature" is expected)
adhoc_sign() {
	if ! out=$(codesign --force --sign - "$1" 2>&1); then
		printf '%s\n' "$out" >&2
		die "codesign failed for $1"
	fi
}
SIGNED_WITH=""
if [ "$OS" = Darwin ]; then
	if [ -n "$SIGN_ID" ]; then
		say "Signing with the identity in $SIGN_VAR..."
		"$REPO/scripts/sign-macos.sh" "$BUILT_APP"   # says which trust mode it has
		# team: a Team ID in the signature; cert: a certificate of your own without one
		case $(codesign -dv "$BUILT_APP" 2>&1 | sed -n 's/^TeamIdentifier=//p') in
		[A-Z0-9][A-Z0-9][A-Z0-9][A-Z0-9][A-Z0-9][A-Z0-9][A-Z0-9][A-Z0-9][A-Z0-9][A-Z0-9]) SIGNED_WITH=team ;;
		*) SIGNED_WITH=cert ;;
		esac
	else
		say "Signing ad hoc ($SIGN_VAR isn't set)..."
		if [ "$NEEDS_MPV" = 1 ]; then
			# Copy libmpv and the Homebrew libraries it needs into the app, so it keeps working when Homebrew's mpv
			# changes or goes. Each library is re-signed ad hoc (install_name_tool breaks their signatures).
			python3 "$REPO/scripts/bundle_libmpv.py" "$BUILT_APP"
			for lib in "$BUILT_APP"/Contents/Frameworks/*.dylib; do
				[ -e "$lib" ] || continue
				adhoc_sign "$lib"
			done
		fi
		adhoc_sign "$BUILT_APP"
		SIGNED_WITH=adhoc
		say "trust mode: ad hoc: nobody (trusts no other Goob app)"
	fi
	codesign --verify --strict "$BUILT_APP"
fi

# ---- install ----
refuse_if_running
if [ "$OS" = Darwin ]; then
	mkdir -p "$APPS_DIR"
	[ -w "$APPS_DIR" ] || die "can't write to $APPS_DIR (this script doesn't use sudo). Use --prefix or the default ~/Applications."
	if [ -e "$DEST_APP" ]; then
		id=$(/usr/libexec/PlistBuddy -c "Print :CFBundleIdentifier" "$DEST_APP/Contents/Info.plist" 2>/dev/null || true)
		[ "$id" = "$BUNDLE_ID" ] || die "$DEST_APP exists and isn't $APP_NAME ($BUNDLE_ID); move it away first"
	fi
	STAGE="$APPS_DIR/.$APP_NAME.app.installing"
	rm -rf -- "$STAGE"
	ditto "$BUILT_APP" "$STAGE"
	rm -rf -- "$DEST_APP"
	mv "$STAGE" "$DEST_APP"
	codesign --verify --strict "$DEST_APP"
	say ""
	say "Installed $DEST_APP"
else
	mkdir -p "$(dirname "$DEST_EXE")" "$(dirname "$DEST_DESKTOP")" "$(dirname "$DEST_ICON")"
	if [ -f "$DEST_DESKTOP" ] && ! grep -q '^X-Goob-Installed-By=install.sh$' "$DEST_DESKTOP"; then
		die "$DEST_DESKTOP exists and wasn't written by this script; move it away first"
	fi
	cp "$BUILT_EXE" "$DEST_EXE.installing"
	chmod 755 "$DEST_EXE.installing"
	mv -f "$DEST_EXE.installing" "$DEST_EXE"
	cp "$REPO/build/appicon.png" "$DEST_ICON"
	# The Exec path is quoted, so a folder with a space in its name works.
	cat >"$DEST_DESKTOP.installing" <<EOF
[Desktop Entry]
Type=Application
Name=$APP_NAME
Comment=$DESKTOP_COMMENT
Exec="$DEST_EXE"
Icon=$DEST_ICON
Terminal=false
Categories=$DESKTOP_CATEGORIES
X-Goob-Installed-By=install.sh
EOF
	mv -f "$DEST_DESKTOP.installing" "$DEST_DESKTOP"
	if command -v update-desktop-database >/dev/null 2>&1; then
		update-desktop-database "$(dirname "$DEST_DESKTOP")" >/dev/null 2>&1 || true
	fi
	say ""
	say "Installed $DEST_EXE"
	say "  launcher: $DEST_DESKTOP"
	say "  icon:     $DEST_ICON"
fi

# Remember the options for scripts/update.sh (and --uninstall).
{
	[ "$SYSTEM" = 1 ] && printf '%s\n' --system
	[ -n "$PREFIX" ] && printf '%s\n' "--prefix=$PREFIX"
	{ [ "$SIGNED_WITH" = team ] || [ "$SIGNED_WITH" = cert ]; } && printf '%s\n' "# signed with $SIGN_VAR"
	true
} >"$OPTIONS_FILE"

# ---- what this build can and can't do ----
say ""
if [ "$OS" = Darwin ] && [ "$SIGNED_WITH" = adhoc ]; then
	cat <<EOF
This is an ad hoc signed build. Compared with a build signed with an identity:
  - It can't be a media source: GoobBar and GoobLink won't see or control it. The media source's trust
    check needs a certificate in the signature: an Apple team's, or one you made yourself (set $SIGN_VAR
    and run this again; see README.md, and GoobBar's README, "No Apple developer account?").
  - Its identity changes with every build, so after each rebuild or update macOS may ask whether
    $APP_NAME may use its saved logins in the keychain. Choose Always Allow.
  - It keeps the suite theme in ~/Library/Application Support/Goob/config/, not in the Goob App Group
    shared by team-signed Goob apps, so its Appearance isn't shared with those.
  - It isn't notarised: it runs on this Mac, where it was built. Don't copy it to another Mac.
EOF
elif [ "$OS" = Darwin ] && [ "$SIGNED_WITH" = cert ]; then
	say "Signed with your own certificate (no Apple team; a development signature, for this Mac only; not notarised)."
	say "The Goob apps signed with this same certificate trust each other; sign them all with it. Its suite"
	say "theme is in ~/Library/Application Support/Goob/config/, shared with those apps."
elif [ "$OS" = Darwin ]; then
	say "Signed with your identity (a development signature, for this Mac only; not notarised)."
fi
say "Open $APP_NAME from your applications. To update later: scripts/update.sh"
