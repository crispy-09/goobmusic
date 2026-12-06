<!-- Every album as a grid of covers, sorted by the picker. -->
<script>
  import { Picker, Notice } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import PaneHeader from '../components/PaneHeader.svelte'
  import AlbumGrid from '../components/AlbumGrid.svelte'
  import Empty from '../components/Empty.svelte'
  import { cached } from '../lib/library.svelte.js'
  import { nav } from '../lib/nav.svelte.js'
  import { errorText } from '../lib/util.js'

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

  $effect(() => {
    const kind = nav.albumSort
    error = ''
    // Recently played and most played change as you listen: fetch those every time.
    const p = kind === 'recent' || kind === 'frequent' ? Music.Albums(kind) : cached('albums:' + kind, () => Music.Albums(kind))
    p.then((v) => { if (kind === nav.albumSort) { albums = v ?? []; scroller?.scrollTo(0, 0) } })
      .catch((e) => { if (kind === nav.albumSort) error = errorText(e, "Couldn't load the albums.") })
  })
</script>

<div class="page">
  <PaneHeader title="Albums">
    {#snippet actions()}
      <Picker label="Sort by" options={sorts} bind:value={nav.albumSort} />
    {/snippet}
  </PaneHeader>
  <div class="scroll gk-scroll" bind:this={scroller}>
    {#if error}
      <Notice tone="error">{error}</Notice>
    {:else if !albums}
      <Empty text="Loading…" delay={400} />
    {:else if albums.length}
      <AlbumGrid {albums} />
    {:else}
      <Empty icon={Disc3} title="No albums yet" text="Albums on your server show up here." />
    {/if}
  </div>
</div>

<style>
  .page { height: 100%; display: flex; flex-direction: column; }
  .scroll { flex: 1; min-height: 0; padding: var(--space-2) var(--space-7) var(--space-7); display: flex; flex-direction: column; }
</style>
