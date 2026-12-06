<!-- Every artist, with a filter field (the top bar's search looks through the whole library). -->
<script>
  import { SearchField, Notice } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import MicVocal from '@lucide/svelte/icons/mic-vocal'
  import PaneHeader from '../components/PaneHeader.svelte'
  import ArtistList from '../components/ArtistList.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import Empty from '../components/Empty.svelte'
  import { cached, libraryState } from '../lib/library.svelte.js'
  import DownloadedFilter from '../components/DownloadedFilter.svelte'
  import { offlineNow } from '../lib/downloads.svelte.js'
  import { keepScroll } from '../lib/scroll.js'
  import { errorText, plural } from '../lib/util.js'

  let { route } = $props()

  let artists = $state(null)
  let error = $state('')
  let filter = $state('')

  const showDownloaded = $derived(offlineNow() || libraryState.downloaded)
  $effect(() => {
    const d = showDownloaded
    error = ''
    const p = d ? Music.DownloadedArtists() : cached('artists', () => Music.Artists())
    p.then((v) => { if (d === showDownloaded) artists = v ?? [] })
      .catch((e) => { if (d === showDownloaded) error = errorText(e, "Couldn't load the artists.") })
  })

  const shown = $derived.by(() => {
    const q = filter.trim().toLocaleLowerCase()
    return q ? (artists ?? []).filter((a) => (a.name ?? '').toLocaleLowerCase().includes(q)) : (artists ?? [])
  })
</script>

<div class="view gk-scroll" use:keepScroll={route}>
  <PaneHeader title="Artists" note={artists?.length ? plural(artists.length, 'artist') : ''}>
    {#snippet actions()}
      <DownloadedFilter />
      <div class="filter"><SearchField bind:value={filter} placeholder="Filter" label="Filter artists" /></div>
    {/snippet}
  </PaneHeader>
  <div class="body">
    {#if error}
      <Notice tone="error">{error}</Notice>
    {:else if !artists}
      <Skeleton kind="rows" count={10} />
    {:else if shown.length}
      <ArtistList artists={shown} />
    {:else if filter}
      <Empty text="No artists match “{filter.trim()}”." />
    {:else}
      <Empty icon={MicVocal} title={showDownloaded ? 'No artists downloaded' : 'No artists yet'} text={showDownloaded ? 'The artists of the songs you download show up here.' : 'Artists on your server show up here.'} />
    {/if}
  </div>
</div>

<style>
  .view { height: 100%; container-type: inline-size; }
  .body { padding: 0 calc(var(--content-pad, var(--space-7)) - var(--space-4)) var(--space-8); }
  .filter { width: min(200px, 40cqw); }
</style>
