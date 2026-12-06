// The player as the page sees it: the account, what is playing, the queue, the lyrics and who is showing it.
// Go announces every change with "music:changed" (data: what changed); the page then asks for that part again.
// The position is never polled: Go sends `position` at `positionAt` (Unix ms) and the page runs the clock itself.
import { Events } from '@wailsio/runtime'
import { toast } from '@goobkit/ui'
import { Music } from '../../bindings/goobmusic/index.js'
import { forgetLibrary } from './library.svelte.js'
import { errorText } from './util.js'

export const music = $state({
  ready: false,
  account: { signedIn: false, server: '', user: '', insecure: false },
  np: { playback: 'stopped', song: null, uid: 0, index: -1, position: 0, positionAt: 0, duration: 0, rate: 1, shuffle: false, repeat: 'off', canNext: false, canPrevious: false, problem: '' },
  queue: { revision: 0, index: -1, items: [], shuffle: false, repeat: 'off' },
  lyrics: { uid: 0, loading: false, lyrics: null },
  source: { serving: false, problem: '', consumers: [] },
})

// The clock: the current position in seconds, updated every frame while playing.
export const clock = $state({ pos: 0 })

function positionNow() {
  const np = music.np
  if (!np?.song) return 0
  let p = np.position || 0
  if (np.playback === 'playing') p += ((Date.now() - (np.positionAt || Date.now())) / 1000) * (np.rate || 1)
  if (np.duration > 0) p = Math.min(p, np.duration)
  return Math.max(0, p)
}

// The loop runs only while playing and while the page can be seen: a hidden window or panel doesn't draw, so its
// clock is brought up to date when it is shown again.
let frame = 0
function tick() {
  clock.pos = positionNow()
  frame = music.np.playback === 'playing' && !document.hidden ? requestAnimationFrame(tick) : 0
}
function kick() {
  cancelAnimationFrame(frame)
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
  playSongs: (songs, start = 0) => Music.PlaySongs(songs, start),
  async playAll(songs, shuffle) {
    if (!songs.length) return
    if (music.np.shuffle !== shuffle) await Music.SetShuffle(shuffle)
    return Music.PlaySongs(songs, shuffle ? Math.floor(Math.random() * songs.length) : 0)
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
