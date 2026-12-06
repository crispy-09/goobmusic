<!-- Every artist, with a filter field. -->
<script>
  import { ListRow, SearchField, Notice, listNav } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import MicVocal from '@lucide/svelte/icons/mic-vocal'
  import PaneHeader from '../components/PaneHeader.svelte'
  import Cover from '../components/Cover.svelte'
  import Empty from '../components/Empty.svelte'
  import { cached } from '../lib/library.svelte.js'
  import { open as openPage } from '../lib/nav.svelte.js'
  import { errorText, plural } from '../lib/util.js'

  let artists = $state(null)
  let error = $state('')
  let filter = $state('')

  cached('artists', () => Music.Artists())
    .then((v) => (artists = v ?? []))
    .catch((e) => (error = errorText(e, "Couldn't load the artists.")))

  const shown = $derived.by(() => {
    const q = filter.trim().toLocaleLowerCase()
    return q ? (artists ?? []).filter((a) => a.name.toLocaleLowerCase().includes(q)) : (artists ?? [])
  })
</script>

<div class="page">
  <PaneHeader title="Artists">
    {#snippet actions()}
      <div class="filter"><SearchField bind:value={filter} placeholder="Filter" label="Filter artists" /></div>
    {/snippet}
  </PaneHeader>
  <div class="scroll gk-scroll">
    {#if error}
      <Notice tone="error">{error}</Notice>
    {:else if !artists}
      <Empty text="Loading…" delay={400} />
    {:else if shown.length}
      <div class="list" role="listbox" aria-label="Artists" use:listNav={{ select: false }}>
        {#each shown as a (a.id)}
          <ListRow
            title={a.name || 'Unknown artist'}
            subtitle={a.albumCount ? plural(a.albumCount, 'album') : ''}
            onclick={() => openPage({ kind: 'artist', id: a.id, title: a.name })}
          >
            {#snippet leading()}<Cover id={a.coverArt} size={36} px={80} round kind="artist" />{/snippet}
          </ListRow>
        {/each}
      </div>
    {:else if filter}
      <Empty text="No artists match “{filter.trim()}”." />
    {:else}
      <Empty icon={MicVocal} title="No artists yet" text="Artists on your server show up here." />
    {/if}
  </div>
</div>

<style>
  .page { height: 100%; display: flex; flex-direction: column; }
  .scroll { flex: 1; min-height: 0; padding: 0 var(--space-5) var(--space-7); display: flex; flex-direction: column; }
  .list { display: flex; flex-direction: column; gap: 1px; outline: none; }
  .filter { width: 200px; }
</style>
