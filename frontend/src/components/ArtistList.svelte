<!-- Artists as rows (round picture, name, album count); a click opens the artist. Arrow keys move between rows. -->
<script>
  import { ListRow, listNav } from '@goobkit/ui'
  import Cover from './Cover.svelte'
  import { open as openPage } from '../lib/nav.svelte.js'
  import { plural } from '../lib/util.js'

  let { artists = [], label = 'Artists' } = $props()
</script>

<div class="list" role="listbox" aria-label={label} use:listNav={{ select: false }}>
  {#each artists as a (a.id)}
    <ListRow
      title={a.name || 'Unknown artist'}
      subtitle={a.albumCount ? plural(a.albumCount, 'album') : ''}
      onclick={() => openPage({ kind: 'artist', id: a.id, title: a.name })}
    >
      {#snippet leading()}<Cover id={a.coverArt} size={36} px={80} round kind="artist" />{/snippet}
    </ListRow>
  {/each}
</div>

<style>
  .list { display: flex; flex-direction: column; gap: 1px; outline: none; }
</style>
