<!--
  Artists, as a long list of rows (round picture, name, album count; drawn a screenful at a time) or, with `row`,
  as round tiles on one line that scrolls sideways (similar artists, liked artists). A click opens the artist.
  In the list ↑/↓, Home/End and Page Up/Down move between rows; Enter opens.
-->
<script>
  import { tick } from 'svelte'
  import Cover from './Cover.svelte'
  import VirtualList from './VirtualList.svelte'
  import { navigate } from '../lib/nav.svelte.js'
  import { plural } from '../lib/util.js'

  let { artists = [], label = 'Artists', row = false, scroller = $bindable() } = $props()

  const ROW = 56
  const open = (a) => navigate({ view: 'artist', id: a.id, title: a.name })

  let list = $state()
  let box = $state()
  let cursor = $state(0)
  let start = $state(0)
  let end = $state(0)
  $effect(() => { if (cursor >= artists.length) cursor = Math.max(0, artists.length - 1) })

  async function focusRow(i) {
    cursor = Math.max(0, Math.min(artists.length - 1, i))
    list?.scrollToIndex(cursor)
    await tick()
    box?.querySelector(`[data-index="${cursor}"]`)?.focus({ preventScroll: true })
  }
  function key(e) {
    if (e.target === box) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); focusRow(cursor) }
      return
    }
    const i = Number(e.target.dataset?.index ?? -1)
    if (i < 0) return
    const page = Math.max(1, Math.floor((box.closest('.gk-scroll')?.clientHeight ?? 500) / ROW) - 1)
    const to = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: artists.length - 1, PageDown: i + page, PageUp: i - page }[e.key]
    if (to !== undefined) { e.preventDefault(); focusRow(to) }
  }
</script>

{#if row}
  <ul class="tiles" aria-label={label} bind:this={scroller}>
    {#each artists as a (a.id)}
      <li>
        <button type="button" class="tile" onclick={() => open(a)}>
          <Cover id={a.coverArt} size="100%" px={300} round kind="artist" />
          <span class="name">{a.name || 'Unknown artist'}</span>
        </button>
      </li>
    {/each}
  </ul>
{:else}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_no_noninteractive_tabindex (the arrow keys move between the row buttons; the list takes Tab only while its row is scrolled away) -->
  <div class="list" role="list" aria-label={label} bind:this={box} tabindex={cursor >= start && cursor < end ? -1 : 0} onkeydown={key}>
    <VirtualList bind:this={list} bind:start bind:end items={artists} rowHeight={ROW} key={(a) => a.id}>
      {#snippet row(a, i)}
        <div role="listitem">
          <button type="button" class="row" data-index={i} tabindex={i === cursor ? 0 : -1} onclick={() => open(a)} onfocus={() => (cursor = i)}>
            <Cover id={a.coverArt} size={40} px={80} round kind="artist" />
            <span class="text">
              <span class="name">{a.name || 'Unknown artist'}</span>
              {#if a.albumCount}<span class="sub">{plural(a.albumCount, 'album')}</span>{/if}
            </span>
          </button>
        </div>
      {/snippet}
    </VirtualList>
  </div>
{/if}

<style>
  .list { outline: none; border-radius: var(--radius-lg); }
  .list:focus-visible { box-shadow: 0 0 0 2px var(--accent); }
  .row {
    width: 100%; height: 56px; display: flex; align-items: center; gap: var(--space-5); padding: 0 var(--space-4);
    border: none; background: none; text-align: left; border-radius: var(--radius-md); outline-offset: -2px;
  }
  .row:hover { background: var(--hover); }
  .text { min-width: 0; display: flex; flex-direction: column; gap: 1px; }
  .name, .sub { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .name { font-size: var(--text-base); font-weight: var(--weight-medium); }
  .sub { font-size: var(--text-md); color: var(--text-2); }

  .tiles {
    list-style: none; margin: 0; display: grid; grid-auto-flow: column; grid-auto-columns: clamp(112px, 13cqw, 148px);
    gap: var(--space-5); overflow-x: auto; scrollbar-width: none; scroll-snap-type: x proximity;
    padding: var(--space-2) var(--content-pad, var(--space-7)); scroll-padding: 0 var(--content-pad, var(--space-7));
  }
  .tiles::-webkit-scrollbar { display: none; }
  .tiles li { scroll-snap-align: start; min-width: 0; }
  .tile {
    width: 100%; display: flex; flex-direction: column; align-items: center; gap: var(--space-4); padding: var(--space-3);
    border: none; background: none; border-radius: var(--radius-lg);
  }
  .tile:hover { background: var(--hover); }
  .tile .name { max-width: 100%; font-size: var(--text-md); text-align: center; }
</style>
