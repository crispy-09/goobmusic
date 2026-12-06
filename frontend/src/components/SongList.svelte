<!--
  A list of songs: number (or artwork), title, artist, length. Click selects, double-click or Enter plays from that
  song, the ⋯ button or a right-click opens the song's menu (play next, add to queue, like, go to the album).
  numbers: 'track' (album pages) | 'index' | 'cover' (artwork instead of a number)
  onliked(song, on): after a like or unlike the server took (the Liked pane removes unliked rows).
-->
<script>
  import { ListRow, IconButton, Menu, listNav, formatTime, toast } from '@goobkit/ui'
  import Ellipsis from '@lucide/svelte/icons/ellipsis'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import Heart from '@lucide/svelte/icons/heart'
  import HeartOff from '@lucide/svelte/icons/heart-off'
  import ListStart from '@lucide/svelte/icons/list-start'
  import ListEnd from '@lucide/svelte/icons/list-end'
  import Play from '@lucide/svelte/icons/play'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import CoverPlaying from './CoverPlaying.svelte'
  import { music, player, enqueue } from '../lib/music.svelte.js'
  import { isLiked, setLiked } from '../lib/library.svelte.js'
  import { open as openPage } from '../lib/nav.svelte.js'
  import { errorText } from '../lib/util.js'

  let { songs = [], numbers = 'index', label = 'Songs', inAlbum = false, onliked = undefined } = $props()

  // The chosen song, by id (with the row it was on, for a song that is in the list twice), so the choice stays
  // on the same song when the list changes under it (search results arriving).
  let chosen = $state({ id: '', i: -1 })
  const selectedRow = $derived(
    !chosen.id ? -1 : songs[chosen.i]?.id === chosen.id ? chosen.i : songs.findIndex((s) => s.id === chosen.id),
  )
  const choose = (s, i) => (chosen = { id: s.id, i })

  let menu = $state({ open: false, anchor: null, song: null })

  const currentId = $derived(music.np.song?.id)
  const playing = $derived(music.np.playback === 'playing' || music.np.playback === 'buffering')

  async function play(i) {
    if (i < 0) return
    try {
      await player.playSongs(songs, i)
    } catch (e) {
      toast(errorText(e, "Couldn't play that song."), { tone: 'error' })
    }
  }

  async function like(s, on) {
    if (await setLiked(s, on)) onliked?.(s, on)
  }

  function showMenu(s, i, anchor) {
    choose(s, i)
    menu = { open: true, anchor, song: s }
  }

  const items = $derived.by(() => {
    const s = menu.song
    if (!s) return []
    const liked = isLiked(s)
    return [
      { label: 'Play', icon: Play, onSelect: () => play(songs.indexOf(s)) },
      { label: 'Play next', icon: ListStart, onSelect: () => enqueue([s], true) },
      { label: 'Add to queue', icon: ListEnd, onSelect: () => enqueue([s], false) },
      { separator: true },
      { label: liked ? 'Unlike' : 'Like', icon: liked ? HeartOff : Heart, onSelect: () => like(s, !liked) },
      ...(!inAlbum && s.albumId
        ? [{ label: 'Go to album', icon: Disc3, onSelect: () => openPage({ kind: 'album', id: s.albumId, title: s.album }) }]
        : []),
    ]
  })

  function rowKey(e, s, i) {
    if (e.target !== e.currentTarget) return
    if (e.key === 'Enter') { e.preventDefault(); play(i) }
    else if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
      e.preventDefault()
      showMenu(s, i, e.currentTarget.getBoundingClientRect())
    }
  }
</script>

<div class="songs" role="listbox" aria-label={label} use:listNav>
  {#each songs as s, i (s.id + ':' + i)}
    {@const current = s.id === currentId}
    <ListRow
      title={s.title || 'Untitled'}
      subtitle={s.artist}
      meta={s.duration ? formatTime(s.duration) : ''}
      selected={selectedRow === i}
      onclick={() => choose(s, i)}
      ondblclick={() => play(i)}
      onkeydown={(e) => rowKey(e, s, i)}
      oncontextmenu={(e) => showMenu(s, i, { x: e.clientX, y: e.clientY })}
      data-current={current || undefined}
    >
      {#snippet leading()}
        {#if numbers === 'cover'}
          <CoverPlaying id={s.coverArt} state={current ? (playing ? 'Playing' : 'Paused') : ''} />
        {:else}
          <span class="num">
            {#if current}
              <AudioLines size={15} strokeWidth={2.25} aria-hidden="true" />
              <span class="gk-visually-hidden">{playing ? 'Playing' : 'Paused'}</span>
            {:else}
              {numbers === 'track' ? s.track || '' : i + 1}
            {/if}
          </span>
        {/if}
      {/snippet}
      {#snippet trailing()}
        {#if isLiked(s)}
          <span class="liked"><Heart size={13} strokeWidth={2.25} aria-hidden="true" /><span class="gk-visually-hidden">Liked</span></span>
        {/if}
        <IconButton
          icon={Ellipsis}
          label="More"
          size="sm"
          onclick={(e) => { e.stopPropagation(); showMenu(s, i, e.currentTarget.getBoundingClientRect()) }}
          ondblclick={(e) => e.stopPropagation()}
        />
      {/snippet}
    </ListRow>
  {/each}
</div>
<Menu bind:open={menu.open} anchor={menu.anchor} {items} label="Song" />

<style>
  .songs { display: flex; flex-direction: column; gap: 1px; outline: none; }
  .songs :global(.gk-list-row) { min-height: 48px; padding-top: var(--space-2); padding-bottom: var(--space-2); }
  .num {
    width: 28px; display: grid; place-items: center end; font-size: var(--text-md); color: var(--text-2);
    font-variant-numeric: tabular-nums;
  }
  .songs :global([data-current] .num), .songs :global([data-current] .title) { color: var(--accent-text); }
  .songs :global(.selected[data-current] .num), .songs :global(.selected[data-current] .title) { color: var(--on-accent); }
  .songs :global(.selected .num) { color: var(--on-accent); }
  .liked { display: grid; place-items: center; color: var(--text-2); }
  .songs :global(.selected .liked) { color: var(--on-accent); }
  /* The ⋯ button stays out of the way until the row is pointed at or chosen. */
  .songs :global(.gk-list-row .gk-icon-button) { opacity: 0; }
  .songs :global(.gk-list-row:hover .gk-icon-button), .songs :global(.gk-list-row.selected .gk-icon-button),
  .songs :global(.gk-list-row .gk-icon-button:focus-visible), .songs :global(.gk-list-row .gk-icon-button[aria-expanded='true']) { opacity: 1; }
</style>
