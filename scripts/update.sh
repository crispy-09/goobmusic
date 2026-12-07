#!/usr/bin/env bash
# Updates this checkout and ../GoobKit from their remotes (fast-forward only), then rebuilds and reinstalls with the
# options of the last install (remembered by scripts/install.sh in .install-options). Extra arguments are passed to
# install.sh. There are no binary releases and no in-app updater: this is how an install is kept up to date.
set -eu
set -o pipefail

APP_NAME=GoobMusic
SIGN_VAR=GOOBMUSIC_SIGN_ID

REPO=$(cd "$(dirname "$0")/.." && pwd -P)
KIT="$(dirname "$REPO")/GoobKit"
OPTIONS_FILE="$REPO/.install-options"

die() { printf 'update.sh: %s\n' "$*" >&2; exit 1; }

case "${1:-}" in
--help | -h)
	cat <<EOF
Usage: scripts/update.sh [install.sh options]

Pulls this checkout and ../GoobKit (git pull --ff-only), then runs scripts/install.sh with the options
of the last install (and any options given here). Refuses when either checkout has local changes or
has diverged from its remote. Quit $APP_NAME before running it, and reopen it afterwards.
EOF
	exit 0
	;;
esac

UPDATE_ARGS=("$@")
[ -d "$KIT/.git" ] || die "no GoobKit checkout at $KIT (scripts/install.sh can clone it)"

pull() {
	dir=$1
	name=$2
	cd "$dir"
	branch=$(git symbolic-ref -q --short HEAD) || die "$name ($dir) isn't on a branch; check out one first"
	upstream=$(git rev-parse -q --abbrev-ref --symbolic-full-name '@{u}' 2>/dev/null) ||
		die "$name ($dir): the branch $branch has no upstream to pull from"
	if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
		die "$name ($dir) has local changes; commit or stash them first (git status shows them)"
	fi
	git fetch --quiet
	ahead=$(git rev-list --count "$upstream..HEAD")
	behind=$(git rev-list --count "HEAD..$upstream")
	if [ "$ahead" != 0 ] && [ "$behind" != 0 ]; then
		die "$name ($dir) has diverged from $upstream ($ahead local, $behind new commits); sort it out with git first"
	fi
	if [ "$behind" = 0 ]; then
		printf '%s: up to date (%s)\n' "$name" "$upstream"
	else
		git pull --ff-only --quiet
		printf '%s: pulled %s new commit(s) from %s\n' "$name" "$behind" "$upstream"
	fi
}

printf 'Quit %s before updating: install.sh won'"'"'t replace a running copy.\n' "$APP_NAME"
pull "$REPO" "$APP_NAME"
pull "$KIT" GoobKit

set --
if [ -f "$OPTIONS_FILE" ]; then
	while IFS= read -r line; do
		case "$line" in
		'' | '#'*) ;;
		*) set -- "$@" "$line" ;;
		esac
	done <"$OPTIONS_FILE"
	if grep -q "^# signed with $SIGN_VAR" "$OPTIONS_FILE" && [ -z "$(eval "printf '%s' \"\${$SIGN_VAR:-}\"")" ]; then
		printf 'Note: the last install was signed with %s, which isn'"'"'t set now; this one will be signed ad hoc.\n' "$SIGN_VAR"
	fi
fi

"$REPO/scripts/install.sh" "$@" "${UPDATE_ARGS[@]+"${UPDATE_ARGS[@]}"}"
printf '\nOpen %s again to run the new version.\n' "$APP_NAME"
