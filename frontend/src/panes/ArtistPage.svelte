<!-- An artist: their albums. -->
<script>
  import { Notice } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import PaneHeader from '../components/PaneHeader.svelte'
  import AlbumGrid from '../components/AlbumGrid.svelte'
  import Empty from '../components/Empty.svelte'
  import { cached } from '../lib/library.svelte.js'
  import { back } from '../lib/nav.svelte.js'
  import { errorText, plural } from '../lib/util.js'

  let { id, title = '' } = $props()
  let data = $state(null)
  let error = $state('')

  $effect(() => {
    const i = id
    data = null
    error = ''
    cached('artist:' + i, () => Music.Artist(i))
      .then((v) => { if (i === id) data = v })
      .catch((e) => { if (i === id) error = errorText(e, "Couldn't load this artist.") })
  })

  const albums = $derived(data?.albums ?? [])
</script>

<div class="page">
  <PaneHeader title={data?.artist?.name || title} onback={back} />
  <div class="scroll gk-scroll">
    {#if error}
      <Notice tone="error">{error}</Notice>
    {:else if !data}
      <Empty text="Loading…" delay={400} />
    {:else if albums.length}
      <p class="count">{plural(albums.length, 'album')}</p>
      <AlbumGrid {albums} showArtist={false} />
    {:else}
      <Empty icon={Disc3} text="No albums by this artist." />
    {/if}
  </div>
</div>

<style>
  .page { height: 100%; display: flex; flex-direction: column; }
  .scroll { flex: 1; min-height: 0; padding: 0 var(--space-7) var(--space-7); display: flex; flex-direction: column; }
  .count { margin: 0 0 var(--space-5); color: var(--text-2); font-size: var(--text-md); }
</style>
