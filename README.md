# GoobMusic

A music library and player for a Subsonic/Navidrome server, on macOS, Windows and Linux. It appears on the Touch Bar and the phone by being a **media source** for GoobBar and GoobLink. It is its own player: **no Spotify**, and no following of other apps' playback.

**Status: not started.** Today this is the window half of LyricsBar.

## What exists

In `the legacy LyricsBar checkout/Sources` (documented in that repo's `AGENTS.md`):

- `Library.swift` (about 1,200 lines): the library window: playlists, albums, artists, liked songs, search.
- `Subsonic.swift`: the server API. `Offline.swift`: downloads and the on-disk copy of library lists (about 900 songs downloaded on the user's Mac, in `the legacy LyricsBar data folder/songs`).
- The built-in player (`StreamPlayer` in `main.swift`): two players for crossfade, queue, shuffle, speed, AirPlay (`AirPlay.swift`), scrobbling (`Scrobble.swift`), Discord presence (`Discord.swift`).
- `SpotifyQueue.swift` and `scripts/library.py`: Spotify login, Connect transfer, starting a queue on another device. **Not carried over**: GoobMusic has no Spotify. (LyricsBar needed it, and a set of compatibility settings, because it was a display for other players.)
- `scripts/lyricsd.py`: finds lyrics (with word timings) and follows whichever player is running. GoobMusic needs the lyric finding and its own player's clock, not the following of other apps.
- `PhoneHandoff.swift`: hand-over with the phone through GoobLink (queue both ways, offline lookup, the player reporting itself).

## What GoobMusic becomes

- **The app:** library, queue, player and downloads on the shared UI (GoobKit), the same on all three systems.
- **A core without UI:** server client, download manager, queue and playback, usable by the app and by the lyrics plugin.
- **A media source** (see the root README): GoobMusic tells the ecosystem what it is playing, its position, queue and lyrics, and takes commands. GoobBar's media plugin shows it on the Touch Bar and GoobLink shows it on the phone and hands music over, with no bar code in GoobMusic itself.
- **GoobLink hand-over** kept: continuing music on the phone and back, the queue snapshot for when one device is left behind.

## What "fleshed out" could mean (for the user to pick from)

- A proper now-playing view: big artwork, lyrics alongside, queue editing by drag.
- Search across everything, with results as you type.
- Playlists: create, edit, reorder, smart playlists.
- Album and artist pages with more than a track list.
- Downloads: per playlist, automatic for liked songs, storage limits (partly exists).
- Gapless playback, crossfade, equaliser, ReplayGain.
- Podcasts and radio (LyricsBar has some podcast handling).
- A mini player, and media keys on every system.
- Casting: AirPlay exists on the Mac; Chromecast or DLNA elsewhere.
- Stats and scrobbling (exists), a listening history.

## First milestone

1. Decide the playback engine (open question below), since it shapes the core.
2. The core: connect to the server, list the library, play a song, a queue.
3. The app on macOS with GoobKit: library, now playing, queue. Compare side by side with LyricsBar's window.
4. Windows and Linux builds of the same.
5. Then the features chosen from the list above, one at a time.

## Android: assessed, parked

The user asked how realistic an Android GoobMusic would be, for better integration than Symfonium allows.

- **Realistic:** a basic Subsonic player (browse, play, queue, downloads, lyrics). Android's Media3 library provides playback, the queue, the media session, the notification and offline caching.
- **What it would buy:** exact hand-over. Both ends would share song ids and real queues, so nothing is matched by name, nothing is left out, and position and queue could stay in step continuously.
- **The cost:** matching what Symfonium already does well (gapless, Android Auto, casting, transcoding, years of polish) is months of work, and the UI can't be shared with the desktop app.
- **Recommendation:** keep Symfonium for now. Revisit once GoobMusic exists on the desktop; the server client and queue logic written then would carry over in design if not in code.

## Open questions

- **Playback engine off the Mac:** the web view's audio element (simple, limited formats and no gapless), libmpv or GStreamer driven from Go (every format, gapless, more to package), or keep AVFoundation on the Mac and something else elsewhere (two engines to maintain)?
- **Where lyrics live:** `lyricsd.py` is Python today. Rewrite in Go inside the core, or keep it as a helper?
- **The user's data:** downloads and settings are under `the legacy LyricsBar data folder/`. Migrate, or read in place?
- **Which features** from the list above, and in what order.
