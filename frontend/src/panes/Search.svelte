<!-- Search the library as you type (after a short pause): songs, albums, artists. -->
<script>
  import { SearchField, Notice } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import SearchIcon from '@lucide/svelte/icons/search'
  import PaneHeader from '../components/PaneHeader.svelte'
  import Sections from '../components/Sections.svelte'
  import Empty from '../components/Empty.svelte'
  import { nav } from '../lib/nav.svelte.js'
  import { errorText } from '../lib/util.js'

  let { focus = 0 } = $props()

  let field = $state(null)
  let result = $state(null)
  let resultFor = $state('')
  let error = $state('')

  $effect(() => { focus; field?.focus() })

  let n = 0
  $effect(() => {
    const q = nav.query.trim()
    const my = ++n
    if (!q) { result = null; resultFor = ''; error = ''; return }
    const t = setTimeout(async () => {
      try {
        const r = await Music.Search(q)
        if (my === n) { result = r; resultFor = q; error = '' }
      } catch (e) {
        if (my === n) error = errorText(e, "Couldn't search right now.")
      }
    }, 250)
    return () => clearTimeout(t)
  })

  const none = $derived(result && !result.songs?.length && !result.albums?.length && !result.artists?.length)
</script>

<div class="page">
  <PaneHeader title="Search">
    {#snippet actions()}
      <div class="field"><SearchField bind:value={nav.query} bind:ref={field} placeholder="Songs, albums, artists" label="Search the library" /></div>
    {/snippet}
  </PaneHeader>
  <div class="scroll gk-scroll">
    {#if error}
      <Notice tone="error">{error}</Notice>
    {:else if !nav.query.trim()}
      <Empty icon={SearchIcon} text="Find songs, albums and artists in your library." />
    {:else if !result}
      <Empty text="Searching…" delay={400} />
    {:else if none}
      <Empty text="Nothing found for “{resultFor}”." />
    {:else}
      <Sections songs={result.songs ?? []} albums={result.albums ?? []} artists={result.artists ?? []} />
    {/if}
  </div>
</div>

<style>
  .page { height: 100%; display: flex; flex-direction: column; }
  .scroll { flex: 1; min-height: 0; padding: var(--space-2) var(--space-5) var(--space-7); display: flex; flex-direction: column; }
  .field { width: min(320px, 40vw); }
</style>
