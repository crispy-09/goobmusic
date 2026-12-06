<!-- Every album as a grid of covers, sorted by the picker (the sort is kept for the session). -->
<script>
  import { Picker, Notice } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import PaneHeader from '../components/PaneHeader.svelte'
  import AlbumGrid from '../components/AlbumGrid.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import Empty from '../components/Empty.svelte'
  import DownloadedFilter from '../components/DownloadedFilter.svelte'
  import { offlineNow } from '../lib/downloads.svelte.js'
  import { cached, libraryState } from '../lib/library.svelte.js'
  import { keepScroll } from '../lib/scroll.js'
  import { errorText, plural } from '../lib/util.js'

  let { route } = $props()

  const sorts = [
    { value: 'alphabeticalByName', label: 'Name' },
    { value: 'alphabeticalByArtist', label: 'Artist' },
    { value: 'newest', label: 'Recently added' },
    { value: 'recent', label: 'Recently played' },
    { value: 'frequent', label: 'Most played' },
  ]

  let albums = $state(null)
  let error = $state('')
  let scroller = $state()
  let first = true

  // "Downloaded" (or the server unreachable): the albums with downloaded songs.
  const showDownloaded = $derived(offlineNow() || libraryState.downloaded)
  $effect(() => {
    const kind = libraryState.albumSort
    const d = showDownloaded
    error = ''
    // Recently played and most played change as you listen: fetch those every time.
    const p = d
      ? Music.DownloadedAlbums(kind)
      : kind === 'recent' || kind === 'frequent' ? Music.Albums(kind) : cached('albums:' + kind, () => Music.Albums(kind))
    p.then((v) => {
      if (kind !== libraryState.albumSort || d !== showDownloaded) return
      albums = v ?? []
      // A new sort starts at the top; the first load keeps the scroll the history entry had.
      if (!first) scroller?.scrollTo(0, 0)
      first = false
    }).catch((e) => { if (kind === libraryState.albumSort) error = errorText(e, "Couldn't load the albums.") })
  })
</script>

<div class="view gk-scroll" bind:this={scroller} use:keepScroll={route}>
  <PaneHeader title="Albums" note={albums?.length ? plural(albums.length, 'album') : ''}>
    {#snippet actions()}
      <DownloadedFilter />
      <Picker label="Sort by" options={sorts} bind:value={libraryState.albumSort} />
    {/snippet}
  </PaneHeader>
  <div class="body">
    {#if error}
      <Notice tone="error">{error}</Notice>
    {:else if !albums}
      <Skeleton kind="grid" count={12} />
    {:else if albums.length}
      <AlbumGrid {albums} />
    {:else}
      {#if showDownloaded}
        <Empty icon={Disc3} title="No albums downloaded" text="Download an album, a playlist or your liked songs, and their albums show up here." />
      {:else}
        <Empty icon={Disc3} title="No albums yet" text="Albums on your server show up here." />
      {/if}
    {/if}
  </div>
</div>

<style>
  .view { height: 100%; container-type: inline-size; }
  .body { padding: var(--space-2) var(--content-pad, var(--space-7)) var(--space-8); }
</style>
