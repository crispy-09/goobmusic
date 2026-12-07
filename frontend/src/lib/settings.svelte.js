// The app's settings as one reactive object, shared by the main window and the panel. Values live in Go
// (settings.go: a JSON file in the user's config folder); every change is broadcast, so both windows stay in step.
// Defaults live here: a key only reaches the file once the user changes it.
import { Events } from '@wailsio/runtime'
import { Settings } from '../../bindings/goobmusic/index.js'

export const defaults = {
  tray: true, // show the menu bar / tray icon
  dock: true, // macOS: the Dock icon; off = menu bar only, in the Dock while the window is open
  volume: 0.8, // 0..1; the player follows it (main.go reads the same default)
  gapless: true, // start the next song with no gap
  scrobble: true, // report plays to the server
  scrobbleListenBrainz: false, // send plays to ListenBrainz directly (its login: Scrobbling, scrobbling.go)
  scrobbleLastfm: false, // send plays to Last.fm directly
  shareLevels: true, // send sound levels to visualisers (GoobBar and others) while one listens
  shareNowPlaying: true, // serve as a media source for GoobBar and GoobLink
  phoneButtons: true, // hand-over buttons (top bar and tray menu) while GoobLink offers a linked phone
  mpris: true, // the player shown to the system: MPRIS on Linux, Now Playing (Control Center, media keys) on macOS
  rememberQueue: true, // keep the queue, the song and its position across restarts
  sharedPlaylists: false, // also list playlists other users made public
  lyrics: true, // show lyrics in Now Playing
  lyricsFollow: true, // keep the line being sung in view
  lyricsWords: true, // fill in each word as it is sung (when the lyrics have word timings)
  // downloads for offline listening (Settings > Downloads; Go reads the same keys and defaults, downloads.go)
  downloads: true, // the feature's switch
  downloadFolder: '', // '' the hidden default (~/.goobmusic)
  downloadFormat: 'original', // 'original' | 'mp3' | 'opus' | 'aac'
  downloadBitrate: 192, // kbps, for a format other than the original
  downloadLimit: 0, // GB the downloads may take; 0 no limit
  downloadKeep: true, // new downloads follow the server's changes ("keep downloaded")
  downloadPaused: false, // all downloads paused
  // the window
  panel: '', // the right panel beside the content: '' (closed) | 'queue' | 'lyrics'
  lastRoute: null, // the page shown when the window was last used (see lib/nav.svelte.js), reopened at start
  artworkColors: 'headers', // 'headers': Now Playing and page headers take colour from the artwork; 'app': the whole app's accent follows the song; 'off'
  // Home: its sections in order, each on or off (Edit Home, or Settings > Home)
  home: [
    { id: 'picks', on: true }, // quick picks: random songs in three columns
    { id: 'playlists', on: true }, // quick tiles for the user's playlists
    { id: 'liked', on: true }, // liked songs and albums
    { id: 'newest', on: true }, // recently added albums
    { id: 'recent', on: false }, // recently played albums
    { id: 'frequent', on: false }, // most played albums
    { id: 'random', on: false }, // random picks, with a reshuffle button
  ],
}

export const settings = $state({ ...defaults })

// Names this window in the changes it sends, so it can ignore their echo.
const me = crypto.randomUUID()

// The listener comes first, so changes made elsewhere still arrive when reading the stored values fails (the
// window then starts with the defaults).
export async function loadSettings() {
  Events.On('settings:changed', (e) => {
    const { key, value, from } = e.data ?? {}
    if (from !== me && key in defaults) settings[key] = value
  })
  Object.assign(settings, defaults, await Settings.All())
}

// Changes go to Go one after another: each binding call runs on its own goroutine there, so two quick changes
// sent together could be stored in the wrong order.
let queue = Promise.resolve()
export function setSetting(key, value) {
  settings[key] = value
  const done = queue.then(() => Settings.Set(key, value, me))
  queue = done.catch(() => {})
  return done
}

export const launchAtLogin = {
  get: () => Settings.LaunchAtLogin(),
  set: (on) => Settings.SetLaunchAtLogin(on),
}
