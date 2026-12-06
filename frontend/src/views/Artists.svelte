<!-- Every artist, with a filter field (the top bar's search looks through the whole library). -->
<script>
  import { SearchField, Notice } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import MicVocal from '@lucide/svelte/icons/mic-vocal'
  import PaneHeader from '../components/PaneHeader.svelte'
  import ArtistList from '../components/ArtistList.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import Empty from '../components/Empty.svelte'
  import { cached } from '../lib/library.svelte.js'
  import { keepScroll } from '../lib/scroll.js'
  import { errorText, plural } from '../lib/util.js'

  let { route } = $props()

  let artists = $state(null)
  let error = $state('')
  let filter = $state('')

  cached('artists', () => Music.Artists())
    .then((v) => (artists = v ?? []))
    .catch((e) => (error = errorText(e, "Couldn't load the artists.")))

  const shown = $derived.by(() => {
    const q = filter.trim().toLocaleLowerCase()
    return q ? (artists ?? []).filter((a) => (a.name ?? '').toLocaleLowerCase().includes(q)) : (artists ?? [])
  })
</script>

<div class="view gk-scroll" use:keepScroll={route}>
  <PaneHeader title="Artists" note={artists?.length ? plural(artists.length, 'artist') : ''}>
    {#snippet actions()}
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
      <Empty icon={MicVocal} title="No artists yet" text="Artists on your server show up here." />
    {/if}
  </div>
</div>

<style>
  .view { height: 100%; container-type: inline-size; }
  .body { padding: 0 calc(var(--content-pad, var(--space-7)) - var(--space-4)) var(--space-8); }
  .filter { width: min(200px, 40cqw); }
</style>
