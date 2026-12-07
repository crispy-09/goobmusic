<!--
  One album as a cover with its name and artist (or year). Click opens it; the play button on the cover (shown on
  hover and keyboard focus) plays it; the album playing is marked on its cover. ⋯, a right-click, the menu key or
  Shift+F10 call `onmenu(album, anchor)`.
-->
<script>
  import { IconButton, toast } from '@goobkit/ui'
  import Ellipsis from '@lucide/svelte/icons/ellipsis'
  import Play from '@lucide/svelte/icons/play'
  import Pause from '@lucide/svelte/icons/pause'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import Cover from './Cover.svelte'
  import { navigate } from '../lib/nav.svelte.js'
  import { music, player } from '../lib/music.svelte.js'
  import { playAll, withAlbumSongs } from '../lib/menus.js'

  let { album: a, showArtist = true, onmenu = undefined } = $props()

  const current = $derived(!!a.id && music.np.song?.albumId === a.id)
  const playing = $derived(current && (music.np.playback === 'playing' || music.np.playback === 'buffering'))

  function playIt(e) {
    e.stopPropagation()
    if (current) return player.toggle()
    withAlbumSongs(a, (s) => playAll(s, false, { view: 'album', id: a.id }))
  }

  function key(e) {
    if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
      e.preventDefault()
      onmenu?.(a, e.currentTarget.getBoundingClientRect())
    }
  }
</script>

<div class="tile" class:current>
  <button
    type="button"
    class="open"
    onclick={() => navigate({ view: 'album', id: a.id, title: a.name })}
    onkeydown={key}
    oncontextmenu={(e) => { e.preventDefault(); onmenu?.(a, { x: e.clientX, y: e.clientY }) }}
  >
    <Cover id={a.coverArt} size="100%" px={360} radius="var(--radius-md)" />
    <span class="name">{a.name || 'Untitled'}{#if current}<span class="gk-visually-hidden">, {playing ? 'playing' : 'paused'}</span>{/if}</span>
    {#if showArtist && a.artist}<span class="sub">{a.artist}</span>
    {:else if a.year}<span class="sub">{a.year}</span>{/if}
  </button>
  {#if current}<span class="badge" aria-hidden="true"><AudioLines size={14} strokeWidth={2.25} /></span>{/if}
  <span class="play">
    <IconButton icon={playing ? Pause : Play} label={playing ? 'Pause' : 'Play'} variant="round-accent" onclick={playIt} />
  </span>
  {#if onmenu}
    <span class="more">
      <IconButton icon={Ellipsis} label="More" variant="round" size="sm" aria-haspopup="menu" onclick={(e) => onmenu(a, e.currentTarget.getBoundingClientRect())} />
    </span>
  {/if}
</div>

<style>
  .tile { position: relative; min-width: 0; }
  .open {
    width: calc(100% + 2 * var(--space-2)); display: flex; flex-direction: column; gap: 1px; padding: var(--space-2); margin: calc(-1 * var(--space-2));
    border: none; background: none; text-align: left; border-radius: var(--radius-lg); min-width: 0; box-sizing: border-box;
  }
  .open :global(.cover) { margin-bottom: var(--space-3); transition: filter var(--duration-fast); }
  .open:hover :global(.cover) { filter: brightness(0.92); }
  .name, .sub { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .name { font-size: var(--text-base); font-weight: var(--weight-semibold); }
  .current .name { color: var(--accent-text); }
  .sub { font-size: var(--text-sm); color: var(--text-2); }
  /* The cover is square and fills the tile's width, so its corners are at the tile's width from the top. */
  .badge {
    position: absolute; left: var(--space-3); top: var(--space-3); width: 24px; height: 24px; border-radius: var(--radius-full);
    display: grid; place-items: center; background: var(--accent); color: var(--on-accent); box-shadow: var(--shadow-sm);
  }
  .play { position: absolute; right: var(--space-3); top: calc(100cqw - 34px - var(--space-3)); }
  .more { position: absolute; right: var(--space-3); top: var(--space-3); }
  .tile { container-type: inline-size; }
  .play, .more { opacity: 0; transform: translateY(2px); transition: opacity var(--duration-fast), transform var(--duration-fast); }
  .play :global(.gk-icon-button), .more :global(.gk-icon-button) { box-shadow: var(--shadow-sm); }
  .tile:hover .play, .tile:hover .more, .play:has(:global(:focus-visible)), .more:has(:global(:focus-visible)),
  .tile:has(.open:focus-visible) .play, .current .play { opacity: 1; transform: none; }
</style>
