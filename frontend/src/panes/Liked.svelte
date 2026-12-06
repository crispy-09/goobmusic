<!-- What the user has liked (starred on the server): songs, albums, artists. -->
<script>
  import { Notice } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Heart from '@lucide/svelte/icons/heart'
  import PaneHeader from '../components/PaneHeader.svelte'
  import Sections from '../components/Sections.svelte'
  import Empty from '../components/Empty.svelte'
  import { cached } from '../lib/library.svelte.js'
  import { errorText } from '../lib/util.js'

  let liked = $state(null)
  let error = $state('')

  cached('liked', () => Music.Liked())
    .then((v) => (liked = v))
    .catch((e) => (error = errorText(e, "Couldn't load what you like.")))

  const empty = $derived(liked && !liked.songs?.length && !liked.albums?.length && !liked.artists?.length)
</script>

<div class="page">
  <PaneHeader title="Liked" />
  <div class="scroll gk-scroll">
    {#if error}
      <Notice tone="error">{error}</Notice>
    {:else if !liked}
      <Empty text="Loading…" delay={400} />
    {:else if empty}
      <Empty icon={Heart} title="Nothing liked yet" text="Songs, albums and artists you like show up here." />
    {:else}
      <Sections songs={liked.songs ?? []} albums={liked.albums ?? []} artists={liked.artists ?? []} playable />
    {/if}
  </div>
</div>

<style>
  .page { height: 100%; display: flex; flex-direction: column; }
  .scroll { flex: 1; min-height: 0; padding: var(--space-2) var(--space-5) var(--space-7); display: flex; flex-direction: column; }
</style>
