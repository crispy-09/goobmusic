# AGENTS.md: GoobMusic

A briefing for coding agents (and humans) working in this repository. `README.md` is the full description of
what exists, how it was checked, its quirks and what is not done; read it before changing anything.

## What this is

GoobMusic is a desktop music player for a Subsonic / Navidrome (OpenSubsonic) server: a Go core (libmpv through
cgo for gapless playback), a Svelte 5 window drawn by Wails v3, downloads for offline listening, synced lyrics and
scrobbling. It is also a **media source** for GoobBar and GoobLink (GoobKit's contract,
`../GoobKit/contracts/media-source.md`). It is one person's hobby project, part of a small suite of "Goob" apps
that share one look through GoobKit. MIT licence.

Settled scope: **no Spotify** (it is its own player, not a display for other players) and **no Touch Bar code**
(GoobBar draws GoobMusic from the media source).

## GoobKit sits next to this folder

GoobKit (https://github.com/crispy-09/goobkit) must be checked out as `../GoobKit`, named exactly that (the case
matters on Linux): `go.mod` has `replace` lines to `../GoobKit/go/...` and `frontend/package.json` points at
`../../GoobKit/ui`. Components, tokens and the window frame come from there. If GoobKit lacks something, add it
there (or note it in `docs/feedback.md`); don't build a stand-in inside this repo.

## Folder map

- `main.go`, `music.go`, `settings.go`, `downloads.go`, `scrobbling.go`, `tray.go`, `dock_*.go`, `mpris_*.go`,
  `nowplaying_*.go`: the app shell and the services the window calls. `settings.go` holds the fixed list of
  settings the window may change, each with its type and range checked.
- `internal/subsonic`: the Subsonic/OpenSubsonic client. `internal/queue`: the queue. `internal/player`: libmpv,
  gapless playback, the position clock, sound levels. `internal/core`: the player without UI (login, queue,
  lyrics, scrobble counting, the media source, reaching the server). `internal/offline`: downloads.
  `internal/scrobble`: ListenBrainz and Last.fm. `internal/mpris` (Linux) and `internal/nowplaying` (macOS):
  what is playing, shown to the system. `internal/keychain`: the system keychain. `internal/mocksubsonic`: the
  mock server used by tests and for running the app.
- `frontend/src`: the window (`App.svelte`, `views/`, `panes/`, `components/`, `lib/`). Navigation is a real
  history (`lib/nav.svelte.js`); long lists are virtualised (`components/VirtualList.svelte`).
- `tools/`: `mockserver` (a fake library), `gaplesscheck`, `consumer` (a test consumer of the media source),
  `signin` (stores the mock's login for a signed build).
- `build/`: Wails build assets and Taskfiles. `scripts/`: `install.sh`, `update.sh`, `sign-macos.sh`,
  `bundle_libmpv.py`. `docs/`: `feedback.md` (what belongs to other repos) and screenshots (mock data only).

## Build and test

Needs Go 1.26+, Node 20.19+ or 22.12+ with npm, the Wails CLI v3.1.0, libmpv, and `../GoobKit`.

```
(cd ../GoobKit && npm ci)
(cd frontend && npm ci)
go test -tags goobdev ./...                      # Linux with GTK 3: -tags "goobdev gtk3"
wails3 build                                     # bin/goobmusic; Linux: wails3 build EXTRA_TAGS=gtk3
go run ./tools/mockserver -addr 127.0.0.1:4533 -data /tmp/goob-scratch &
GOOBMUSIC_AO=null GOOBMUSIC_KEYCHAIN=memory GOOBMUSIC_INSTANCE=dev bin/goobmusic
```

Sign in to `http://127.0.0.1:4533` as `test` / `test-password`. `GOOBMUSIC_AO=null` is silent output;
`GOOBMUSIC_KEYCHAIN=memory` keeps the login in memory (an unsigned build would otherwise make the keychain prompt
on every rebuild); `GOOBMUSIC_INSTANCE=<name>` gives the copy its own settings and keeps it from serving as a
media source; `GOOB_CONFIG_DIR=<scratch folder>` keeps Appearance changes away from the other Goob apps. The
`goobdev` tag lets unsigned tests serve as a source. The keychain test runs only with
`GOOBMUSIC_TEST_KEYCHAIN=1`. More switches are in the README under *Build and run*.

## Rules

- **Test only against the mock server** (`tools/mockserver`, `internal/mocksubsonic`) and local fakes, never a
  real account, server or credentials. Scrobbling tests use `httptest` fakes and made-up tokens. Tests use mpv's
  `null` output; if you must play sound, keep the volume low and say so.
- **Never log or show a URL that carries a login.** Subsonic URLs carry the token: they never reach logs, error
  text or the page (covers go through the app's own `/cover/<id>` route). Scrobbling secrets go to Go once and
  are kept in the keychain, never in `settings.json`, queue files or logs.
- **Nothing of anyone's data in the repo**: no names, addresses, tokens, server addresses, song lists. Screenshots
  show the mock's test data only. Commits use a noreply address.
- **Every feature gets its own switch**, in the Settings pane it belongs to. Nothing that wouldn't ship (debug
  text, test hooks) stays in the UI; development-only behaviour sits behind `GOOBMUSIC_INSTANCE` or the `goobdev`
  tag.
- **Downloads never touch what GoobMusic can't prove it made** (the marker, the index; never through a link). Keep
  that when changing `internal/offline`.
- **Linux test runs** go on a private session bus with the XDG folders pointed at a scratch folder, so the MPRIS
  name and the tray never reach a real desktop session.

## Window design (settled; don't reopen without the maintainer)

- One look on every system: no Liquid Glass, no separate native macOS look, no `backdrop-filter`, nothing that
  only works in WebKit on macOS (it must work in WebKitGTK).
- **Frame and card**: one frame background holds the top bar, sidebar, docked right panel and transport bar with
  no lines between them; the page sits in a rounded, outlined card and scrolls inside it. This is GoobKit's
  framed `AppWindow` and its tokens: no local frame CSS or `:global` overrides of kit components.
- **The sidebar is the library only**: Home, Library (Albums, Artists, Songs, Playlists, Liked), the user's
  playlists. No "Playing" group, no settings in it.
- **Playing lives in the transport bar.** Queue and lyrics open in the **right panel** (no tabs); **Now Playing
  is a full view** over the card, with the controls only in the transport bar; Settings is its own view. The
  right panel's open state doesn't depend on the page.
- **Tokens only**: no hard-coded colours (the suite theme sets them, and the accent comes from the desktop picture
  by default, so it must work in light and dark). **Icons are one colour**; the accent marks only what is
  selected or active. Artwork colour stays local (`lib/tint.js`, `lib/accent.js`); never write it to the shared
  theme file.

## Signing (macOS)

`scripts/sign-macos.sh` signs a `wails3 package` build with the identity in `GOOBMUSIC_SIGN_ID` and bundles
libmpv. The Team ID is read from the identity at signing time and never written into the repo. An identity
without a Team ID (a certificate the user made, GoobBar's README "No Apple developer account?") gives
own-certificate mode: no App Group, library validation off, and only Goob apps signed with that same certificate
trust it. An ad hoc build can't be a media source. Don't add identities, Team IDs or provisioning details to the
repo.

## Documents and reporting

- **Edit documents in place.** The README says how things are now; no "later changes" paragraphs. Quirks and limits
  get written down where they belong.
- **Report honestly**: say what was tested, on which system and against what (mock, fake, real), and what wasn't.
  Don't call something working that has only compiled. Windows has never been run.
