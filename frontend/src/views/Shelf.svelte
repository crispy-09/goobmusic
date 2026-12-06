<!--
  "Show all" of a Home shelf: the album list of that kind (route.kind: newest, recent, frequent, random) as a grid,
  fetched a page at a time as the end comes into view. Random picks are one page, with a reshuffle button.
-->
<script>
  import { IconButton, Notice } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Shuffle from '@lucide/svelte/icons/shuffle'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import PaneHeader from '../components/PaneHeader.svelte'
  import AlbumGrid from '../components/AlbumGrid.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import Empty from '../components/Empty.svelte'
  import { keepScroll } from '../lib/scroll.js'
  import { errorText } from '../lib/util.js'
  import { sectionInfo } from '../lib/home.js'

  let { route } = $props()

  const PAGE = 60
  const kind = $derived(route.kind || 'newest')
  const random = $derived(kind === 'random')

  let albums = $state(null)
  let error = $state('')
  let done = $state(false)
  let busy = false
  let sentinel = $state()

  async function more(reset = false) {
    if (busy || (done && !reset)) return
    busy = true
    try {
      const offset = reset ? 0 : (albums?.length ?? 0)
      const page = (await Music.AlbumList(kind, PAGE, offset)) ?? []
      // A server may hand back an album twice across pages while the library changes: keep the first.
      const seen = new Set(reset ? [] : (albums ?? []).map((a) => a.id))
      albums = [...(reset ? [] : (albums ?? [])), ...page.filter((a) => !seen.has(a.id))]
      done = random || page.length < PAGE
      error = ''
    } catch (e) {
      error = errorText(e, "Couldn't load the albums.")
      done = true
    } finally {
      busy = false
    }
  }
  more(true)

  // The next page loads when the end comes within a screen of view.
  $effect(() => {
    if (!sentinel || done) return
    const io = new IntersectionObserver((es) => { if (es.some((e) => e.isIntersecting)) more() }, { rootMargin: '0px 0px 600px 0px' })
    io.observe(sentinel)
    return () => io.disconnect()
  })
</script>

<div class="view gk-scroll" use:keepScroll={route}>
  <PaneHeader title={route.title || sectionInfo[kind]?.label || 'Albums'}>
    {#snippet actions()}
      {#if random}<IconButton icon={Shuffle} label="Reshuffle" onclick={() => more(true)} />{/if}
    {/snippet}
  </PaneHeader>
  <div class="body">
    {#if error && !albums?.length}
      <Notice tone="error">{error}</Notice>
    {:else if !albums}
      <Skeleton kind="grid" count={12} />
    {:else if albums.length}
      <AlbumGrid {albums} label={route.title || 'Albums'} />
      <div bind:this={sentinel} class="sentinel"></div>
    {:else}
      <Empty icon={Disc3} text="Nothing here yet." />
    {/if}
  </div>
</div>

<style>
  .view { height: 100%; container-type: inline-size; }
  .body { padding: var(--space-2) var(--content-pad, var(--space-7)) var(--space-8); }
  .sentinel { height: 1px; }
</style>
