<!--
  The queue: the song playing is marked; click a song to play it, drag to reorder (or Alt+↑/↓), remove one, or
  clear the whole queue.
-->
<script>
  import { ListRow, IconButton, listNav, formatTime, toast } from '@goobkit/ui'
  import Trash2 from '@lucide/svelte/icons/trash-2'
  import X from '@lucide/svelte/icons/x'
  import ListOrdered from '@lucide/svelte/icons/list-ordered'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import PaneHeader from '../components/PaneHeader.svelte'
  import Cover from '../components/Cover.svelte'
  import Empty from '../components/Empty.svelte'
  import { music, player } from '../lib/music.svelte.js'
  import { plural, longDuration } from '../lib/util.js'

  const items = $derived(music.queue.items ?? [])
  const index = $derived(music.queue.index)
  const left = $derived(items.slice(Math.max(0, index)).reduce((t, it) => t + (it.song.duration || 0), 0))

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
    if (g < 0) return
    const to = g > from ? g - 1 : g
    if (to !== from) move(from, to)
  }
  function dragEnd() {
    dragFrom = -1
    gap = -1
  }

  async function move(from, to) {
    await player.move(from, to)
    // Keep keyboard focus on the moved song.
    requestAnimationFrame(() => document.querySelector(`.queue [data-i="${to}"]`)?.focus())
  }

  function rowKey(e, i) {
    if (e.target !== e.currentTarget) return
    if (e.key === 'Enter') { e.preventDefault(); player.jumpTo(i) }
    else if (e.altKey && e.key === 'ArrowUp' && i > 0) { e.preventDefault(); e.stopPropagation(); move(i, i - 1) }
    else if (e.altKey && e.key === 'ArrowDown' && i < items.length - 1) { e.preventDefault(); e.stopPropagation(); move(i, i + 1) }
    else if (e.key === 'Delete' || e.key === 'Backspace') { e.preventDefault(); player.remove(i) }
  }

  async function clear() {
    await player.clear()
    toast('Queue cleared')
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
      <div class="queue" role="listbox" tabindex="0" aria-label="Queue" use:listNav={{ select: false }} ondragover={(e) => dragFrom >= 0 && e.preventDefault()} ondrop={drop}>
        {#each items as it, i (it.uid)}
          {@const current = i === index}
          <ListRow
            title={it.song.title || 'Untitled'}
            subtitle={it.song.artist}
            meta={it.song.duration ? formatTime(it.song.duration) : ''}
            selected={current}
            onclick={() => player.jumpTo(i)}
            onkeydown={(e) => rowKey(e, i)}
            draggable="true"
            ondragstart={(e) => dragStart(e, i)}
            ondragover={(e) => dragOver(e, i)}
            ondragend={dragEnd}
            data-i={i}
            data-played={i < index || undefined}
            data-dragging={i === dragFrom || undefined}
            data-gap={gap === i && dragFrom >= 0 ? 'before' : gap === i + 1 && i === items.length - 1 && dragFrom >= 0 ? 'after' : undefined}
            aria-label="{it.song.title}{current ? ', playing' : ''}"
          >
            {#snippet leading()}
              <div class="art">
                <Cover id={it.song.coverArt} size={36} px={80} />
                {#if current}<span class="on-art"><AudioLines size={16} strokeWidth={2.25} aria-hidden="true" /></span>{/if}
              </div>
            {/snippet}
            {#snippet trailing()}
              <IconButton icon={X} label="Remove from the queue" size="sm" onclick={(e) => { e.stopPropagation(); player.remove(i) }} />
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
  .queue :global([data-played]) { opacity: 0.55; }
  .queue :global([data-dragging]) { opacity: 0.35; }
  .queue :global([data-gap='before']) { box-shadow: inset 0 2px 0 var(--accent); }
  .queue :global([data-gap='after']) { box-shadow: inset 0 -2px 0 var(--accent); }
  .art { position: relative; }
  .on-art {
    position: absolute; inset: 0; display: grid; place-items: center; border-radius: var(--radius-sm);
    background: rgba(0, 0, 0, 0.45); color: #fff;
  }
  .queue :global(.gk-list-row .gk-icon-button) { opacity: 0; }
  .queue :global(.gk-list-row:hover .gk-icon-button), .queue :global(.gk-list-row .gk-icon-button:focus-visible) { opacity: 1; }
</style>
