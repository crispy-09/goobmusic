# GoobMusic

A music library and player for a Subsonic/Navidrome server, on macOS, Windows and Linux. It appears on the Touch Bar and the phone by being a **media source** for GoobBar and GoobLink (GoobKit's contract, `../GoobKit/contracts/media-source.md`). It is its own player: **no Spotify**, no following of other apps' playback, and **no Touch Bar code**.

**Status: first milestone built and run on macOS** with a mock server (never a real one): the core, the media source, the window and the signed build. Seen working as a source in GoobBar's preview window. Windows and Linux: the code compiles for both (not linked, not run).

![Now playing, with word-lit synced lyrics (mock server, test data)](docs/screenshots/app-now-playing.png)

![GoobBar's preview showing GoobMusic: lyric line with word lighting](docs/screenshots/goobbar-preview-lyrics.png)

More in `docs/screenshots/` (queue, album page, Shown in, the bar's title card and controls).

## Decisions

- **Playback engine: libmpv**, driven from Go through cgo, on all three systems: every format, gapless. A build needs libmpv (macOS: `brew install mpv`; Linux: `libmpv-dev`; Windows: libmpv's headers and import library).
- **No Spotify.** **No Touch Bar code**: GoobBar's media plugin draws GoobMusic from the media source.
- The Go helper for the contract lives in GoobKit (`../GoobKit/go/mediasource`, module `goobkit/mediasource`), used here through a `replace` line in `go.mod`.

## What exists

- **`internal/subsonic`**: the Subsonic/OpenSubsonic client: ping, artists, artist, album lists, album, song, playlists, starred, search3, star/unstar, scrobble (now playing and submission), stream URL, cover art, lyrics. Lyrics use OpenSubsonic `getLyricsBySongId` with `enhanced=true` when the server has `songLyrics` v2 (word cues, line ends, offset), else plain `getLyrics`. Token auth (`t`/`s`); URLs with the token are never logged or shown (errors are stripped of them).
- **`internal/queue`**: play, enqueue (next or last), insert, move, remove, clear, shuffle as an order (the upcoming items; off restores the original order), repeat off/all/one, previous/next/following.
- **`internal/player`**: libmpv with gapless playback (`gapless-audio`, the next item kept queued in mpv's playlist), exact seeks, volume, rate, and an exact position clock: position at a time (`positionAt`), anchored from mpv's `time-pos` and re-checked against several readings, never a tick. mpv's built-in Lua scripts are off.
- **`internal/core`**: the player without UI: login (kept in the system keychain), queue and playback together, lyrics (fetched per song, cached), scrobbling, and the media source.
- **The media source**: id and signing identifier `dev.goob.music`, kind `library`, capabilities `play pause next previous seek queue lyrics artwork playItems shuffle repeat volume rate`. State, queue window and lyrics pushed; artwork scaled to fit 512 KB. `playItems` (hand-over): items from `dev.goob.music` are found by id; otherwise by ISRC/MusicBrainz id, else title (also without bracketed parts such as "(Remastered)") with artist, album and duration as tie-breakers. Playback starts as soon as the start item is found (if it isn't found, the next found item starts at 0 and the position is ignored); when the request says playing, the time since it arrived is added to the position. The reply comes once the start item has opened (at most about 14 s after the request; `internal` if it can't be played). Items still being looked up are added when found (`pending`), next to their neighbours from the request (after the nearest earlier one still queued, else before the nearest later one, else at the end), and dropped if the queue was replaced meanwhile. `notFound` when nothing matches. `next` at the end of the queue answers `ok` and changes nothing.
- **`internal/keychain`**: macOS Keychain (Security framework), Linux Secret Service and Windows Credential Manager (`go-keyring`). Stores the server URL, user and a salted token, never the password, under service `dev.goob.music`, account `server-login`.
- **Playback failures**: a song that can't be opened is skipped, up to 3 in a row (fewer in a shorter queue); then playback stops paused on the first of them with a line in the transport bar ("Couldn't play these songs. The server may be unreachable."). A stream that ends more than 5 s before the song's length is a lost connection: playback stops paused where it was cut ("Lost the connection to the server. Press play to try again.") and Play resumes there. A song of unknown length is reported with `duration: null`. With repeat one, each play of the song is scrobbled.
- **The app** (Wails v3 from GoobKit's template, Svelte 5, GoobKit components): sign-in; Albums (sort), Artists and artist pages, Playlists, Liked, Search; album and playlist pages (Play, Shuffle, row menu: Play next, Add to queue, Like); Now Playing with artwork and synced lyrics (word lighting when the server has word cues, click a line to seek); Queue (drag or Alt+arrows to reorder, remove, clear with Undo; edits name the song by its queue id, so an edit can't land on another song when the queue changed meanwhile); a transport bar on every pane; settings panes Server, Playback (gapless, report plays), Shown in (switch for being a media source, the connected apps, any problem) and General (theme, menu bar icon, open at login); the menu bar panel with the current song and controls. Cover art comes to the page through the app's own `/cover/<id>` route, so no URL with the login reaches the web view.
- **Tools** (development): `tools/mockserver` (a fake OpenSubsonic library, below), `tools/consumer` (a test consumer, signed like GoobBar), `tools/signin` (stores the mock's login in the keychain as the signed app would, for runs without clicking).
- **`internal/mocksubsonic`**: the mock server used by the tests and for running the app: 6 artists, 16 albums, 279 generated songs (FLAC, MP3, WAV), word-synced English and Japanese lyrics, line-synced, unsynced and none, a 350-byte title, a 240-track "Gapless Suite" (one continuous signal cut in 2-second tracks), playlists (10, 243 and 0 songs), starred items. Login `test` / `test-password`.

## Build and run

Needs Go 1.26+, Node/npm, the Wails CLI v3.1.0 (`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`), libmpv, and GoobKit checked out next to this folder (`../GoobKit`: the UI package and `go/mediasource`).

- Tests: `go test -tags goobdev ./...` (about 2 minutes; mpv's null audio output, never sound). The `goobdev` tag lets an unsigned test binary serve as a source and accept unsigned consumers; without it the core tests can't serve. The keychain test writes to the real keychain and runs only with `GOOBMUSIC_TEST_KEYCHAIN=1`.
- Development build: `wails3 build`, then `GOOBMUSIC_AO=null GOOBMUSIC_KEYCHAIN=memory bin/goobmusic`. `GOOBMUSIC_AO` picks mpv's audio output (`null`: silent); `GOOBMUSIC_KEYCHAIN=memory` keeps the login only while the app runs (an unsigned build changes identity every build, and the system would ask each time whether it may read the saved login). An unsigned build can't be a media source; Shown in says so.
- Mock server: `go run ./tools/mockserver -addr 127.0.0.1:4533 -data <scratch folder>`; sign in to `http://127.0.0.1:4533` as `test` / `test-password`.
- **Signed macOS build** (needed to be a media source): `wails3 package`, then `GOOBMUSIC_SIGN_ID="<Goob team signing identity>" scripts/sign-macos.sh`. The script copies libmpv and its ~49 Homebrew libraries into `Contents/Frameworks` (`scripts/bundle_libmpv.py`; about 66 MB), signs them and the app with the identity, hardened runtime, identifier `dev.goob.music` and the entitlement `com.apple.security.application-groups = [<TeamID>.dev.goob]`. The Team ID is read from the identity at signing time and written only to a temporary folder. Signing uses `--timestamp=none`, which makes this a development signature (fine on this Mac, not for distribution). `scripts/sign-macos.sh --tool <binary> <identifier>` signs a development tool the same way (`tools/consumer` as `dev.goob.bar`, `tools/signin` as `dev.goob.music`).
- Linux packages (nfpm) depend on libmpv (`libmpv2`, `mpv-libs`, `mpv`).
- **Licences**: the signed macOS app carries Homebrew's libmpv and ffmpeg libraries, which are GPL builds. A build given to anyone else must therefore either be released as open source under the GPL (its complete source available to whoever receives it, with the licence texts; giving it away free of charge is not what matters, source availability is), or bundle LGPL builds of libmpv and ffmpeg instead. Nothing here is distributed today.

## What was checked (macOS 27.2.1, Apple M2, mock server only)

- **Tests**, all passing (also with `-race`): queue, keychain (a test account, removed; opt-in), the mock server, the player (null output: start, clock, gapless advance, seek, pause, end, the clock at rate 1.5, entries forgotten), and the core end to end through a real consumer connection: transport commands, all lyric kinds, the queue window and paging, `playQueueItem` (including `stale`), `playItems` (ids, ISRC, title with a bracket, missing start item, nothing found), artwork, scrobbling (also with repeat one), the end of the queue, gapless turned off (and turned off mid-song), unplayable songs (the mock's server down for 5 s: 11 song changes over 2 tracks, then stopped paused on the first with the problem shown; Play plays once it's back), a connection lost mid-stream (cut at 1.85 s, stopped paused at 2.00 s, resumed there), late hand-over finds placed by their neighbours and dropped after the queue was replaced, a song of unknown length, extensions asked again after a network failure, the cover cache's size when an entry is replaced and one fetch for concurrent requests.
- **Hand-over timing** (`playItems`, playing, with a title search slowed to 300 ms in the test): the reply came after 340 ms and the new player was **39–41 ms behind** the old one (the time to open the stream; no seek compensation). Against the signed app with `tools/consumer`, measured from before the consumer started: about **50 ms** behind once warm, 365 ms on the first request after start (the first stream and connection).
- **Gapless**: mpv's output recorded with `ao=pcm` and compared frame by frame with the source signal. WAV files: 132,300 frames in, 132,300 out, 0 discontinuities. **FLAC streamed from the mock over HTTP**, 5 tracks: 441,000 frames in, 441,000 out, no leading silence, **0 frames differing** (bit-exact).
- **Position clock**: the position a consumer computes from the state (`position` + elapsed × rate) against mpv's own, over 9 s: worst **12–16 ms**; at rate 1.5, worst **6.9 ms**. `outputLatency` is sent as 0 because mpv's `time-pos` already subtracts the audio still in the output; that holds for built-in output and is unverified on Bluetooth or AirPlay, where the device's own delay may not be counted. GoobBar's progress line against that same clock: within **±17 ms** over 8 samples (limited by the bar's 3-decimal fraction, 24 ms on a 24 s song, and the time a dump takes).
- **As a source, for real**: the signed app (`dev.goob.music`) with GoobBar's host built from `../GoobBar` (copy, signed) in preview mode: GoobMusic listed and connected under its sources; song title card, artwork, lyric line with **word lighting** shown; play/pause, next, previous (restart after 3 s, then the song before) and seek from the bar's controls reached GoobMusic. With `tools/consumer` signed as `dev.goob.bar` (alongside GoobBar's own connection): `getQueue`, `playQueueItem`, `stale`, `playItems` (by id; by title with a missing item), `getArtwork`, `setVolume`. An unsigned program was refused, and so was a signed consumer claiming another id in `hello`. Shown in listed GoobBar while it was connected. Re-checked after the trust changes (check by own identity, `consumer.id` verified): GoobBar connected and welcomed, the signed consumer's `playItems`/`getState` worked.
- **CPU and memory** (the signed app, window hidden, null output; the web view's own processes not counted): playing **0.8 %** CPU, paused **0.1 %**; footprint **60 MB**.
- **The window**: every pane driven against the mock (sign-in errors, library panes, pages, menus, lyrics in English and Japanese, seeking from a lyric line, queue drag, settings, the menu bar panel, light and dark, narrow windows, long and Japanese titles).
- **Windows and Linux: not run.** The pure-Go parts build for both; the cgo player and core compile for both with `zig cc` and libmpv's headers (not linked). The keychain there is `go-keyring`, unrun; the Wails app itself was not built for either.

## Quirks

- Homebrew's `mpv.pc` requires keg-only `libarchive`, so on macOS the cgo flags point at `/opt/homebrew` (and `/usr/local`) directly instead of using pkg-config.
- Under the hardened runtime, a library from another team is refused (hence the bundling), and LuaJIT's JIT gets the process killed (hence mpv's scripts are off).
- The keychain item is readable without a prompt only by programs signed like the one that saved it (same identifier and certificate). `tools/signin` is signed as `dev.goob.music` for that reason.
- Linking prints a warning that libmpv was built for a newer macOS than the target (11.0); harmless.
- Shuffle with "Play" keeps the chosen song first and shuffles the rest.
- At the end of the queue (repeat off) playback goes back to the first item, paused.
- A server given as `http://` is marked in Server settings and sign-in: the login token travels unencrypted.
- "Lost connection" is decided by a stream ending more than 5 s before the song's stated length; a server that states lengths wrongly would trip it.

## Not done or not tested

- Real audio output (only `null` and `pcm` were used), AirPlay or output device choice, media keys, ReplayGain, crossfade, downloads/offline, podcasts.
- A real Subsonic or Navidrome server, servers without token auth (LDAP-backed logins need the password itself), slow or failing networks beyond the mock's errors.
- The menu bar panel's controls with the signed build; the album sort, volume slider and mute, keyboard-only navigation (the queue's keyboard paths included), error toasts (no failure was caused in the window).
- Liking albums and artists (only songs).
- MP3 gapless (encoder delay) was not measured.
- A Developer ID (release) build and notarisation.

## Open questions

- **Where lyrics live** beyond the server's: LyricsBar's `lyricsd.py` finds lyrics elsewhere. GoobMusic only uses what the server has.
- **The user's data**: LyricsBar's downloads and settings under `the legacy LyricsBar data folder/`. Migrate, read in place, or start fresh?
- **Which features** next: downloads, crossfade, ReplayGain, playlists editing, media keys, casting, history.
- Hand-over matching by title strips bracketed parts, so "Song (Live)" can match the studio "Song" when nothing better exists. Keep or tighten?

## Android: assessed, parked

The user asked how realistic an Android GoobMusic would be, for better integration than Symfonium allows.

- **Realistic:** a basic Subsonic player (browse, play, queue, downloads, lyrics). Android's Media3 library provides playback, the queue, the media session, the notification and offline caching.
- **What it would buy:** exact hand-over. Both ends would share song ids and real queues, so nothing is matched by name, nothing is left out, and position and queue could stay in step continuously.
- **The cost:** matching what Symfonium already does well (gapless, Android Auto, casting, transcoding, years of polish) is months of work, and the UI can't be shared with the desktop app.
- **Recommendation:** keep Symfonium for now. Revisit now that GoobMusic exists on the desktop; its server client and queue logic would carry over in design if not in code.
