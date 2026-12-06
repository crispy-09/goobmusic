// The app's settings as one reactive object, shared by the main window and the panel. Values live in Go
// (settings.go: a JSON file in the user's config folder); every change is broadcast, so both windows stay in step.
// Defaults live here: a key only reaches the file once the user changes it.
import { Events } from '@wailsio/runtime'
import { setTheme } from '@goobkit/ui'
import { Settings } from '../../bindings/goobmusic/index.js'

export const defaults = {
  theme: 'system', // system | light | dark
  tray: true, // show the menu bar / tray icon
  volume: 0.8, // 0..1; the player follows it (main.go reads the same default)
  gapless: true, // start the next song with no gap
  scrobble: true, // report plays to the server
  shareNowPlaying: true, // serve as a media source for GoobBar and GoobLink
  lyrics: true, // show lyrics in Now Playing
  lyricsFollow: true, // keep the line being sung in view
  lyricsWords: true, // fill in each word as it is sung (when the lyrics have word timings)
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

/** Keep the page's theme in step with the "theme" setting (in every window). */
export function followThemeSetting() {
  $effect.root(() => {
    $effect(() => setTheme(settings.theme))
  })
}
