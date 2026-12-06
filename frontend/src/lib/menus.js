// The items of the "more" menus (GoobKit Menu items), so a song or album offers the same choices wherever it is.
import { toast } from '@goobkit/ui'
import Play from '@lucide/svelte/icons/play'
import Shuffle from '@lucide/svelte/icons/shuffle'
import ListStart from '@lucide/svelte/icons/list-start'
import ListEnd from '@lucide/svelte/icons/list-end'
import ListPlus from '@lucide/svelte/icons/list-plus'
import Disc3 from '@lucide/svelte/icons/disc-3'
import MicVocal from '@lucide/svelte/icons/mic-vocal'
import Heart from '@lucide/svelte/icons/heart'
import HeartOff from '@lucide/svelte/icons/heart-off'
import ArrowDownToLine from '@lucide/svelte/icons/arrow-down-to-line'
import Trash2 from '@lucide/svelte/icons/trash-2'
import { downloads, downloadsOn, keptAs, songState } from './downloads.svelte.js'
import { player, enqueue } from './music.svelte.js'
import { navigate } from './nav.svelte.js'
import { isLiked, setLiked, albumSongs } from './library.svelte.js'
import { errorText } from './util.js'

/** Plays songs (from the start, or shuffled), with a toast when it fails. ctx: what they are played from (see
 * player.playAll; left out, the page shown). */
export async function playAll(songs, shuffle = false, ctx = undefined) {
  try {
    await player.playAll(songs, shuffle, ctx)
  } catch (e) {
    toast(errorText(e, "Couldn't play that."), { tone: 'error' })
  }
}

/** Runs fn with an album's songs, or says it couldn't load them. */
export async function withAlbumSongs(album, fn) {
  let songs
  try {
    songs = await albumSongs(album.id)
  } catch (e) {
    return toast(errorText(e, "Couldn't open that album."), { tone: 'error' })
  }
  return fn(songs)
}

/**
 * A song's menu. opts: play() plays from it; inAlbum leaves out "Go to album"; addTo(songs) opens Add to playlist;
 * onliked(song, on) follows a like change.
 */
export function songItems(s, { play, inAlbum = false, addTo, onliked } = {}) {
  const liked = isLiked(s)
  return [
    ...(play ? [{ label: 'Play', icon: Play, onSelect: play }] : []),
    { label: 'Play next', icon: ListStart, onSelect: () => enqueue([s], true) },
    { label: 'Add to queue', icon: ListEnd, onSelect: () => enqueue([s], false) },
    { separator: true },
    { label: liked ? 'Unlike' : 'Like', icon: liked ? HeartOff : Heart, onSelect: async () => { if (await setLiked(s, !liked)) onliked?.(s, !liked) } },
    ...(addTo ? [{ label: 'Add to playlist…', icon: ListPlus, onSelect: () => addTo([s]) }] : []),
    ...downloadItems(s),
    ...((s.albumId && !inAlbum) || s.artistId ? [{ separator: true }] : []),
    ...(!inAlbum && s.albumId ? [{ label: 'Go to album', icon: Disc3, onSelect: () => navigate({ view: 'album', id: s.albumId, title: s.album }) }] : []),
    ...(s.artistId ? [{ label: 'Go to artist', icon: MicVocal, onSelect: () => navigate({ view: 'artist', id: s.artistId, title: s.artist }) }] : []),
  ]
}

/** "Download" for a song not kept, "Remove download" for one downloaded on its own (it removes that download only: a
 * song an album, playlist or Liked also holds stays, and a toast says so; it goes when that download is removed). */
function downloadItems(s) {
  if (!downloadsOn()) return []
  if (keptAs('song', s.id)) return [{ label: 'Remove download', icon: Trash2, onSelect: () => downloads.removeSongs([s]) }]
  if (songState(s)) return []
  return [{ label: 'Download', icon: ArrowDownToLine, onSelect: () => downloads.addSongs([s]) }]
}

/** A group of songs (an album, a playlist): queue them, add them to a playlist, and optionally go to the artist. */
export function groupItems(getSongs, { addTo, artist, withPlay = false, ctx = undefined } = {}) {
  const run = (fn) => async () => { const s = await getSongs(); if (s?.length) fn(s) }
  return [
    ...(withPlay
      ? [
          { label: 'Play', icon: Play, onSelect: run((s) => playAll(s, false, ctx)) },
          { label: 'Shuffle', icon: Shuffle, onSelect: run((s) => playAll(s, true, ctx)) },
          { separator: true },
        ]
      : []),
    { label: 'Play next', icon: ListStart, onSelect: run((s) => enqueue(s, true)) },
    { label: 'Add to queue', icon: ListEnd, onSelect: run((s) => enqueue(s, false)) },
    ...(addTo ? [{ label: 'Add to playlist…', icon: ListPlus, onSelect: run(addTo) }] : []),
    ...(artist?.id
      ? [{ separator: true }, { label: 'Go to artist', icon: MicVocal, onSelect: () => navigate({ view: 'artist', id: artist.id, title: artist.name }) }]
      : []),
  ]
}
