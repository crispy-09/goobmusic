// Downloads for offline listening, as the page sees them: which songs are kept (for the rows' status slot), what
// is downloading (for the top bar and the Downloads view), and whether the server can be reached. Go announces
// changes with "music:changed": "offline" (the kept songs changed), "downloads" (progress) and "connection".
import { Events } from '@wailsio/runtime'
import { toast } from '@goobkit/ui'
import { Music } from '../../bindings/goobmusic/index.js'
import { settings } from './settings.svelte.js'
import { forget, playlistsChanged } from './library.svelte.js'
import { errorText } from './util.js'

export const dl = $state({
  // song id → 'done' | 'active' | 'waiting' | 'failed'
  states: {},
  status: { folder: '', used: 0, limit: 0, free: -1, songs: 0, waiting: 0, failed: 0, paused: false, problem: '', moving: false, scrobbles: 0, active: [], collections: [] },
  // collection key ("album:<id>", "playlist:<id>", "liked:", "song:<id>") → its status
  kept: {},
  online: true,
  offlineSince: 0,
})

/** The feature's switch (Settings > Downloads). */
export const downloadsOn = () => settings.downloads !== false

const seq = {}
async function refresh(what, get, apply) {
  const n = (seq[what] = (seq[what] ?? 0) + 1)
  try {
    const v = await get()
    if (seq[what] === n) apply(v)
  } catch {
    // the next event brings it back
  }
}

function applyStatus(v) {
  v.active ??= []
  v.collections ??= []
  dl.status = v
  const kept = {}
  for (const c of v.collections) kept[c.key] = c
  dl.kept = kept
}

const parts = {
  offline: () => {
    refresh('states', Music.DownloadStates, (v) => (dl.states = v ?? {}))
    refresh('status', Music.DownloadStatus, applyStatus)
  },
  downloads: () => refresh('status', Music.DownloadStatus, applyStatus),
  connection: () =>
    refresh('connection', Music.Connection, (v) => {
      const was = dl.online
      dl.online = !!v?.online
      dl.offlineSince = v?.since ?? 0
      // the library answers came from the server or from the downloads: ask again
      if (was !== dl.online) {
        forget('')
        playlistsChanged()
      }
    }),
}

let started = false
export function startDownloads() {
  if (started) return
  started = true
  Events.On('music:changed', (e) => {
    const what = Array.isArray(e.data) ? e.data[0] : e.data
    parts[what]?.()
  })
  Object.values(parts).forEach((f) => f())
}

// The switch can change while the window is open.
$effect.root(() => {
  $effect(() => {
    settings.downloads
    if (started) parts.offline()
  })
})

/** A song's download state, or '' when it isn't kept. */
export const songState = (song) => (downloadsOn() && song ? dl.states[song.id] ?? '' : '')

/** How a collection is kept (its status), or null. kind: album | playlist | liked | song. */
export const keptAs = (kind, id = '') => (downloadsOn() ? dl.kept[`${kind}:${id}`] ?? null : null)

/** Whether the views should show only downloaded music: the server can't be reached. */
export const offlineNow = () => !dl.online

async function run(fn, fallback) {
  try {
    await fn()
    return true
  } catch (e) {
    toast(errorText(e, fallback), { tone: 'error' })
    return false
  }
}

const names = { album: 'the album', playlist: 'the playlist', liked: 'your liked songs', song: 'the song' }

export const downloads = {
  add: (kind, id = '') => run(() => Music.Download(kind, id), `Couldn't download ${names[kind] ?? 'that'}.`),
  addSongs: (songs) =>
    run(async () => {
      await Music.DownloadSongs(songs.map((s) => s.id))
      toast(songs.length === 1 ? 'Downloading the song' : `Downloading ${songs.length} songs`, { tone: 'success' })
    }, "Couldn't download that."),
  remove: (kind, id = '') => Music.RemoveDownload(kind, id),
  // removes the songs' own downloads; one that a downloaded album, playlist or Liked holds stays (and the toast says so)
  removeSongs: async (songs) => {
    const stayed = await Music.RemoveSongDownloads(songs.map((s) => s.id))
    if (stayed)
      toast(
        songs.length === 1
          ? 'The song stays downloaded: an album, playlist or Liked you downloaded holds it.'
          : `${stayed} of the songs stay downloaded: an album, playlist or Liked you downloaded holds them.`,
      )
  },
  setKeep: (kind, id, on) => Music.SetKeepDownloaded(kind, id, on),
  pause: (key, on) => Music.PauseDownloads(key, on),
  retry: (key = '') => Music.RetryDownloads(key),
  resolve: (key, remove) => Music.ResolveDownloadRemoval(key, remove),
  removeAll: () => Music.RemoveAllDownloads(),
  check: () => Music.CheckDownloads(),
  stopCheck: () => Music.StopCheckingDownloads(),
  chooseFolder: () =>
    run(async () => {
      const chosen = await Music.ChooseDownloadFolder()
      // a folder holding other files gets a folder of GoobMusic's own inside it (offline.PrepareFolder)
      if (chosen && /[\\/]GoobMusic Downloads$/.test(chosen))
        toast('That folder holds other files, so the downloads go into a "GoobMusic Downloads" folder inside it.')
    }, "Couldn't use that folder."),
  checkServer: () => Music.CheckServer(),
}

/** "1.2 GB", "340 MB", "86 KB". */
export function bytes(n) {
  if (!(n > 0)) return '0 MB'
  const gb = n / 2 ** 30
  if (gb >= 1) return `${gb >= 100 ? Math.round(gb) : gb.toFixed(1)} GB`
  const mb = n / 2 ** 20
  if (mb < 1) return `${Math.max(1, Math.round(n / 1024))} KB`
  return `${mb >= 10 ? Math.round(mb) : mb.toFixed(1)} MB`
}

/** The overall progress of what is downloading now: { done, total } in songs (waiting ones included). */
export function progress() {
  const s = dl.status
  const total = s.songs + s.waiting
  return { done: s.songs, total, active: s.active.length }
}

/** Why nothing downloads, as a sentence (or ''). */
export function problemText(p = dl.status.problem) {
  return (
    {
      offline: 'Waiting for the server.',
      limit: 'The size limit for downloads is reached. Raise it in Settings > Downloads, or remove some downloads.',
      disk: 'The disk is nearly full, so downloads have stopped.',
      folder: "The downloads folder can't be used. Choose another in Settings > Downloads.",
      unavailable: "The downloads folder isn't there. If it is on a disk, plug the disk in; the downloads come back by themselves.",
      newer: 'These downloads were made by a newer GoobMusic, so they are left as they are. Update GoobMusic to use them.',
      move: "The downloads couldn't be moved to the new folder; they stay where they were.",
    }[p] ?? ''
  )
}
