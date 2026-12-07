// Scrobbling to ListenBrainz and Last.fm (Settings > Playback): who each service is connected as, and how many
// listens wait to be sent. Go keeps the logins (scrobbling.go); this side only ever sees names and counts.
import { Events } from '@wailsio/runtime'
import { Scrobbling } from '../../bindings/goobmusic/index.js'

const empty = { on: false, connected: false, user: '', server: '', reconnect: false, waiting: 0 }
export const scrobble = $state({ listenBrainz: { ...empty }, lastfm: { ...empty } })

async function refresh() {
  try {
    Object.assign(scrobble, await Scrobbling.Status())
  } catch {}
}

let started = false
export function watchScrobble() {
  if (started) return
  started = true
  Events.On('scrobble:changed', refresh)
  refresh()
}
