<!--
  A list of songs, drawn a screenful at a time (VirtualList), so thousands of rows scroll smoothly. Each row: the
  number (a play button on hover, a playing mark on the song playing) or the cover, title and artist, the album on
  wide lists, like, length, a status slot (the download state, DownloadMark; a `status` snippet replaces it) and
  the ⋯ menu.
  Click chooses a row; double-click, Enter or the hover button plays from it; right-click, ⋯, the menu key or
  Shift+F10 opens its menu. ↑/↓, Home/End and Page Up/Down move between rows.
  numbers: 'track' (album pages) | 'index' | 'cover'
  onliked(song, on): after a like change the server took (Liked removes unliked rows).
  onend(): the end is near (load more). playLimit: how many songs from the one played go to the queue (the Songs
  view caps it, so playing from a library of 50,000 songs doesn't send them all).
-->
<script>
  import { tick } from 'svelte'
  import { IconButton, Menu, formatTime, toast } from '@goobkit/ui'
  import Ellipsis from '@lucide/svelte/icons/ellipsis'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import Play from '@lucide/svelte/icons/play'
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
    songs = [], numbers = 'index', label = 'Songs', inAlbum = false, showAlbum = !inAlbum, onliked = undefined,
    onend = undefined, playLimit = Infinity, status = undefined,
  } = $props()

  const ROW = 52

  let list = $state()
  let box = $state()
  let start = $state(0)
  let end = $state(0)
  // The row the keys are on, and whether the user chose it (a chosen row is shown selected).
  let cursor = $state(0)
  let chosen = $state(false)
  $effect(() => { if (cursor >= songs.length) cursor = Math.max(0, songs.length - 1) })

  const currentId = $derived(music.np.song?.id)
  const playing = $derived(music.np.playback === 'playing' || music.np.playback === 'buffering')

  async function play(i) {
    if (i < 0 || !songs[i]) return
    try {
      if (playLimit < songs.length) await player.playSongs(songs.slice(i, i + playLimit), 0)
      else await player.playSongs(songs, i)
    } catch (e) {
      toast(errorText(e, "Couldn't play that song."), { tone: 'error' })
    }
  }

  let menu = $state({ open: false, anchor: null, i: -1 })
  let adding = $state({ open: false, songs: [] })
  const addTo = (s) => (adding = { open: true, songs: s })

  const items = $derived.by(() => {
    const s = songs[menu.i]
    return s ? songItems(s, { play: () => play(menu.i), inAlbum, addTo, onliked }) : []
  })

  function showMenu(i, anchor) {
    cursor = i
    chosen = true
    menu = { open: true, anchor, i }
  }

  async function focusRow(i) {
    cursor = Math.max(0, Math.min(songs.length - 1, i))
    chosen = true
    list?.scrollToIndex(cursor)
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
    const to = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: songs.length - 1, PageDown: i + page, PageUp: i - page }[e.key]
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

<div
  class="songs"
  class:covers={numbers === 'cover'}
  class:album={showAlbum}
  class:nostatus={!status && !downloadsOn()}
  role="listbox"
  aria-label={label}
  tabindex={rowShown ? -1 : 0}
  bind:this={box}
  onkeydown={key}
>
  <VirtualList bind:this={list} bind:start bind:end items={songs} rowHeight={ROW} {onend} key={(s, i) => s.id + ':' + i}>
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
        aria-setsize={songs.length}
        tabindex={i === cursor ? 0 : -1}
        data-index={i}
        onclick={() => { cursor = i; chosen = true }}
        ondblclick={() => play(i)}
        oncontextmenu={(e) => { e.preventDefault(); showMenu(i, { x: e.clientX, y: e.clientY }) }}
      >
        <div class="lead">
          {#if numbers === 'cover'}
            <Cover id={s.coverArt} size={36} px={80} />
          {:else}
            <span class="num">{numbers === 'track' ? s.track || '' : i + 1}</span>
          {/if}
          {#if current}
            <span class="mark" aria-hidden="true"><AudioLines size={15} strokeWidth={2.25} /></span>
            <span class="gk-visually-hidden">{playing ? 'Playing' : 'Paused'}</span>
          {/if}
          <span class="hover-play">
            <IconButton icon={Play} label="Play" size="sm" tabindex={-1} onclick={(e) => { e.stopPropagation(); play(i) }} ondblclick={(e) => e.stopPropagation()} />
          </span>
        </div>
        <div class="main">
          <span class="title">{s.title || 'Untitled'}</span>
          {#if s.artist}
            <span class="sub">
              {#if s.artistId}<button type="button" class="link" tabindex="-1" onclick={(e) => link(e, { view: 'artist', id: s.artistId, title: s.artist })}>{s.artist}</button>{:else}{s.artist}{/if}
            </span>
          {/if}
        </div>
        {#if showAlbum}
          <div class="albumcol">
            {#if s.albumId}<button type="button" class="link" tabindex="-1" onclick={(e) => link(e, { view: 'album', id: s.albumId, title: s.album })}>{s.album}</button>{:else}{s.album || ''}{/if}
          </div>
        {/if}
        <span class="like" class:on={isLiked(s)}><LikeButton song={s} size="sm" onchange={onliked} /></span>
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
<Menu bind:open={menu.open} anchor={menu.anchor} {items} label="Song" />
<AddToPlaylist bind:open={adding.open} songs={adding.songs} />

<style>
  .songs { container-type: inline-size; outline: none; border-radius: var(--radius-lg); }
  .songs:focus-visible { box-shadow: 0 0 0 2px var(--accent); }
  .row {
    height: 52px; box-sizing: border-box; display: grid; align-items: center; gap: var(--space-4);
    grid-template-columns: 32px minmax(0, 1fr) auto 44px auto auto;
    padding: 0 var(--space-3) 0 var(--space-4); border-radius: var(--radius-md); outline-offset: -2px;
  }
  .album .row { grid-template-columns: 32px minmax(0, 1.4fr) minmax(0, 1fr) auto 44px auto auto; }
  .covers .row { grid-template-columns: 36px minmax(0, 1fr) auto 44px auto auto; padding-left: var(--space-3); }
  .covers.album .row { grid-template-columns: 36px minmax(0, 1.4fr) minmax(0, 1fr) auto 44px auto auto; }
  /* Narrow lists: no album column. */
  @container (max-width: 560px) {
    .album .row { grid-template-columns: 32px minmax(0, 1fr) auto 44px auto auto; }
    .covers.album .row { grid-template-columns: 36px minmax(0, 1fr) auto 44px auto auto; }
    .albumcol { display: none; }
  }
  .row:hover { background: var(--hover); }
  .row.selected { background: color-mix(in srgb, var(--accent) 16%, transparent); }

  .lead { position: relative; height: 36px; display: grid; place-items: center; }
  .num { font-size: var(--text-md); color: var(--text-2); font-variant-numeric: tabular-nums; }
  .mark {
    position: absolute; inset: 0; display: grid; place-items: center; color: var(--accent-text);
  }
  .current .num { visibility: hidden; }
  /* On a cover the mark sits on a small accent disc, so it shows on any artwork. */
  .covers .mark { inset: auto; width: 24px; height: 24px; border-radius: var(--radius-full); background: var(--accent); color: var(--on-accent); box-shadow: var(--shadow-sm); }
  .hover-play { position: absolute; inset: 0; display: grid; place-items: center; opacity: 0; }
  .covers .hover-play :global(.gk-icon-button) { background: color-mix(in srgb, var(--bg) 80%, transparent); color: var(--text); }
  .row:hover .hover-play { opacity: 1; }
  .row:hover .num, .row:hover .mark { visibility: hidden; }

  .main { min-width: 0; display: flex; flex-direction: column; gap: 1px; }
  .title, .sub, .albumcol { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .title { font-size: var(--text-base); font-weight: var(--weight-medium); }
  .current .title { color: var(--accent-text); }
  .sub, .albumcol { font-size: var(--text-md); color: var(--text-2); }
  .link { border: none; background: none; padding: 0; color: inherit; font: inherit; text-align: left; max-width: 100%; overflow: hidden; text-overflow: ellipsis; }
  .link:hover { text-decoration: underline; color: var(--text); }
  .time { font-size: var(--text-md); color: var(--text-2); font-variant-numeric: tabular-nums; text-align: right; }
  /* the status slot keeps its width when a row has nothing in it, so the columns line up */
  .status { display: grid; place-items: center; width: 18px; color: var(--text-2); }
  .nostatus .status { display: none; }
  /* Like and ⋯ stay out of the way until the row is pointed at or chosen; a liked song keeps its heart. */
  .like, .more { opacity: 0; display: grid; place-items: center; }
  .like.on, .row:hover .like, .row:hover .more, .row.selected .like, .row.selected .more,
  .row:focus-visible .like, .row:focus-visible .more, .more:has(:global([aria-expanded='true'])) { opacity: 1; }
  .like.on :global(.gk-icon-button) { color: var(--accent-text); }
</style>
