// Library answers kept for the session (album lists can be long), and the likes changed here since they were
// fetched. Both are dropped when the account changes.
import { toast } from '@goobkit/ui'
import { Music } from '../../bindings/goobmusic/index.js'
import { errorText } from './util.js'
import { settings } from './settings.svelte.js'

const cache = new Map()

/** The answer for `key`, fetched once with `fn`. A failed fetch isn't kept, so the next visit tries again. */
export function cached(key, fn) {
  if (!cache.has(key)) {
    const p = fn()
    cache.set(key, p)
    p.catch(() => cache.delete(key))
  }
  return cache.get(key)
}

export function forget(prefix) {
  for (const k of [...cache.keys()]) if (k.startsWith(prefix)) cache.delete(k)
}

// playlistsRev: bumped whenever the user's playlists change here (created, songs added), so the sidebar and pages
// fetch again. albumSort: the Albums view's sort, kept for the session.
// downloaded: the views' "Downloaded" filter, kept for the session.
export const libraryState = $state({ playlistsRev: 0, albumSort: 'alphabeticalByName', downloaded: false })

export function playlistsChanged() {
  forget('playlist')
  libraryState.playlistsRev++
}

/** The user's own playlists, or with the setting "Show playlists shared by others" those too (kept until they change here). */
export const playlists = () => {
  const shared = !!settings.sharedPlaylists
  return cached(shared ? 'playlists:all' : 'playlists:own', () => Music.Playlists(shared).then((v) => v ?? []))
}

/** Always the user's own playlists (what songs can be added to), whatever the setting says. */
export const ownPlaylists = () => cached('playlists:own', () => Music.Playlists(false).then((v) => v ?? []))

/** An album's songs (albums don't change, so they are kept). */
export const albumSongs = (id) => cached('album:' + id, () => Music.Album(id)).then((v) => v?.songs ?? [])

/** Adds songs to a playlist, says so, and lets the playlist's pages fetch again. */
export async function addToPlaylist(pl, songs) {
  try {
    await Music.AddToPlaylist(pl.id, songs.map((s) => s.id))
    playlistsChanged()
    toast(`Added to ${pl.name || 'the playlist'}`, { tone: 'success' })
    return true
  } catch (e) {
    toast(errorText(e, "Couldn't add to that playlist."), { tone: 'error' })
    return false
  }
}

/** Makes a playlist (with songs, or empty) and returns it, or null when the server said no. */
export async function createPlaylist(name, songs = []) {
  try {
    const pl = await Music.CreatePlaylist(name, songs.map((s) => s.id))
    playlistsChanged()
    toast(songs.length ? `Added to ${name}` : `Made ${name}`, { tone: 'success' })
    return pl
  } catch (e) {
    toast(errorText(e, "Couldn't make the playlist."), { tone: 'error' })
    return null
  }
}

// Likes changed in this session, by song id (the fetched lists keep their old `starred`).
export const likes = $state({})

export const isLiked = (song) => (song.id in likes ? likes[song.id] : !!song.starred)

export function forgetLibrary() {
  cache.clear()
  for (const k of Object.keys(likes)) delete likes[k]
}

/** Go's likes (changed here, by the window or a consumer such as GoobBar) win over the fetched lists. */
export async function refreshLikes() {
  try {
    const all = await Music.Likes()
    let changed = false
    for (const [id, on] of Object.entries(all ?? {})) {
      if (likes[id] !== on) { likes[id] = on; changed = true }
    }
    if (changed) forget('liked')
  } catch {
    // the next change brings them
  }
}

/**
 * Likes or unlikes a song; shown at once, put back with a toast if the server says no. While the server can't be
 * reached the change is kept and sent when it answers (a calm toast says so once).
 */
let toldQueued = false
export async function setLiked(song, on) {
  likes[song.id] = on
  try {
    const r = await Music.SetLiked(song.id, on)
    forget('liked')
    if (r?.queued && !toldQueued) {
      toldQueued = true
      toast('Saved here. It reaches the server when the server can be reached again.')
    }
    return true
  } catch (e) {
    likes[song.id] = !on
    toast(errorText(e, "Couldn't change that. Try again."), { tone: 'error' })
    return false
  }
}
