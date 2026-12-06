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

- **`internal/subsonic`**: the Subsonic/OpenSubsonic client: ping, artists, artist, album lists, album, song, playlists (also creating one and adding songs), starred, search3 (also every song, with an empty query), top songs, similar artists, random songs, star/unstar, scrobble (now playing and submission), stream URL, cover art, lyrics. Lyrics use OpenSubsonic `getLyricsBySongId` with `enhanced=true` when the server has `songLyrics` v2 (word cues, line ends, offset), else plain `getLyrics`. Token auth (`t`/`s`); URLs with the token are never logged or shown (errors are stripped of them).
- **`internal/queue`**: play, enqueue (next or last), insert, move, remove, clear, shuffle as an order (the upcoming items; off restores the original order), repeat off/all/one, previous/next/following.
- **`internal/player`**: libmpv with gapless playback (`gapless-audio`, the next item kept queued in mpv's playlist), exact seeks, volume, rate, and an exact position clock: position at a time (`positionAt`), anchored from mpv's `time-pos` and re-checked against several readings, never a tick. mpv's built-in Lua scripts are off.
- **`internal/core`**: the player without UI: login (kept in the system keychain), queue and playback together, lyrics (fetched per song, cached), scrobbling, and the media source.
- **The media source**: id and signing identifier `dev.goob.music`, kind `library`, capabilities `play pause next previous seek queue lyrics artwork playItems shuffle repeat volume rate`. State, queue window and lyrics pushed; artwork scaled to fit 512 KB. `playItems` (hand-over): items from `dev.goob.music` are found by id; otherwise by ISRC/MusicBrainz id, else title (also without bracketed parts such as "(Remastered)") with artist, album and duration as tie-breakers. Playback starts as soon as the start item is found (if it isn't found, the next found item starts at 0 and the position is ignored); when the request says playing, the time since it arrived is added to the position. The reply comes once the start item has opened (at most about 14 s after the request; `internal` if it can't be played). Items still being looked up are added when found (`pending`), next to their neighbours from the request (after the nearest earlier one still queued, else before the nearest later one, else at the end), and dropped if the queue was replaced meanwhile. `notFound` when nothing matches. `next` at the end of the queue answers `ok` and changes nothing.
- **`internal/keychain`**: macOS Keychain (Security framework), Linux Secret Service and Windows Credential Manager (`go-keyring`). Stores the server URL, user and a salted token, never the password, under service `dev.goob.music`, account `server-login`.
- **Playback failures**: a song that can't be opened is skipped, up to 3 in a row (fewer in a shorter queue); then playback stops paused on the first of them with a line in the transport bar ("Couldn't play these songs. The server may be unreachable."). A stream that ends more than 5 s before the song's length is a lost connection: playback stops paused where it was cut ("Lost the connection to the server. Press play to try again.") and Play resumes there. A song of unknown length is reported with `duration: null`. With repeat one, each play of the song is scrobbled.
- **The app** (Wails v3 from GoobKit's template, Svelte 5, GoobKit components): the window described below, and on macOS a menu bar panel with the current song and controls. Cover art comes to the page through the app's own `/cover/<id>` route, so no URL with the login reaches the web view.
- **Tools** (development): `tools/mockserver` (a fake OpenSubsonic library, below), `tools/consumer` (a test consumer, signed like GoobBar), `tools/signin` (stores the mock's login in the keychain as the signed app would, for runs without clicking).
- **`internal/mocksubsonic`**: the mock server used by the tests and for running the app: 6 artists, 16 albums, 279 generated songs (FLAC, MP3, WAV), word-synced English and Japanese lyrics, line-synced, unsynced and none, a 350-byte title, a 240-track "Gapless Suite" (one continuous signal cut in 2-second tracks), playlists (10, 243, 0 and 1,395 songs; playlists can be created and added to), top songs, similar artists, random songs, starred items. Login `test` / `test-password`.

## The window

![Home](docs/screenshots/home-dark.png)

Layout rules (also in `CLAUDE.md`): the **sidebar is the library only**; **playing lives in the transport bar**; the queue and lyrics open in a **right panel**; **Now Playing is a full view** over the content; Settings is its own view; colours come only from tokens (the suite theme), icons are one colour.

- **Sidebar**: Home; Library (Albums, Artists, Songs, Playlists, Liked); then the user's own playlists by name with small covers (the one playing is marked). Playlists the server lists for other users (their `owner` differs from the signed-in user, compared without regard to case) are left out of the sidebar, Playlists and Home unless Settings > General > *Show playlists shared by others* is on (off at first); Add to playlist always offers only the user's own. In narrow windows (under about 700 px) it shrinks to icons with tooltips.
- **Top bar**: Back and Forward through a real history (also Cmd+[ / Cmd+] and the mouse's back/forward buttons; each page keeps its scroll position), a search field that is always there (Cmd+F or Cmd+K; typing opens the results page, Esc clears), and the Settings button.
- **Home**: sections in the user's order, each on or off: Playlists (quick tiles), Liked (a "Liked songs" tile and liked albums), Recently added, and, off at first, Recently played, Most played and Random picks (with a reshuffle button). Shelves scroll sideways and have "Show all". Skeletons while loading; empty sections are left out; an empty library gets a short explanation. **Edit Home** (on Home, or Settings > Home) switches and reorders sections (drag, or Alt+Up/Down).
- **Library views**: Albums (sort), Artists, Songs (every song, loaded page by page as you scroll), Playlists (grid, New playlist), Liked.
- **Search results**: songs (with more on request), albums, artists and playlists for the query.
- **Album and playlist pages**: a header with the large cover, title, artist, year, count and length, Play, Shuffle and a "more" menu (Play next, Add to queue, Add to playlist, Go to artist), tinted from the cover. **Artist pages**: top songs (when the server has them), albums, similar artists (when the server has them).
- **Song rows** (virtualised, so a playlist of thousands scrolls smoothly): the playing song marked, a play button on hover, like, length, and a menu (right-click, the ⋯ button or Shift+F10): Play next, Add to queue, Go to album, Go to artist, Add to playlist (or a new one). Keyboard: arrows, Enter plays.
- **Transport bar**: cover (opens Now Playing), title and artist (links), like; shuffle, previous, play/pause, next, repeat and the seek bar; lyrics, queue and volume. A playback problem shows in place of the seek bar, on up to two lines.
- **Right panel**: Queue (Now playing, Next up, History; drag or Alt+Up/Down to reorder, Delete to remove, Clear with Undo) or Lyrics, as tabs. Opened from the transport bar and remembered; in narrow windows it floats over the content.
- **Now Playing**: large artwork, the song, and the lyrics (synced lines, word lighting when the server has word timings, click a line to seek) over a soft backdrop from the cover's colour. Esc or the chevron closes it; the transport bar and a docked queue stay.
- **Settings** (Cmd+,): Server, Playback (gapless, report plays, *Remember the queue*, lyrics options), Home, Appearance, Shown in, General (menu bar icon, open at login), and the keyboard shortcuts.
- **Appearance**: GoobKit's shared Appearance pane (light or dark and where the colour comes from, by default the desktop picture; it changes every Goob app), then GoobMusic's own **Colours from artwork**: *Headers and Now Playing* (default), *Whole app follows the song* (GoobMusic's colour follows the cover while a song is loaded, through the suite theme's local seed; other Goob apps keep the shared colour and nothing is written to the shared file), or *Off*.
- **Keyboard shortcuts** (also listed in a sheet, Cmd+/): Space play/pause (when not typing), Cmd+Left / Cmd+Right previous / next, Cmd+L lyrics panel, Cmd+U queue panel, Cmd+F or Cmd+K search, Cmd+[ / Cmd+] back / forward, Cmd+, settings, Esc closes Now Playing, Settings or a menu.
- **Remembered**: the window's size, the right panel, and the last page (reopened at start).
- **The queue across restarts** (Settings > Playback > *Remember the queue*, on at first): the queue is written to `queue.json` in the app's settings folder (next to `settings.json`, owner-only, atomic write) a couple of seconds after each change (and every 15 s while playing, and on quit). It holds the songs in order with their details, the song playing, the position, shuffle with the shuffled order (not reshuffled), repeat and the album/playlist/artist the queue was started from. At launch the queue is restored **paused** at that position: nothing is loaded into mpv until Play, so there is no sound, no play reported and no error when the server is unreachable. In the background each song's details are refreshed from the server (by album, else by song); a song the server answers "not found" for is dropped, a server that can't be reached drops nothing. A missing, broken or newer-version file means an empty queue. Signing out, signing in to another server or user, or switching the setting off removes the file. The file holds song titles: it stays with the user's settings, never in the repo or the logs.
- **Playing from**: Go keeps which album, playlist or artist the queue was started from (`origin`, in the queue the window reads) and shows the mark in the sidebar and on tiles while the song playing is one of that list's songs. It survives restarts, is cleared when the song leaves the list, and is cleared when the queue is replaced by something with no known origin (a hand-over through `playItems`, a plain play of songs, Clear). Undo after Clear puts back the order, shuffle with its shuffled order, the song, the position and the origin.

| | |
| --- | --- |
| ![Now Playing](docs/screenshots/now-playing-dark.png) | ![Now Playing with the queue](docs/screenshots/now-playing-queue-dark.png) |
| ![Appearance, light](docs/screenshots/settings-appearance-light.png) | ![Narrow window, light](docs/screenshots/narrow-light-playlist.png) |

## Build and run

Needs Go 1.26+, Node/npm, the Wails CLI v3.1.0 (`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`), libmpv, and GoobKit checked out next to this folder (`../GoobKit`: the UI package and `go/mediasource`).

- Tests: `go test -tags goobdev ./...` (about 2 minutes; mpv's null audio output, never sound). The `goobdev` tag lets an unsigned test binary serve as a source and accept unsigned consumers; without it the core tests can't serve. The keychain test writes to the real keychain and runs only with `GOOBMUSIC_TEST_KEYCHAIN=1`.
- Development build: `wails3 build`, then `GOOBMUSIC_AO=null GOOBMUSIC_KEYCHAIN=memory bin/goobmusic`. To run a development copy beside an installed one, add `GOOBMUSIC_INSTANCE=<name>` (letters and digits): its own single-instance key and settings folder (`GoobMusic <name>`), the name in the window title, and never a media source. `GOOB_CONFIG_DIR=<folder>` points the suite theme at a scratch folder, so trying Appearance doesn't change the other Goob apps. `GOOBMUSIC_AO` picks mpv's audio output (`null`: silent); `GOOBMUSIC_KEYCHAIN=memory` keeps the login only while the app runs (an unsigned build changes identity every build, and the system would ask each time whether it may read the saved login). An unsigned build can't be a media source; Shown in says so.
- Mock server: `go run ./tools/mockserver -addr 127.0.0.1:4533 -data <scratch folder>`; sign in to `http://127.0.0.1:4533` as `test` / `test-password`.
- **Signed macOS build** (needed to be a media source): `wails3 package`, then `GOOBMUSIC_SIGN_ID="<Goob team signing identity>" scripts/sign-macos.sh`. The script copies libmpv and its ~49 Homebrew libraries into `Contents/Frameworks` (`scripts/bundle_libmpv.py`; about 66 MB), signs them and the app with the identity, hardened runtime, identifier `dev.goob.music` and the entitlement `com.apple.security.application-groups = [<TeamID>.dev.goob]`. The Team ID is read from the identity at signing time and written only to a temporary folder. Signing uses `--timestamp=none`, which makes this a development signature (fine on this Mac, not for distribution). `scripts/sign-macos.sh --tool <binary> <identifier>` signs a development tool the same way (`tools/consumer` as `dev.goob.bar`, `tools/signin` as `dev.goob.music`).
- Linux packages (nfpm) depend on libmpv (`libmpv2`, `mpv-libs`, `mpv`).
- **Licences**: the signed macOS app carries Homebrew's libmpv and ffmpeg libraries, which are GPL builds. A build given to anyone else must therefore either be released as open source under the GPL (its complete source available to whoever receives it, with the licence texts; giving it away free of charge is not what matters, source availability is), or bundle LGPL builds of libmpv and ffmpeg instead. Nothing here is distributed today.

## What was checked (macOS 27.2.1, Apple M2, mock server only)

- **Tests**, all passing (also with `-race`): queue (snapshots and restoring a broken one), the kept queue (restart with shuffle, repeat, position and origin; refresh and dropping a song the server lacks; missing, broken, newer and other-account files; the debounced save; sign-out, another server and the switch; file mode 0600), Undo after Clear (shuffle, shuffled order, song, origin), the origin (kept, left, hand-over, plain play), own versus shared playlists (owner compared without regard to case), queue, keychain (a test account, removed; opt-in), the mock server, the player (null output: start, clock, gapless advance, seek, pause, end, the clock at rate 1.5, entries forgotten), and the core end to end through a real consumer connection: transport commands, all lyric kinds, the queue window and paging, `playQueueItem` (including `stale`), `playItems` (ids, ISRC, title with a bracket, missing start item, nothing found), artwork, scrobbling (also with repeat one), the end of the queue, gapless turned off (and turned off mid-song), unplayable songs (the mock's server down for 5 s: 11 song changes over 2 tracks, then stopped paused on the first with the problem shown; Play plays once it's back), a connection lost mid-stream (cut at 1.85 s, stopped paused at 2.00 s, resumed there), late hand-over finds placed by their neighbours and dropped after the queue was replaced, a song of unknown length, extensions asked again after a network failure, the cover cache's size when an entry is replaced and one fetch for concurrent requests.
- **Hand-over timing** (`playItems`, playing, with a title search slowed to 300 ms in the test): the reply came after 340 ms and the new player was **39–41 ms behind** the old one (the time to open the stream; no seek compensation). Against the signed app with `tools/consumer`, measured from before the consumer started: about **50 ms** behind once warm, 365 ms on the first request after start (the first stream and connection).
- **Gapless**: mpv's output recorded with `ao=pcm` and compared frame by frame with the source signal. WAV files: 132,300 frames in, 132,300 out, 0 discontinuities. **FLAC streamed from the mock over HTTP**, 5 tracks: 441,000 frames in, 441,000 out, no leading silence, **0 frames differing** (bit-exact).
- **Position clock**: the position a consumer computes from the state (`position` + elapsed × rate) against mpv's own, over 9 s: worst **12–16 ms**; at rate 1.5, worst **6.9 ms**. `outputLatency` is sent as 0 because mpv's `time-pos` already subtracts the audio still in the output; that holds for built-in output and is unverified on Bluetooth or AirPlay, where the device's own delay may not be counted. GoobBar's progress line against that same clock: within **±17 ms** over 8 samples (limited by the bar's 3-decimal fraction, 24 ms on a 24 s song, and the time a dump takes).
- **As a source, for real**: the signed app (`dev.goob.music`) with GoobBar's host built from `../GoobBar` (copy, signed) in preview mode: GoobMusic listed and connected under its sources; song title card, artwork, lyric line with **word lighting** shown; play/pause, next, previous (restart after 3 s, then the song before) and seek from the bar's controls reached GoobMusic. With `tools/consumer` signed as `dev.goob.bar` (alongside GoobBar's own connection): `getQueue`, `playQueueItem`, `stale`, `playItems` (by id; by title with a missing item), `getArtwork`, `setVolume`. An unsigned program was refused, and so was a signed consumer claiming another id in `hello`. Shown in listed GoobBar while it was connected. Re-checked after the trust changes (check by own identity, `consumer.id` verified): GoobBar connected and welcomed, the signed consumer's `playItems`/`getState` worked.
- **CPU and memory** (the signed app, window hidden, null output; the web view's own processes not counted): playing **0.8 %** CPU, paused **0.1 %**; footprint **60 MB**.
- **The window** (a development instance against the mock, driven with real key presses and clicks, looked at in screenshots): Home, its editing (Alt+Down moved a section), every library view, search, album, playlist and artist pages, Add to playlist (the mock confirmed the song), the context menu from the keyboard, the queue panel's keyboard paths (move, remove, focus kept), Clear and Undo, an error toast caused for real (server stopped, then Like), the problem line, Now Playing with synced and word-lit lyrics, the queue beside Now Playing, Settings with the Appearance pane, the whole-app artwork colour (the accent and backgrounds followed a purple cover; the shared theme file kept the wallpaper's colour), restoring the last page; light and dark, about 600 px and wide windows, long and Japanese titles, songs without artwork, an empty playlist, and several accents.
- **A 1,395-song playlist** scrolled top to bottom at about 9,000 px/s: 481 frames, median 17.0 ms, 95th percentile 18.0 ms, worst 47 ms; about 25 rows in the page at any time.
- **CPU with Now Playing open** (mock, null output; web content process / app): paused **0.0–0.1 % / 0.3–1.1 %**; playing with word-lit lyrics **9.3 % / 3.2 %** (word lighting is drawn at 30 frames a second); playing with Now Playing closed **0.9 % / 1.2 %**. The backdrop is two still colour layers cross-faded once per song.
- **Windows and Linux: not run.** The pure-Go parts build for both; the cgo player and core compile for both with `zig cc` and libmpv's headers (not linked). The keychain there is `go-keyring`, unrun; the Wails app itself was not built for either.

## Quirks

- Homebrew's `mpv.pc` requires keg-only `libarchive`, so on macOS the cgo flags point at `/opt/homebrew` (and `/usr/local`) directly instead of using pkg-config.
- Under the hardened runtime, a library from another team is refused (hence the bundling), and LuaJIT's JIT gets the process killed (hence mpv's scripts are off).
- The keychain item is readable without a prompt only by programs signed like the one that saved it (same identifier and certificate). `tools/signin` is signed as `dev.goob.music` for that reason.
- Linking prints a warning that libmpv was built for a newer macOS than the target (11.0); harmless.
- Shuffle with "Play" keeps the chosen song first and shuffles the rest.
- At the end of the queue (repeat off) playback goes back to the first item, paused.
- "Songs" asks for every song with an empty `search3` query, which Navidrome and the OpenSubsonic servers answer; a server that doesn't returns nothing there.
- The playing album or playlist is known only for playback started in this window (kept across restarts, but not known for a hand-over from the phone: no mark then).
- A playlist the server gives no `owner` for counts as the user's.
- After a restart "Next" on the restored (not loaded) queue plays the next song rather than staying paused.
- A queue file from a newer version of the app is ignored and left alone until the queue is next saved, when it is overwritten.
- A queue kept for one server and user is not restored under another (the file is removed).
- Albums with several discs show no disc headings (the song list has fixed-height rows).
- If fetching lyrics failed while the server was unreachable, the lyrics stay "Looking for lyrics…" for that song.
- A server given as `http://` is marked in Server settings and sign-in: the login token travels unencrypted.
- "Lost connection" is decided by a stream ending more than 5 s before the song's stated length; a server that states lengths wrongly would trip it.

## Not done or not tested

- Real audio output (only `null` and `pcm` were used), AirPlay or output device choice, media keys, ReplayGain, crossfade, downloads/offline, podcasts.
- A real Subsonic or Navidrome server, servers without token auth (LDAP-backed logins need the password itself), slow or failing networks beyond the mock's errors.
- The menu bar panel with the new window (not opened); mouse-only paths in the window (hover play buttons, right-click, shelf arrows, dragging in Edit Home and the queue: only their keyboard equivalents were driven); the mouse's back/forward buttons; restoring the last page when starting signed in (the development keychain always starts signed out); the album sort, volume slider and mute.
- The Home pieces not looked at: the empty-library state, Random picks' reshuffle, Recently played and Most played, New playlist from the Playlists view, the Songs view's next page, search's further songs, Liked's unlike with Undo, the artist page's Play across all albums, artwork colours set to Off.
- In WebKit on macOS, Tab skips buttons unless the system's keyboard navigation is on, so album and playlist tiles can't be reached with Tab alone; song rows, the queue and Edit Home handle the keyboard themselves.
- Liking albums and artists (only songs).
- MP3 gapless (encoder delay) was not measured.
- A Developer ID (release) build and notarisation.

## Open questions

- **Where lyrics live** beyond the server's: LyricsBar's `lyricsd.py` finds lyrics elsewhere. GoobMusic only uses what the server has.
- **The user's data**: LyricsBar's downloads and settings under `the legacy LyricsBar data folder/`. Migrate, read in place, or start fresh?
- **Which features** next: downloads for offline come next (song rows have a trailing status slot and page headers an actions row with room for it, and the library views can take a "Downloaded" filter), then crossfade, ReplayGain, playlist editing beyond adding songs, media keys, casting.
- Hand-over matching by title strips bracketed parts, so "Song (Live)" can match the studio "Song" when nothing better exists. Keep or tighten?

## Android: assessed, parked

The user asked how realistic an Android GoobMusic would be, for better integration than Symfonium allows.

- **Realistic:** a basic Subsonic player (browse, play, queue, downloads, lyrics). Android's Media3 library provides playback, the queue, the media session, the notification and offline caching.
- **What it would buy:** exact hand-over. Both ends would share song ids and real queues, so nothing is matched by name, nothing is left out, and position and queue could stay in step continuously.
- **The cost:** matching what Symfonium already does well (gapless, Android Auto, casting, transcoding, years of polish) is months of work, and the UI can't be shared with the desktop app.
- **Recommendation:** keep Symfonium for now. Revisit now that GoobMusic exists on the desktop; its server client and queue logic would carry over in design if not in code.
