// The player as the page sees it: the account, what is playing, the queue, the lyrics and who is showing it.
// Go announces every change with "music:changed" (data: what changed); the page then asks for that part again.
// The position is never polled: Go sends `position` at `positionAt` (Unix ms) and the page runs the clock itself.
import { untrack } from 'svelte'
import { Events } from '@wailsio/runtime'
import { toast } from '@goobkit/ui'
import { Music } from '../../bindings/goobmusic/index.js'
import { forgetLibrary } from './library.svelte.js'
import { errorText } from './util.js'
import { nav } from './nav.svelte.js'
import { settings, setSetting } from './settings.svelte.js'

export const music = $state({
  ready: false,
  account: { signedIn: false, server: '', user: '', insecure: false },
  np: { playback: 'stopped', song: null, uid: 0, index: -1, position: 0, positionAt: 0, duration: 0, rate: 1, shuffle: false, repeat: 'off', canNext: false, canPrevious: false, problem: '' },
  queue: { revision: 0, index: -1, items: [], shuffle: false, repeat: 'off' },
  lyrics: { uid: 0, loading: false, lyrics: null },
  source: { serving: false, problem: '', consumers: [] },
  // The album, playlist or artist the queue was started from ({ view, id }), while the song playing is one of its
  // songs; null otherwise. Known only to this window, for this session (Go keeps no such thing).
  context: null,
})

// The clock: the current position in seconds, kept up to date while playing.
export const clock = $state({ pos: 0 })

function positionNow() {
  const np = music.np
  if (!np?.song) return 0
  let p = np.position || 0
  if (np.playback === 'playing') p += ((Date.now() - (np.positionAt || Date.now())) / 1000) * (np.rate || 1)
  if (np.duration > 0) p = Math.min(p, np.duration)
  return Math.max(0, p)
}

// The clock ticks only while playing and while the page can be seen (a hidden window doesn't draw; its clock is
// brought up to date when shown again). It ticks 4 times a second by default: enough for the seek bar and the
// times. What needs more asks for it with wantClock (synced lyrics: 10 a second; words being lit: 30; above 45 it
// follows the display's frames), so a window showing only the transport bar doesn't repaint 60 times a second.
const wants = new Map()
let wantSeq = 0
/** Ask for the clock to tick at least `hz` times a second while playing; returns the function that stops asking. */
export function wantClock(hz) {
  const id = ++wantSeq
  wants.set(id, hz)
  kick()
  return () => { wants.delete(id); kick() }
}

let frame = 0
let timer = 0
function tick() {
  frame = timer = 0
  clock.pos = positionNow()
  if (music.np.playback !== 'playing' || document.hidden) return
  let hz = 4
  for (const v of wants.values()) hz = Math.max(hz, v)
  if (hz > 45) frame = requestAnimationFrame(tick)
  else timer = setTimeout(tick, 1000 / hz)
}
function kick() {
  cancelAnimationFrame(frame)
  clearTimeout(timer)
  tick()
}
document.addEventListener('visibilitychange', kick)

// Each part is fetched again on its event; a newer answer wins over a slower older one.
const seq = {}
async function refresh(what, get, apply) {
  const n = (seq[what] = (seq[what] ?? 0) + 1)
  try {
    const v = await get()
    if (seq[what] === n) apply(v)
  } catch {
    // Go is the source of truth; the next event brings the state back.
  }
}

const parts = {
  state: () => refresh('state', Music.NowPlaying, (v) => { music.np = v; kick() }),
  queue: () => refresh('queue', Music.Queue, (v) => { v.items ??= []; music.queue = v }),
  lyrics: () => refresh('lyrics', Music.Lyrics, (v) => (music.lyrics = v)),
  consumers: () => refresh('consumers', Music.SourceStatus, (v) => { v.consumers ??= []; music.source = v }),
  account: () =>
    refresh('account', Music.Account, (v) => {
      const changed = v.signedIn !== music.account.signedIn || v.server !== music.account.server || v.user !== music.account.user
      music.account = v
      if (changed) forgetLibrary()
    }),
}

let started = false
export async function startMusic() {
  if (started) return
  started = true
  Events.On('music:changed', (e) => {
    const what = Array.isArray(e.data) ? e.data[0] : e.data
    parts[what]?.()
    if (what === 'account') { parts.state(); parts.queue(); parts.lyrics() }
  })
  await Promise.all(Object.values(parts).map((f) => f()))
  music.ready = true
}

// --- what the queue was started from ---

// The song ids of the list last started, to tell when the song playing no longer comes from it.
let contextIds = null

function routeContext() {
  const r = nav.route
  return ['album', 'playlist', 'artist'].includes(r?.view) && r.id ? { view: r.view, id: r.id } : null
}
function setContext(ctx, songs) {
  music.context = ctx ? { view: ctx.view, id: ctx.id } : null
  contextIds = ctx ? new Set(songs.map((s) => s.id)) : null
}
// Checked when the song changes only: a list just started is recorded before its first song arrives.
$effect.root(() => {
  $effect(() => {
    const id = music.np.song?.id
    untrack(() => { if (music.context && (!id || !contextIds?.has(id))) setContext(null) })
  })
})

/** Whether the queue was started from this album, playlist or artist and is still on one of its songs. */
export const isPlayingFrom = (view, id) => !!music.context && music.context.view === view && music.context.id === id

// --- the right panel beside the content (setting "panel") ---

export const setPanel = (which) => setSetting('panel', which || '')
export const togglePanel = (which) => setPanel(settings.panel === which ? '' : which)

// --- commands (thin wrappers, so the components don't each import the bindings) ---

export const player = {
  toggle: () => Music.TogglePlay(),
  play: () => Music.Play(),
  pause: () => Music.Pause(),
  next: () => Music.Next(),
  previous: () => Music.Previous(),
  seek(pos) {
    // Move the clock at once; Go's answer follows.
    music.np = { ...music.np, position: pos, positionAt: Date.now() }
    kick()
    return Music.Seek(pos)
  },
  setShuffle: (on) => Music.SetShuffle(on),
  cycleRepeat() {
    const next = { off: 'all', all: 'one', one: 'off' }[music.np.repeat] ?? 'all'
    return Music.SetRepeat(next)
  },
  // `ctx` ({ view, id }) names the album, playlist or artist played from; left out, the page shown is used.
  async playSongs(songs, start = 0, ctx = routeContext()) {
    await Music.PlaySongs(songs, start)
    setContext(ctx, songs)
  },
  async playAll(songs, shuffle, ctx = routeContext()) {
    if (!songs.length) return
    if (music.np.shuffle !== shuffle) await Music.SetShuffle(shuffle)
    await Music.PlaySongs(songs, shuffle ? Math.floor(Math.random() * songs.length) : 0)
    setContext(ctx, songs)
  },
  enqueue: (songs, next) => Music.Enqueue(songs, next),
  // Queue edits name the item by its uid (music.queue.items[].uid), not its row.
  jumpTo: (uid) => Music.JumpTo(uid),
  move: (uid, to) => Music.MoveItem(uid, to),
  remove: (uid) => Music.RemoveItem(uid),
  /** Empties the queue and returns what it held, for restore() (Undo). */
  clear: () => Music.ClearQueue(),
  restore: (saved) => Music.RestoreQueue(saved),
}

/** Runs a command; if it fails, says so in a toast (a short sentence, never the raw error). */
export async function attempt(fn, fallback = "Couldn't do that. Try again.") {
  try {
    await fn()
    return true
  } catch (e) {
    toast(errorText(e, fallback), { tone: 'error' })
    return false
  }
}

/** Adds songs to the queue (next, or at the end) and confirms it. */
export const enqueue = (songs, next) =>
  attempt(async () => {
    await Music.Enqueue(songs, next)
    toast(next ? 'Plays next' : 'Added to the queue', { tone: 'success' })
  }, "Couldn't add to the queue.")

export const isCurrent = (song) => !!song && music.np.song?.id === song.id
