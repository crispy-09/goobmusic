<!--
  Adding songs to a playlist: the user's playlists to pick from, and "New playlist…" (a name, then Create). With
  no songs it only makes a new, empty playlist (the Playlists view's "New playlist").
  oncreated(playlist): after a new playlist was made.
-->
<script>
  import { Dialog, Button, TextField, ListRow, listNav } from '@goobkit/ui'
  import Plus from '@lucide/svelte/icons/plus'
  import Cover from './Cover.svelte'
  import { ownPlaylists, addToPlaylist, createPlaylist } from '../lib/library.svelte.js'
  import { plural } from '../lib/util.js'

  let { open = $bindable(false), songs = [], oncreated = undefined } = $props()

  let lists = $state(null)
  let naming = $state(false)
  let name = $state('')
  let busy = $state(false)

  // Fresh each time it opens.
  $effect(() => {
    if (!open) return
    naming = !songs.length
    name = ''
    busy = false
    lists = null
    ownPlaylists().then((v) => (lists = v)).catch(() => (lists = []))
  })

  // "New playlist…" chosen: the name field takes the caret.
  let form = $state()
  $effect(() => { if (naming && form) form.querySelector('input')?.focus() })

  const what = $derived(songs.length === 1 ? `“${songs[0].title || 'Untitled'}”` : plural(songs.length, 'song'))

  async function pick(pl) {
    if (busy) return
    busy = true
    if (await addToPlaylist(pl, songs)) open = false
    busy = false
  }

  async function create(e) {
    e?.preventDefault()
    const n = name.trim()
    if (!n || busy) return
    busy = true
    const pl = await createPlaylist(n, songs)
    busy = false
    if (pl) { open = false; oncreated?.(pl) }
  }
</script>

<Dialog bind:open title={songs.length ? 'Add to playlist' : 'New playlist'} width={400} dismissable={!name.trim()}>
  {#if naming}
    <form onsubmit={create} bind:this={form}>
      {#if songs.length}<p>Make a playlist with {what}.</p>{/if}
      <TextField label="Name" bind:value={name} placeholder="My playlist" disabled={busy} />
    </form>
  {:else}
    <p>Add {what} to:</p>
    <div class="lists gk-scroll" role="listbox" aria-label="Playlists" use:listNav={{ select: false }}>
      <ListRow title="New playlist…" onclick={() => (naming = true)}>
        {#snippet leading()}<span class="new"><Plus size={18} strokeWidth={2} aria-hidden="true" /></span>{/snippet}
      </ListRow>
      {#each lists ?? [] as pl (pl.id)}
        <ListRow title={pl.name || 'Untitled'} subtitle={plural(pl.songCount || 0, 'song')} onclick={() => pick(pl)}>
          {#snippet leading()}<Cover id={pl.coverArt} size={36} px={80} />{/snippet}
        </ListRow>
      {/each}
    </div>
  {/if}
  {#snippet actions()}
    <Button onclick={() => (open = false)}>Cancel</Button>
    {#if naming}
      <Button variant="primary" disabled={!name.trim() || busy} onclick={create}>{songs.length ? 'Create and add' : 'Create'}</Button>
    {/if}
  {/snippet}
</Dialog>

<style>
  form { display: flex; flex-direction: column; gap: var(--space-5); }
  .lists { max-height: min(340px, 50vh); margin: 0 calc(-1 * var(--space-4)); display: flex; flex-direction: column; gap: 1px; outline: none; }
  .new { width: 36px; height: 36px; border-radius: var(--radius-sm); background: var(--fill); display: grid; place-items: center; color: var(--text-2); }
  :global(.selected) .new { color: var(--text); }
</style>
