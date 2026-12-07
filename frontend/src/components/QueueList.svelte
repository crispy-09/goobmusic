<!--
  The queue, in the right panel: the song playing ("Now playing · From <album, playlist or artist>" when the queue
  was started from one), then Up next (with its count and time left), then what has played (History, newest
  first). Click a song to play it; drag Up next to reorder (or Alt+↑/↓); remove one (the × button, Delete or
  Backspace). The panel's header clears the whole queue (with Undo). Edits name the song by its queue uid, so an edit can't land on another song when the queue changed
  meanwhile. All rows are one list for the keyboard (↑/↓ move through the three parts in the order shown).
-->
<script>
  import { tick } from 'svelte'
  import { ListRow, IconButton, listNav, formatTime } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import X from '@lucide/svelte/icons/x'
  import ListOrdered from '@lucide/svelte/icons/list-ordered'
  import CoverPlaying from './CoverPlaying.svelte'
  import Empty from './Empty.svelte'
  import { music, player, attempt } from '../lib/music.svelte.js'
  import { cached, playlists } from '../lib/library.svelte.js'
  import { plural, longDuration } from '../lib/util.js'

  const items = $derived(music.queue.items ?? [])
  const index = $derived(music.queue.index)
  const playing = $derived(music.np.playback === 'playing' || music.np.playback === 'buffering')
  const upNext = $derived(items.slice(index + 1).reduce((t, it) => t + (it.song.duration || 0), 0))

  // The name of what the queue was started from (music.queue.origin), from what the page already has: the song's
  // own album, or the cached playlists, album or artist. Unknown: the heading says "Now playing" alone.
  let fromName = $state('')
  $effect(() => {
    const o = music.queue.origin
    const song = music.np.song
    fromName = ''
    if (!o?.id) return
    let live = true
    const set = (n) => { if (live) fromName = n || '' }
    if (o.view === 'album') {
      if (song?.albumId === o.id && song.album) set(song.album)
      else cached('album:' + o.id, () => Music.Album(o.id)).then((v) => set(v?.album?.name)).catch(() => {})
    } else if (o.view === 'playlist') {
      playlists().then((l) => set(l.find((p) => p.id === o.id)?.name)).catch(() => {})
    } else if (o.view === 'artist') {
      cached('artist:' + o.id, () => Music.Artist(o.id)).then((v) => set(v?.artist?.name)).catch(() => {})
    }
    return () => (live = false)
  })

  // The three parts, each row with its index in the queue (edits and drops use those).
  const rows = $derived(items.map((it, i) => ({ it, i })))
  const current = $derived(index >= 0 ? rows.slice(index, index + 1) : [])
  const next = $derived(rows.slice(index + 1))
  const played = $derived(index > 0 ? rows.slice(0, index).reverse() : [])
  // Long queues (a playlist of thousands) show the first rows of each part and a button for more, so the panel
  // stays quick to draw; most recent history first.
  const STEP = 150
  let nextLimit = $state(STEP)
  let playedLimit = $state(STEP / 3)

  // Keyboard focus that should land on a row once the queue has been fetched again after an edit (a moved row is
  // re-inserted, a removed one is gone, and either takes focus away).
  let list = $state()
  let refocus = null
  const focusRow = (uid) => {
    const el = list?.querySelector(`[data-uid="${uid}"]`)
    el?.focus()
    el?.scrollIntoView({ block: 'nearest' })
  }
  $effect(() => {
    const rev = music.queue.revision
    if (refocus && rev !== refocus.rev) {
      const uid = refocus.uid
      refocus = null
      tick().then(() => (uid == null ? list?.focus() : focusRow(uid)))
    }
  })
  function keepFocus(uid) {
    refocus = { uid, rev: music.queue.revision }
  }

  // Only Next up is reordered; the song playing and History (shown newest first) stay as they are.
  const movable = (i) => i > index

  // Dragging: the queue index taken, and the gap it would drop into ("before queue index g").
  let dragFrom = $state(-1)
  let gap = $state(-1)

  function dragStart(e, i) {
    dragFrom = i
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', String(i))
  }
  function dragOver(e, i) {
    if (dragFrom < 0 || !movable(i)) return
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
    if (!(await attempt(() => player.move(uid, to), "Couldn't move that song."))) {
      refocus = null
      if (focus) focusRow(uid)
    }
  }

  // Removing moves the focus to the row shown after it (or before it when it was the last shown).
  async function remove(i, focus) {
    const it = items[i]
    if (!it) return
    if (focus) {
      const order = [...current, ...next, ...played].map((r) => r.it.uid)
      const k = order.indexOf(it.uid)
      keepFocus(order[k + 1] ?? order[k - 1] ?? null)
    }
    if (!(await attempt(() => player.remove(it.uid), "Couldn't remove that song."))) {
      refocus = null
      if (focus) focusRow(it.uid)
    }
  }

  const jump = (it) => attempt(() => player.jumpTo(it.uid), "Couldn't play that song.")

  function rowKey(e, it, i) {
    if (e.target !== e.currentTarget) return
    if (e.key === 'Enter') { e.preventDefault(); jump(it) }
    else if (e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
      // Taken here either way, so Alt+arrow never moves the focus instead.
      e.preventDefault()
      e.stopPropagation()
      const to = e.key === 'ArrowUp' ? i - 1 : i + 1
      if (movable(i) && movable(to) && to < items.length) move(it.uid, to)
    }
    else if (e.key === 'Delete' || e.key === 'Backspace') { e.preventDefault(); remove(i, true) }
  }

</script>

{#snippet row(r)}
  {@const isCurrent = r.i === index}
  <ListRow
    title={r.it.song.title || 'Untitled'}
    subtitle={r.it.song.artist}
    meta={r.it.song.duration ? formatTime(r.it.song.duration) : ''}
    onclick={() => jump(r.it)}
    onkeydown={(e) => rowKey(e, r.it, r.i)}
    draggable={movable(r.i) ? 'true' : 'false'}
    ondragstart={(e) => dragStart(e, r.i)}
    ondragover={(e) => dragOver(e, r.i)}
    ondragend={dragEnd}
    data-uid={r.it.uid}
    data-current={isCurrent || undefined}
    data-played={r.i < index || undefined}
    data-dragging={r.i === dragFrom || undefined}
    data-gap={dragFrom < 0 ? undefined : gap === r.i ? 'before' : gap === r.i + 1 && r.i === items.length - 1 ? 'after' : undefined}
  >
    {#snippet leading()}
      <CoverPlaying id={r.it.song.coverArt} size={40} state={isCurrent ? (playing ? 'Playing' : 'Paused') : ''} />
    {/snippet}
    {#snippet trailing()}
      <IconButton icon={X} label="Remove from the queue" size="sm" tabindex="-1" onclick={(e) => { e.stopPropagation(); remove(r.i, false) }} />
    {/snippet}
  </ListRow>
{/snippet}

<div class="queue-pane">
  <div class="scroll gk-scroll">
    {#if items.length}
      <div
        class="rows"
        role="listbox"
        tabindex="0"
        aria-label="Queue"
        bind:this={list}
        use:listNav={{ select: false }}
        ondragover={(e) => dragFrom >= 0 && e.preventDefault()}
        ondrop={drop}
      >
        {#if current.length}
          <p class="heading" role="presentation">Now playing{#if fromName}<span class="from">{` · From ${fromName}`}</span>{/if}</p>
          {#each current as r (r.it.uid)}{@render row(r)}{/each}
        {/if}
        {#if next.length}
          <p class="heading" role="presentation">Up next<span class="count">{` · ${plural(next.length, 'song')}${upNext ? ` · ${longDuration(upNext)}` : ''}`}</span></p>
          {#each next.slice(0, nextLimit) as r (r.it.uid)}{@render row(r)}{/each}
          {#if next.length > nextLimit}
            <button type="button" class="more" onclick={() => (nextLimit += STEP * 2)}>Show {Math.min(STEP * 2, next.length - nextLimit)} more of {next.length - nextLimit}</button>
          {/if}
        {/if}
        {#if played.length}
          <p class="heading" role="presentation">History</p>
          {#each played.slice(0, playedLimit) as r (r.it.uid)}{@render row(r)}{/each}
          {#if played.length > playedLimit}
            <button type="button" class="more" onclick={() => (playedLimit += STEP)}>Show {Math.min(STEP, played.length - playedLimit)} more of {played.length - playedLimit}</button>
          {/if}
        {/if}
      </div>
    {:else}
      <Empty icon={ListOrdered} title="The queue is empty" text="Play an album or use “Add to queue” on a song." />
    {/if}
  </div>
</div>

<style>
  .queue-pane { height: 100%; display: flex; flex-direction: column; min-height: 0; }
  .scroll { flex: 1; min-height: 0; padding: 0 var(--space-4) var(--space-6); display: flex; flex-direction: column; }
  .rows { display: flex; flex-direction: column; gap: 1px; outline: none; }
  .heading {
    margin: var(--space-7) var(--space-4) var(--space-3); font-size: var(--text-md); font-weight: var(--weight-semibold); color: var(--text);
    white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
  }
  .heading:first-child { margin-top: var(--space-4); }
  .from { color: var(--text); }
  .count { font-weight: var(--weight-regular); color: var(--text-2); }
  .more {
    align-self: flex-start; margin: var(--space-3) var(--space-4); padding: var(--space-2) var(--space-4); border: none;
    border-radius: var(--radius-sm); background: var(--fill); color: var(--text); font-size: var(--text-sm);
  }
  .more:hover { background: color-mix(in srgb, var(--fill) 100%, var(--text) 8%); }
  .rows :global(.gk-list-row) { min-height: 54px; padding-top: var(--space-2); padding-bottom: var(--space-2); }
  .rows :global(.gk-list-row .title) { font-size: var(--text-base); }
  .rows :global([data-current] .title) { color: var(--accent-text); }
  /* Played songs: dimmer text and artwork, still readable (--text-2 is at least 4.5:1). */
  .rows :global([data-played] .title) { color: var(--text-2); }
  .rows :global([data-played] .cover) { opacity: 0.6; }
  .rows :global([data-dragging]) { opacity: 0.35; }
  .rows :global([data-gap='before']) { box-shadow: inset 0 2px 0 var(--accent); }
  .rows :global([data-gap='after']) { box-shadow: inset 0 -2px 0 var(--accent); }
  .rows :global(.gk-list-row .gk-icon-button) { opacity: 0; }
  .rows :global(.gk-list-row:hover .gk-icon-button), .rows :global(.gk-list-row:focus-visible .gk-icon-button), .rows :global(.gk-list-row .gk-icon-button:focus-visible) { opacity: 1; }
</style>
