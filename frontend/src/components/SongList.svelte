<!--
  A list of songs: number (or artwork), title, artist, length. Click selects, double-click or Enter plays from that
  song, the ⋯ button or a right-click opens the song's menu (play next, add to queue, like, go to the album).
  numbers: 'track' (album pages) | 'index' | 'cover' (artwork instead of a number)
-->
<script>
  import { ListRow, IconButton, Menu, listNav, formatTime, toast } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Ellipsis from '@lucide/svelte/icons/ellipsis'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import Heart from '@lucide/svelte/icons/heart'
  import HeartOff from '@lucide/svelte/icons/heart-off'
  import ListStart from '@lucide/svelte/icons/list-start'
  import ListEnd from '@lucide/svelte/icons/list-end'
  import Play from '@lucide/svelte/icons/play'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import Cover from './Cover.svelte'
  import { music, player } from '../lib/music.svelte.js'
  import { likes, isLiked, forget } from '../lib/library.svelte.js'
  import { open as openPage } from '../lib/nav.svelte.js'
  import { errorText } from '../lib/util.js'

  let { songs = [], numbers = 'index', label = 'Songs', inAlbum = false } = $props()

  let selected = $state(-1)
  let menu = $state({ open: false, anchor: null, i: -1 })

  const currentId = $derived(music.np.song?.id)
  const playing = $derived(music.np.playback === 'playing' || music.np.playback === 'buffering')

  async function play(i) {
    try {
      await player.playSongs(songs, i)
    } catch (e) {
      toast(errorText(e, "Couldn't play that song."), { tone: 'error' })
    }
  }

  async function setLiked(song, on) {
    likes[song.id] = on
    try {
      await Music.SetLiked(song.id, on)
      forget('liked')
    } catch (e) {
      likes[song.id] = !on
      toast(errorText(e, "Couldn't change that. Try again."), { tone: 'error' })
    }
  }

  async function enqueue(song, next) {
    await player.enqueue([song], next)
    toast(next ? 'Plays next' : 'Added to the queue', { tone: 'success' })
  }

  function showMenu(i, anchor) {
    selected = i
    menu = { open: true, anchor, i }
  }

  const items = $derived.by(() => {
    const s = songs[menu.i]
    if (!s) return []
    const liked = isLiked(s)
    return [
      { label: 'Play', icon: Play, onSelect: () => play(menu.i) },
      { label: 'Play next', icon: ListStart, onSelect: () => enqueue(s, true) },
      { label: 'Add to queue', icon: ListEnd, onSelect: () => enqueue(s, false) },
      { separator: true },
      { label: liked ? 'Unlike' : 'Like', icon: liked ? HeartOff : Heart, onSelect: () => setLiked(s, !liked) },
      ...(!inAlbum && s.albumId
        ? [{ label: 'Go to album', icon: Disc3, onSelect: () => openPage({ kind: 'album', id: s.albumId, title: s.album }) }]
        : []),
    ]
  })

  function rowKey(e, i) {
    if (e.target !== e.currentTarget) return
    if (e.key === 'Enter') { e.preventDefault(); play(i) }
  }
</script>

<div class="songs" role="listbox" aria-label={label} use:listNav>
  {#each songs as s, i (s.id + ':' + i)}
    {@const current = s.id === currentId}
    <ListRow
      title={s.title || 'Untitled'}
      subtitle={s.artist}
      meta={s.duration ? formatTime(s.duration) : ''}
      selected={selected === i}
      onclick={() => (selected = i)}
      ondblclick={() => play(i)}
      onkeydown={(e) => rowKey(e, i)}
      oncontextmenu={(e) => showMenu(i, { x: e.clientX, y: e.clientY })}
      data-current={current || undefined}
    >
      {#snippet leading()}
        {#if numbers === 'cover'}
          <div class="art">
            <Cover id={s.coverArt} size={36} px={80} />
            {#if current}<span class="playing-on-art"><AudioLines size={16} strokeWidth={2.25} aria-label={playing ? 'Playing' : 'Paused'} /></span>{/if}
          </div>
        {:else}
          <span class="num">
            {#if current}
              <AudioLines size={15} strokeWidth={2.25} aria-label={playing ? 'Playing' : 'Paused'} />
            {:else}
              {numbers === 'track' ? s.track || '' : i + 1}
            {/if}
          </span>
        {/if}
      {/snippet}
      {#snippet trailing()}
        {#if isLiked(s)}<span class="liked" aria-label="Liked"><Heart size={13} strokeWidth={2.25} aria-hidden="true" /></span>{/if}
        <IconButton
          icon={Ellipsis}
          label="More"
          size="sm"
          onclick={(e) => { e.stopPropagation(); showMenu(i, e.currentTarget.getBoundingClientRect()) }}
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
  .art { position: relative; }
  .playing-on-art {
    position: absolute; inset: 0; display: grid; place-items: center; border-radius: var(--radius-sm);
    background: rgba(0, 0, 0, 0.45); color: #fff;
  }
  .liked { display: grid; place-items: center; color: var(--text-3); }
  .songs :global(.selected .liked) { color: var(--on-accent); }
  /* The ⋯ button stays out of the way until the row is pointed at or chosen. */
  .songs :global(.gk-list-row .gk-icon-button) { opacity: 0; }
  .songs :global(.gk-list-row:hover .gk-icon-button), .songs :global(.gk-list-row.selected .gk-icon-button),
  .songs :global(.gk-list-row .gk-icon-button:focus-visible), .songs :global(.gk-list-row .gk-icon-button[aria-expanded='true']) { opacity: 1; }
</style>
