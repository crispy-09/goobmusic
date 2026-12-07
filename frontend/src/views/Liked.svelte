<!--
  What the user has liked (starred on the server): a header like a playlist's (a heart tile, "Liked songs", the
  count and length; Play, Shuffle, Download with "Keep downloaded", the All / Downloaded filter), albums and artists
  on shelves, then every liked song as a sortable table. Unliking a song here takes it off the list, with Undo.
-->
<script>
  import { Button, IconButton, Notice, toast } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Heart from '@lucide/svelte/icons/heart'
  import Play from '@lucide/svelte/icons/play'
  import Shuffle from '@lucide/svelte/icons/shuffle'
  import PageHeader from '../components/PageHeader.svelte'
  import ShelfSection from '../components/ShelfSection.svelte'
  import AlbumGrid from '../components/AlbumGrid.svelte'
  import ArtistList from '../components/ArtistList.svelte'
  import SongList from '../components/SongList.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import Empty from '../components/Empty.svelte'
  import DownloadControl from '../components/DownloadControl.svelte'
  import DownloadedFilter from '../components/DownloadedFilter.svelte'
  import { offlineNow } from '../lib/downloads.svelte.js'
  import { libraryState } from '../lib/library.svelte.js'
  import { cached, setLiked } from '../lib/library.svelte.js'
  import { keepScroll } from '../lib/scroll.js'
  import { playAll } from '../lib/menus.js'
  import { errorText, plural, longDuration } from '../lib/util.js'

  let { route } = $props()

  let liked = $state(null)
  let error = $state('')
  let scrollers = $state({})

  // "Downloaded" (or the server unreachable): only the downloaded liked songs.
  const showDownloaded = $derived(offlineNow() || libraryState.downloaded)
  $effect(() => {
    const d = showDownloaded
    liked = null
    error = ''
    const p = d ? Music.DownloadedLiked() : cached('liked', () => Music.Liked())
    p.then((v) => { if (d === showDownloaded) liked = { albums: v?.albums ?? [], artists: v?.artists ?? [], songs: [...(v?.songs ?? [])] } })
      .catch((e) => { if (d === showDownloaded) error = errorText(e, "Couldn't load what you like.") })
  })

  const songs = $derived(liked?.songs ?? [])
  const empty = $derived(liked && !songs.length && !liked.albums.length && !liked.artists.length)
  const total = $derived(songs.reduce((t, s) => t + (s.duration || 0), 0))
  const shelves = $derived(!!liked && (liked.albums.length > 0 || liked.artists.length > 0))

  // An unliked song leaves the list; Undo likes it again and puts it back where it was.
  function changed(song, on) {
    if (on || !liked) return
    const at = liked.songs.findIndex((s) => s.id === song.id)
    if (at < 0) return
    liked.songs.splice(at, 1)
    toast('Removed from Liked', {
      action: 'Undo',
      onaction: async () => {
        if (!(await setLiked(song, true)) || liked.songs.some((s) => s.id === song.id)) return
        liked.songs.splice(Math.min(at, liked.songs.length), 0, song)
      },
    })
  }
</script>

<div class="view gk-scroll" use:keepScroll={route}>
  <PageHeader icon={Heart} kind="Collection" title="Liked songs" meta={songs.length ? [plural(songs.length, 'song'), total ? longDuration(total) : ''] : []}>
    {#snippet actions()}
      <Button variant="primary" size="lg" pill iconFilled icon={Play} disabled={!songs.length} onclick={() => playAll(songs, false, null)}>Play</Button>
      <IconButton variant="outlined" icon={Shuffle} label="Shuffle" disabled={!songs.length} onclick={() => playAll(songs, true, null)} />
      {#if !showDownloaded}<DownloadControl kind="liked" disabled={!songs.length} />{/if}
      <span class="filter"><DownloadedFilter /></span>
    {/snippet}
  </PageHeader>
  {#if error}
    <div class="pad"><Notice tone="error">{error}</Notice></div>
  {:else if !liked}
    <div class="pad"><Skeleton kind="rows" count={10} /></div>
  {:else if empty}
    {#if showDownloaded}
      <Empty icon={Heart} title="No liked songs downloaded" text="Download your liked songs with the download button above, and they play without the server." />
    {:else}
      <Empty icon={Heart} title="Nothing liked yet" text="Songs, albums and artists you like show up here. Like a song with the heart on its row." />
    {/if}
  {:else}
    {#if liked.albums.length}
      <ShelfSection title="Albums" scroller={scrollers.albums}>
        <AlbumGrid albums={liked.albums} row label="Liked albums" bind:scroller={scrollers.albums} />
      </ShelfSection>
    {/if}
    {#if liked.artists.length}
      <ShelfSection title="Artists" scroller={scrollers.artists}>
        <ArtistList artists={liked.artists} row label="Liked artists" bind:scroller={scrollers.artists} />
      </ShelfSection>
    {/if}
    {#if songs.length}
      {#if shelves}
        <ShelfSection title="Songs">
          <div class="songs"><SongList {songs} numbers="cover" sortable label="Liked songs" onliked={changed} /></div>
        </ShelfSection>
      {:else}
        <div class="songs"><SongList {songs} numbers="cover" sortable label="Liked songs" onliked={changed} /></div>
      {/if}
    {/if}
  {/if}
</div>

<style>
  .view { height: 100%; container-type: inline-size; display: flex; flex-direction: column; gap: var(--space-7); padding-bottom: var(--space-8); }
  .view > :global(*) { flex: none; }
  .view > :global(.page-header) { margin-bottom: calc(-1 * var(--space-5)); }
  .pad { padding: 0 var(--content-pad, var(--space-7)); }
  .songs { padding: 0; }
  .filter { margin-left: auto; display: inline-flex; }
</style>
