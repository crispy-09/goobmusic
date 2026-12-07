<!--
  An album or playlist page: the header (cover, or for a playlist without one a collage of its first covers; Album,
  Single or Playlist; the title; artist or owner • year • count • total time; Play or Pause as the accent pill, then
  Shuffle, Download (DownloadControl: with "Keep downloaded" once downloaded) and ⋯ with Play next, Add to queue,
  Add to playlist and, for albums, Go to artist), then its songs as a table (sortable by its columns).
  The page scrolls as one, the songs drawn a screenful at a time.
-->
<script>
  import { Button, IconButton, Menu, Notice } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Play from '@lucide/svelte/icons/play'
  import Pause from '@lucide/svelte/icons/pause'
  import Shuffle from '@lucide/svelte/icons/shuffle'
  import Ellipsis from '@lucide/svelte/icons/ellipsis'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import ListMusic from '@lucide/svelte/icons/list-music'
  import PageHeader from './PageHeader.svelte'
  import SongList from './SongList.svelte'
  import Skeleton from './Skeleton.svelte'
  import Empty from './Empty.svelte'
  import AddToPlaylist from './AddToPlaylist.svelte'
  import DownloadControl from './DownloadControl.svelte'
  import { cached, libraryState } from '../lib/library.svelte.js'
  import { music, player, isPlayingFrom } from '../lib/music.svelte.js'
  import { navigate } from '../lib/nav.svelte.js'
  import { keepScroll } from '../lib/scroll.js'
  import { playAll, groupItems } from '../lib/menus.js'
  import { errorText, longDuration, plural } from '../lib/util.js'

  let { kind, route } = $props()
  const id = $derived(route.id)

  let data = $state(null)
  let error = $state('')

  $effect(() => {
    const k = kind, i = id
    // Playlists change (songs added here or elsewhere): fetched each visit and after a change made here.
    if (k === 'playlist') libraryState.playlistsRev
    error = ''
    const load = k === 'album' ? () => Music.Album(i) : () => Music.Playlist(i)
    const p = k === 'album' ? cached('album:' + i, load) : load()
    p.then((v) => { if (k === kind && i === id) data = v })
      .catch((e) => { if (k === kind && i === id) error = errorText(e, `Couldn't load this ${k}.`) })
  })

  const head = $derived(kind === 'album' ? data?.album : data?.playlist)
  const songs = $derived(data?.songs ?? [])
  const total = $derived(songs.reduce((t, s) => t + (s.duration || 0), 0) || head?.duration || 0)
  const meta = $derived([
    kind === 'album' && head?.year ? String(head.year) : '',
    plural(songs.length || head?.songCount || 0, 'song'),
    total ? longDuration(total) : '',
  ])
  // Subsonic gives no release type: an album of one song is called a single, anything else an album.
  const kindLabel = $derived(kind === 'album' ? (songs.length === 1 ? 'Single' : 'Album') : 'Playlist')
  // A playlist without its own cover shows its first four different covers.
  const collage = $derived(kind === 'playlist' && !head?.coverArt ? [...new Set(songs.map((s) => s.coverArt).filter(Boolean))].slice(0, 4) : [])

  const ours = $derived(isPlayingFrom(kind, id))
  const playing = $derived(ours && (music.np.playback === 'playing' || music.np.playback === 'buffering'))

  function playButton() {
    if (ours) player.toggle()
    else playAll(songs, false, { view: kind, id })
  }

  let menu = $state({ open: false, anchor: null })
  let adding = $state({ open: false, songs: [] })
  const items = $derived(
    groupItems(async () => songs, {
      addTo: (s) => (adding = { open: true, songs: s }),
      artist: kind === 'album' && head?.artistId ? { id: head.artistId, name: head.artist } : null,
    }),
  )
</script>

<div class="view gk-scroll" use:keepScroll={route}>
  {#if error}
    <div class="pad"><Notice tone="error">{error}</Notice></div>
  {:else if !data}
    <Skeleton kind="header" />
    <div class="list"><Skeleton kind="rows" count={8} /></div>
  {:else}
    <PageHeader cover={head?.coverArt} {collage} kind={kindLabel} title={head?.name || route.title || ''} {meta}>
      {#snippet sub()}
        {#if kind === 'album' && head?.artist}
          {#if head.artistId}
            <button type="button" onclick={() => navigate({ view: 'artist', id: head.artistId, title: head.artist })}>{head.artist}</button>
          {:else}{head.artist}{/if}
        {:else if kind === 'playlist' && head?.owner}
          {head.owner}
        {/if}
      {/snippet}
      {#snippet actions()}
        <Button variant="primary" size="lg" pill iconFilled icon={playing ? Pause : Play} disabled={!songs.length} onclick={playButton}>{playing ? 'Pause' : 'Play'}</Button>
        <IconButton variant="outlined" icon={Shuffle} label="Shuffle" disabled={!songs.length} onclick={() => playAll(songs, true, { view: kind, id })} />
        <DownloadControl {kind} {id} disabled={!songs.length}>
          {#snippet next()}
            <IconButton variant="outlined" icon={Ellipsis} label="More" aria-haspopup="menu" disabled={!songs.length} onclick={(e) => (menu = { open: true, anchor: e.currentTarget.getBoundingClientRect() })} />
          {/snippet}
        </DownloadControl>
      {/snippet}
    </PageHeader>
    {#if songs.length}
      <div class="list">
        <SongList {songs} numbers={kind === 'album' ? 'track' : 'index'} covers={kind !== 'album'} inAlbum={kind === 'album'} sortable label="Songs" />
      </div>
    {:else}
      <Empty icon={kind === 'album' ? Disc3 : ListMusic} text={kind === 'album' ? 'This album has no songs.' : 'This playlist is empty. Add songs with “Add to playlist” in a song’s menu.'} />
    {/if}
  {/if}
</div>
<Menu bind:open={menu.open} anchor={menu.anchor} {items} label={kind === 'album' ? 'Album' : 'Playlist'} />
<AddToPlaylist bind:open={adding.open} songs={adding.songs} />

<style>
  .view { height: 100%; container-type: inline-size; }
  .pad { padding: var(--space-6) var(--content-pad, var(--space-7)); }
  .list { padding: 0 0 var(--space-8); }
</style>
