<!--
  The queue: the song playing is marked; click a song to play it, drag to reorder (or Alt+↑/↓), remove one (the ×
  button, Delete or Backspace), or clear the whole queue (with Undo). Edits name the song by its queue uid, so an
  edit can't land on another song when the queue changed meanwhile.
-->
<script>
  import { tick } from 'svelte'
  import { ListRow, IconButton, listNav, formatTime, toast } from '@goobkit/ui'
  import Trash2 from '@lucide/svelte/icons/trash-2'
  import X from '@lucide/svelte/icons/x'
  import ListOrdered from '@lucide/svelte/icons/list-ordered'
  import PaneHeader from '../components/PaneHeader.svelte'
  import CoverPlaying from '../components/CoverPlaying.svelte'
  import Empty from '../components/Empty.svelte'
  import { music, player, attempt } from '../lib/music.svelte.js'
  import { plural, longDuration } from '../lib/util.js'

  const items = $derived(music.queue.items ?? [])
  const index = $derived(music.queue.index)
  const playing = $derived(music.np.playback === 'playing' || music.np.playback === 'buffering')
  const left = $derived(items.slice(Math.max(0, index)).reduce((t, it) => t + (it.song.duration || 0), 0))

  // Keyboard focus that should land on a row once the queue has been fetched again after an edit (moving a row
  // re-inserts it, which takes focus away).
  let list = $state()
  let refocus = null
  const focusRow = (uid) => list?.querySelector(`[data-uid="${uid}"]`)?.focus()
  $effect(() => {
    const rev = music.queue.revision
    if (refocus && rev !== refocus.rev) {
      const uid = refocus.uid
      refocus = null
      tick().then(() => focusRow(uid))
    }
  })
  function keepFocus(uid) {
    refocus = uid == null ? null : { uid, rev: music.queue.revision }
    if (uid != null) focusRow(uid)
  }

  // Dragging: the row taken and the gap it would drop into (0..n, "before row g").
  let dragFrom = $state(-1)
  let gap = $state(-1)

  function dragStart(e, i) {
    dragFrom = i
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', String(i))
  }
  function dragOver(e, i) {
    if (dragFrom < 0) return
    e.preventDefault()
    e.dataTransfer.dropEffect = 'move'
    const r = e.currentTarget.getBoundingClientRect()
    gap = e.clientY < r.top + r.height / 2 ? i : i + 1
  }
  function drop(e) {
    if (dragFrom < 0) return
    e.preventDefault()
    const from = dragFrom, g = gap
    dragEnd()
    if (g < 0 || !items[from]) return
    const to = g > from ? g - 1 : g
    if (to !== from) move(items[from].uid, to, false)
  }
  function dragEnd() {
    dragFrom = -1
    gap = -1
  }

  async function move(uid, to, focus = true) {
    if (focus) keepFocus(uid)
    if (!(await attempt(() => player.move(uid, to), "Couldn't move that song."))) refocus = null
  }

  async function remove(i, focus) {
    const it = items[i]
    if (!it) return
    // Focus goes to the next song, or the one before when it was the last.
    if (focus) keepFocus((items[i + 1] ?? items[i - 1])?.uid)
    if (!(await attempt(() => player.remove(it.uid), "Couldn't remove that song."))) refocus = null
  }

  const jump = (it) => attempt(() => player.jumpTo(it.uid), "Couldn't play that song.")

  function rowKey(e, it, i) {
    if (e.target !== e.currentTarget) return
    if (e.key === 'Enter') { e.preventDefault(); jump(it) }
    else if (e.altKey && e.key === 'ArrowUp' && i > 0) { e.preventDefault(); e.stopPropagation(); move(it.uid, i - 1) }
    else if (e.altKey && e.key === 'ArrowDown' && i < items.length - 1) { e.preventDefault(); e.stopPropagation(); move(it.uid, i + 1) }
    else if (e.key === 'Delete' || e.key === 'Backspace') { e.preventDefault(); remove(i, true) }
  }

  async function clear() {
    let saved
    if (!(await attempt(async () => (saved = await player.clear()), "Couldn't clear the queue."))) return
    toast('Queue cleared', {
      action: 'Undo',
      onaction: () => attempt(() => player.restore(saved), "Couldn't bring the queue back."),
    })
  }
</script>

<div class="page">
  <PaneHeader title="Queue">
    {#snippet actions()}
      {#if items.length}<span class="count">{plural(items.length, 'song')}{left ? ` · ${longDuration(left)} left` : ''}</span>{/if}
      <IconButton icon={Trash2} label="Clear the queue" disabled={!items.length} onclick={clear} />
    {/snippet}
  </PaneHeader>
  <div class="scroll gk-scroll">
    {#if items.length}
      <div
        class="queue"
        role="listbox"
        tabindex="0"
        aria-label="Queue"
        bind:this={list}
        use:listNav={{ select: false }}
        ondragover={(e) => dragFrom >= 0 && e.preventDefault()}
        ondrop={drop}
      >
        {#each items as it, i (it.uid)}
          {@const current = i === index}
          <ListRow
            title={it.song.title || 'Untitled'}
            subtitle={it.song.artist}
            meta={it.song.duration ? formatTime(it.song.duration) : ''}
            selected={current}
            onclick={() => jump(it)}
            onkeydown={(e) => rowKey(e, it, i)}
            draggable="true"
            ondragstart={(e) => dragStart(e, i)}
            ondragover={(e) => dragOver(e, i)}
            ondragend={dragEnd}
            data-uid={it.uid}
            data-played={i < index || undefined}
            data-dragging={i === dragFrom || undefined}
            data-gap={gap === i && dragFrom >= 0 ? 'before' : gap === i + 1 && i === items.length - 1 && dragFrom >= 0 ? 'after' : undefined}
          >
            {#snippet leading()}
              <CoverPlaying id={it.song.coverArt} state={current ? (playing ? 'Playing' : 'Paused') : ''} />
            {/snippet}
            {#snippet trailing()}
              <IconButton icon={X} label="Remove from the queue" size="sm" onclick={(e) => { e.stopPropagation(); remove(i, false) }} />
            {/snippet}
          </ListRow>
        {/each}
      </div>
    {:else}
      <Empty icon={ListOrdered} title="The queue is empty" text="Play an album or use “Add to queue” on a song." />
    {/if}
  </div>
</div>

<style>
  .page { height: 100%; display: flex; flex-direction: column; }
  .scroll { flex: 1; min-height: 0; padding: 0 var(--space-5) var(--space-7); display: flex; flex-direction: column; }
  .count { font-size: var(--text-md); color: var(--text-2); white-space: nowrap; }
  .queue { display: flex; flex-direction: column; gap: 1px; outline: none; }
  .queue :global(.gk-list-row) { min-height: 48px; padding-top: var(--space-2); padding-bottom: var(--space-2); }
  /* Played songs: dimmer text and artwork, still readable (--text-2 is at least 4.5:1). */
  .queue :global([data-played] .title) { color: var(--text-2); }
  .queue :global([data-played] .cover) { opacity: 0.6; }
  .queue :global([data-dragging]) { opacity: 0.35; }
  .queue :global([data-gap='before']) { box-shadow: inset 0 2px 0 var(--accent); }
  .queue :global([data-gap='after']) { box-shadow: inset 0 -2px 0 var(--accent); }
  .queue :global(.gk-list-row .gk-icon-button) { opacity: 0; }
  .queue :global(.gk-list-row:hover .gk-icon-button), .queue :global(.gk-list-row .gk-icon-button:focus-visible) { opacity: 1; }
</style>
