<!--
  A table of songs, drawn a screenful at a time (VirtualList), so thousands of rows scroll smoothly. Above the rows
  a sticky header names the columns (#, Title, Album, a clock for the length); with `sortable` a click on a column
  sorts by it (again: the other way; a third time, or #: the list's own order), sorted in the page. Each row: the
  number (a play glyph on hover, a playing or paused glyph on the song playing), the cover (`covers`), title and
  artist with the heart beside the title (shown for liked songs, on hover for the rest), the album on wide lists,
  the length, a status slot (the download state, DownloadMark; a `status` snippet replaces it) and the ⋯ menu.
  Rows are separated by hairlines; the song playing is highlighted.
  Click chooses a row; double-click, Enter or the hover button plays from it; right-click, ⋯, the menu key or
  Shift+F10 opens its menu. ↑/↓, Home/End and Page Up/Down move between rows.
  numbers: 'track' (album pages) | 'index' | 'cover' (the same as 'index' with covers)
  header: false leaves the column names out (short lists inside other pages).
  onliked(song, on): after a like change the server took (Liked removes unliked rows).
  onend(): the end is near (load more). playLimit: how many songs from the one played go to the queue (the Songs
  view caps it, so playing from a library of 50,000 songs doesn't send them all).
-->
<script>
  import { tick } from 'svelte'
  import { IconButton, Menu, formatTime, toast, tooltip } from '@goobkit/ui'
  import Ellipsis from '@lucide/svelte/icons/ellipsis'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import Play from '@lucide/svelte/icons/play'
  import Pause from '@lucide/svelte/icons/pause'
  import Clock from '@lucide/svelte/icons/clock-3'
  import ChevronUp from '@lucide/svelte/icons/chevron-up'
  import ChevronDown from '@lucide/svelte/icons/chevron-down'
  import VirtualList from './VirtualList.svelte'
  import Cover from './Cover.svelte'
  import LikeButton from './LikeButton.svelte'
  import DownloadMark from './DownloadMark.svelte'
  import { downloadsOn } from '../lib/downloads.svelte.js'
  import AddToPlaylist from './AddToPlaylist.svelte'
  import { music, player } from '../lib/music.svelte.js'
  import { isLiked } from '../lib/library.svelte.js'
  import { navigate } from '../lib/nav.svelte.js'
  import { songItems } from '../lib/menus.js'
  import { errorText } from '../lib/util.js'

  let {
    songs = [], numbers = 'index', covers = numbers === 'cover', label = 'Songs', inAlbum = false, showAlbum = !inAlbum,
    onliked = undefined, onend = undefined, playLimit = Infinity, status = undefined, sortable = false, header = true,
  } = $props()

  const ROW = 56

  // Sorting, in the page: the order of `songs` by a column, or their own order. `list` is what is shown and played.
  let sort = $state({ key: '', dir: 1 })
  const collator = new Intl.Collator(undefined, { sensitivity: 'base', numeric: true })
  const fields = { title: (s) => s.title || '', album: (s) => s.album || '', time: (s) => s.duration || 0 }
  const order = $derived.by(() => {
    const idx = songs.map((_, i) => i)
    const get = fields[sort.key]
    if (!get) return idx
    return idx.sort((a, b) => {
      const x = get(songs[a]), y = get(songs[b])
      const c = typeof x === 'number' ? x - y : collator.compare(x, y)
      return c * sort.dir || a - b
    })
  })
  const list = $derived(sort.key ? order.map((i) => songs[i]) : songs)
  function sortBy(key) {
    if (!sortable) return
    if (!key || (sort.key === key && sort.dir < 0)) sort = { key: '', dir: 1 }
    else sort = { key, dir: sort.key === key ? -1 : 1 }
  }
  const sortLabel = (key, text) => (sort.key === key ? `${text}, sorted ${sort.dir > 0 ? 'ascending' : 'descending'}` : `Sort by ${text}`)

  let vlist = $state()
  let box = $state()
  let start = $state(0)
  let end = $state(0)
  // The row the keys are on, and whether the user chose it (a chosen row is shown selected).
  let cursor = $state(0)
  let chosen = $state(false)
  $effect(() => { if (cursor >= list.length) cursor = Math.max(0, list.length - 1) })

  const currentId = $derived(music.np.song?.id)
  const playing = $derived(music.np.playback === 'playing' || music.np.playback === 'buffering')

  async function play(i) {
    if (i < 0 || !list[i]) return
    try {
      if (playLimit < list.length) await player.playSongs(list.slice(i, i + playLimit), 0)
      else await player.playSongs(list, i)
    } catch (e) {
      toast(errorText(e, "Couldn't play that song."), { tone: 'error' })
    }
  }

  let menu = $state({ open: false, anchor: null, i: -1 })
  let adding = $state({ open: false, songs: [] })
  const addTo = (s) => (adding = { open: true, songs: s })

  const items = $derived.by(() => {
    const s = list[menu.i]
    return s ? songItems(s, { play: () => play(menu.i), inAlbum, addTo, onliked }) : []
  })

  function showMenu(i, anchor) {
    cursor = i
    chosen = true
    menu = { open: true, anchor, i }
  }

  async function focusRow(i) {
    cursor = Math.max(0, Math.min(list.length - 1, i))
    chosen = true
    vlist?.scrollToIndex(cursor)
    await tick()
    box?.querySelector(`[data-index="${cursor}"]`)?.focus({ preventScroll: true })
  }

  function key(e) {
    if (e.target === box) {
      // The list itself has focus (its row was scrolled away): hand it to the row.
      if (['ArrowDown', 'ArrowUp', 'Enter', ' '].includes(e.key)) { e.preventDefault(); focusRow(cursor) }
      return
    }
    const i = Number(e.target.dataset?.index ?? -1)
    if (i < 0) return
    const page = Math.max(1, Math.floor((box.closest('.gk-scroll')?.clientHeight ?? 500) / ROW) - 1)
    const to = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: list.length - 1, PageDown: i + page, PageUp: i - page }[e.key]
    if (to !== undefined) { e.preventDefault(); focusRow(to) }
    else if (e.key === 'Enter') { e.preventDefault(); play(i) }
    else if (e.key === ' ') { e.preventDefault(); cursor = i; chosen = true }
    else if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
      e.preventDefault()
      showMenu(i, e.target.getBoundingClientRect())
    }
  }

  // Tab reaches the list once: on the row the keys are on when it is drawn, else on the list.
  const rowShown = $derived(cursor >= start && cursor < end)
  const link = (e, route) => { e.stopPropagation(); navigate(route) }
</script>

{#snippet sortHead(key, text)}
  {#if sortable}
    <button type="button" class="sort" class:on={sort.key === key} aria-label={sortLabel(key, text)} onclick={() => sortBy(key)}>
      <span>{text}</span>
      {#if sort.key === key}{#if sort.dir > 0}<ChevronUp size={13} strokeWidth={2.25} aria-hidden="true" />{:else}<ChevronDown size={13} strokeWidth={2.25} aria-hidden="true" />{/if}{/if}
    </button>
  {:else}<span>{text}</span>{/if}
{/snippet}

<div class="table" class:covers class:album={showAlbum} class:nostatus={!status && !downloadsOn()}>
  {#if header}
    <div class="head" role="presentation">
      <span class="lead">
        {#if sortable}<button type="button" class="sort num-head" class:on={!sort.key} aria-label="The list's own order" use:tooltip={"The list's own order"} onclick={() => sortBy('')}>#</button>{:else}#{/if}
      </span>
      <span class="cell">{@render sortHead('title', 'Title')}</span>
      {#if showAlbum}<span class="cell albumcol">{@render sortHead('album', 'Album')}</span>{/if}
      <span class="cell timecol">
        {#if sortable}
          <button type="button" class="sort" class:on={sort.key === 'time'} aria-label={sortLabel('time', 'Length')} use:tooltip={'Length'} onclick={() => sortBy('time')}>
            {#if sort.key === 'time'}{#if sort.dir > 0}<ChevronUp size={13} strokeWidth={2.25} aria-hidden="true" />{:else}<ChevronDown size={13} strokeWidth={2.25} aria-hidden="true" />{/if}{/if}
            <Clock size={15} strokeWidth={2} aria-hidden="true" />
          </button>
        {:else}<span class="clock" use:tooltip={'Length'}><Clock size={15} strokeWidth={2} aria-label="Length" /></span>{/if}
      </span>
      <span></span>
      <span></span>
    </div>
  {/if}
  <div
    class="songs"
    role="listbox"
    aria-label={label}
    tabindex={rowShown ? -1 : 0}
    bind:this={box}
    onkeydown={key}
  >
    <VirtualList bind:this={vlist} bind:start bind:end items={list} rowHeight={ROW} {onend} key={(s, i) => s.id + ':' + i}>
      {#snippet row(s, i)}
        {@const current = s.id === currentId}
        <!-- svelte-ignore a11y_click_events_have_key_events (the list takes the keys) -->
        <div
          class="row"
          class:selected={chosen && i === cursor}
          class:current
          role="option"
          aria-selected={chosen && i === cursor}
          aria-posinset={i + 1}
          aria-setsize={list.length}
          tabindex={i === cursor ? 0 : -1}
          data-index={i}
          onclick={() => { cursor = i; chosen = true }}
          ondblclick={() => play(i)}
          oncontextmenu={(e) => { e.preventDefault(); showMenu(i, { x: e.clientX, y: e.clientY }) }}
        >
          <div class="lead">
            {#if current}
              <span class="mark" aria-hidden="true">{#if playing}<AudioLines size={16} strokeWidth={2.25} />{:else}<Pause size={14} strokeWidth={2.5} />{/if}</span>
              <span class="gk-visually-hidden">{playing ? 'Playing' : 'Paused'}</span>
            {:else}
              <span class="num">{numbers === 'track' ? s.track || '' : (sort.key ? order[i] : i) + 1}</span>
            {/if}
            <span class="hover-play">
              {#if current && playing}
                <IconButton icon={Pause} label="Pause" size="sm" tabindex={-1} onclick={(e) => { e.stopPropagation(); player.toggle() }} ondblclick={(e) => e.stopPropagation()} />
              {:else}
                <IconButton icon={Play} label="Play" size="sm" tabindex={-1} onclick={(e) => { e.stopPropagation(); current ? player.toggle() : play(i) }} ondblclick={(e) => e.stopPropagation()} />
              {/if}
            </span>
          </div>
          <div class="main">
            {#if covers}<Cover id={s.coverArt} size={40} px={80} radius="var(--radius-sm)" />{/if}
            <div class="words">
              <span class="titleline">
                <span class="title">{s.title || 'Untitled'}</span>
                <span class="like" class:on={isLiked(s)}><LikeButton song={s} size="sm" onchange={onliked} /></span>
              </span>
              {#if s.artist && !(inAlbum && !covers && s.artist === s.albumArtist)}
                <span class="sub">
                  {#if s.artistId}<button type="button" class="link" tabindex="-1" onclick={(e) => link(e, { view: 'artist', id: s.artistId, title: s.artist })}>{s.artist}</button>{:else}{s.artist}{/if}
                </span>
              {/if}
            </div>
          </div>
          {#if showAlbum}
            <div class="albumcol">
              {#if s.albumId}<button type="button" class="link" tabindex="-1" onclick={(e) => link(e, { view: 'album', id: s.albumId, title: s.album })}>{s.album}</button>{:else}{s.album || ''}{/if}
            </div>
          {/if}
          <span class="time">{s.duration ? formatTime(s.duration) : ''}</span>
          <span class="status">{#if status}{@render status(s)}{:else}<DownloadMark song={s} />{/if}</span>
          <span class="more">
            <IconButton
              icon={Ellipsis}
              label="More"
              size="sm"
              tabindex={-1}
              aria-haspopup="menu"
              onclick={(e) => { e.stopPropagation(); showMenu(i, e.currentTarget.getBoundingClientRect()) }}
              ondblclick={(e) => e.stopPropagation()}
            />
          </span>
        </div>
      {/snippet}
    </VirtualList>
  </div>
</div>
<Menu bind:open={menu.open} anchor={menu.anchor} {items} label="Song" />
<AddToPlaylist bind:open={adding.open} songs={adding.songs} />

<style>
  /* Columns, shared by the header and the rows: number, title (with the cover), album, length, status, ⋯.
     Rows run the card's full width; their padding lines the columns up with the page header's text. */
  .table {
    --cols: 40px minmax(0, 1fr) 56px 18px 28px;
    --pad: calc(var(--content-pad, var(--space-7)) - var(--space-3));
    container-type: inline-size;
  }
  .table.album { --cols: 40px minmax(0, 1.5fr) minmax(0, 1fr) 56px 18px 28px; }
  .table.nostatus { --cols: 40px minmax(0, 1fr) 56px 0 28px; }
  .table.album.nostatus { --cols: 40px minmax(0, 1.5fr) minmax(0, 1fr) 56px 0 28px; }
  /* Narrow lists: no album column. */
  @container (max-width: 560px) {
    .table.album { --cols: 40px minmax(0, 1fr) 56px 18px 28px; }
    .table.album.nostatus { --cols: 40px minmax(0, 1fr) 56px 0 28px; }
    .albumcol { display: none; }
  }

  .head, .row { display: grid; grid-template-columns: var(--cols); align-items: center; gap: var(--space-5); padding: 0 var(--pad); }
  .head {
    position: sticky; top: 0; z-index: 2; height: 40px; background: var(--bg);
    box-shadow: inset 0 -1px 0 var(--separator), inset 0 1px 0 var(--separator);
    font-size: var(--text-md); color: var(--text-2);
  }
  .head .lead { display: grid; place-items: center; }
  .cell { min-width: 0; display: flex; }
  .timecol { justify-content: flex-end; }
  .clock { display: grid; }
  .sort {
    display: inline-flex; align-items: center; gap: var(--space-2); max-width: 100%; border: none; background: none;
    padding: var(--space-1) var(--space-3); margin: 0 calc(-1 * var(--space-3)); border-radius: var(--radius-sm);
    font: inherit; color: inherit; white-space: nowrap;
  }
  .sort:hover { background: var(--hover); color: var(--text); }
  .sort.on { color: var(--text); }
  .num-head { margin: 0; padding: var(--space-1) var(--space-3); }

  .songs { outline: none; }
  .songs:focus-visible { box-shadow: inset 0 0 0 2px var(--accent); }
  .row {
    height: 56px; box-sizing: border-box; outline-offset: -2px;
    border-bottom: 1px solid color-mix(in srgb, var(--separator) 70%, transparent);
  }
  .row:hover { background: var(--hover); }
  .row.current { background: color-mix(in srgb, var(--text) 7%, transparent); }
  .row.selected { background: color-mix(in srgb, var(--accent) 16%, transparent); }

  .lead { position: relative; height: 36px; display: grid; place-items: center; }
  .num { font-size: var(--text-base); color: var(--text-2); font-variant-numeric: tabular-nums; }
  .mark { display: grid; place-items: center; color: var(--accent-text); }
  .hover-play { position: absolute; inset: 0; display: grid; place-items: center; opacity: 0; }
  .hover-play :global(.gk-icon-button) { color: var(--text); }
  .row:hover .hover-play { opacity: 1; }
  .row:hover .num, .row:hover .mark { visibility: hidden; }

  .main { min-width: 0; display: flex; align-items: center; gap: var(--space-5); }
  .words { min-width: 0; display: flex; flex-direction: column; gap: 1px; }
  .titleline { display: flex; align-items: center; gap: var(--space-3); min-width: 0; }
  .title, .sub, .albumcol { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .title { font-size: var(--text-base); font-weight: var(--weight-medium); min-width: 0; }
  .current .title { color: var(--accent-text); }
  .sub, .albumcol { font-size: var(--text-md); color: var(--text-2); }
  .link { border: none; background: none; padding: 0; color: inherit; font: inherit; text-align: left; max-width: 100%; overflow: hidden; text-overflow: ellipsis; }
  .link:hover { text-decoration: underline; color: var(--text); }
  .time { font-size: var(--text-md); color: var(--text-2); font-variant-numeric: tabular-nums; text-align: right; }
  /* the status slot keeps its width when a row has nothing in it, so the columns line up */
  .status { display: grid; place-items: center; width: 18px; color: var(--text-2); }
  .nostatus .status { display: none; }
  /* The heart beside the title: kept for liked songs; for the rest, and ⋯, shown when the row is pointed at or chosen. */
  .like, .more { opacity: 0; display: grid; place-items: center; flex: none; }
  .like.on, .row:hover .like, .row:hover .more, .row.selected .like, .row.selected .more,
  .row:focus-visible .like, .row:focus-visible .more, .more:has(:global([aria-expanded='true'])) { opacity: 1; }
  .like.on :global(.gk-icon-button) { color: var(--accent-text); }
</style>
