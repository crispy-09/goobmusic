<!-- The server's playlists. -->
<script>
  import { ListRow, Notice, listNav } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import ListMusic from '@lucide/svelte/icons/list-music'
  import PaneHeader from '../components/PaneHeader.svelte'
  import Cover from '../components/Cover.svelte'
  import Empty from '../components/Empty.svelte'
  import { open as openPage } from '../lib/nav.svelte.js'
  import { errorText, longDuration, plural } from '../lib/util.js'

  let lists = $state(null)
  let error = $state('')

  Music.Playlists()
    .then((v) => (lists = v ?? []))
    .catch((e) => (error = errorText(e, "Couldn't load the playlists.")))
</script>

<div class="page">
  <PaneHeader title="Playlists" />
  <div class="scroll gk-scroll">
    {#if error}
      <Notice tone="error">{error}</Notice>
    {:else if !lists}
      <Empty text="Loading…" delay={400} />
    {:else if lists.length}
      <div class="list" role="listbox" aria-label="Playlists" use:listNav={{ select: false }}>
        {#each lists as p (p.id)}
          <ListRow
            title={p.name || 'Untitled'}
            subtitle={[plural(p.songCount || 0, 'song'), p.duration ? longDuration(p.duration) : ''].filter(Boolean).join(' · ')}
            onclick={() => openPage({ kind: 'playlist', id: p.id, title: p.name })}
          >
            {#snippet leading()}<Cover id={p.coverArt} size={44} px={100} />{/snippet}
          </ListRow>
        {/each}
      </div>
    {:else}
      <Empty icon={ListMusic} title="No playlists" text="Playlists you make on your server show up here." />
    {/if}
  </div>
</div>

<style>
  .page { height: 100%; display: flex; flex-direction: column; }
  .scroll { flex: 1; min-height: 0; padding: 0 var(--space-5) var(--space-7); display: flex; flex-direction: column; }
  .list { display: flex; flex-direction: column; gap: 1px; outline: none; }
</style>
