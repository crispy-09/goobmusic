<!--
  Playlists as covers with name, count and length: a wrapping grid, or one row that scrolls sideways (`row`). A
  click opens the playlist; the play button on the cover plays it; the playlist playing is marked.
-->
<script>
  import { IconButton } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Play from '@lucide/svelte/icons/play'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import Cover from './Cover.svelte'
  import { isPlayingFrom } from '../lib/music.svelte.js'
  import { navigate } from '../lib/nav.svelte.js'
  import { playAll } from '../lib/menus.js'
  import { longDuration, plural } from '../lib/util.js'

  let { lists = [], row = false, label = 'Playlists', scroller = $bindable() } = $props()

  async function play(p) {
    const v = await Music.Playlist(p.id).catch(() => null)
    if (v?.songs?.length) playAll(v.songs, false, { view: 'playlist', id: p.id })
  }
</script>

<ul class="grid" class:row aria-label={label} bind:this={scroller}>
  {#each lists as p (p.id)}
    {@const on = isPlayingFrom('playlist', p.id)}
    <li class:on>
      <button type="button" class="open" onclick={() => navigate({ view: 'playlist', id: p.id, title: p.name })}>
        <Cover id={p.coverArt} size="100%" px={360} radius="var(--radius-md)" />
        <span class="name">{p.name || 'Untitled'}{#if on}<span class="gk-visually-hidden">, playing</span>{/if}</span>
        <span class="sub">{[plural(p.songCount || 0, 'song'), p.duration ? longDuration(p.duration) : ''].filter(Boolean).join(' · ')}</span>
      </button>
      {#if on}<span class="badge" aria-hidden="true"><AudioLines size={14} strokeWidth={2.25} /></span>{/if}
      {#if p.songCount}
        <span class="play"><IconButton icon={Play} label="Play" variant="round-accent" onclick={() => play(p)} /></span>
      {/if}
    </li>
  {/each}
</ul>

<style>
  .grid { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--space-6) var(--space-5); grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); }
  li { position: relative; min-width: 0; container-type: inline-size; }
  .open {
    width: calc(100% + 2 * var(--space-2)); display: flex; flex-direction: column; gap: 1px; padding: var(--space-2); margin: calc(-1 * var(--space-2));
    border: none; background: none; text-align: left; border-radius: var(--radius-lg); min-width: 0; box-sizing: border-box;
  }
  .open :global(.cover) { margin-bottom: var(--space-3); transition: filter var(--duration-fast); }
  .open:hover :global(.cover) { filter: brightness(0.92); }
  .name, .sub { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .name { font-size: var(--text-md); font-weight: var(--weight-medium); }
  .on .name { color: var(--accent-text); }
  .sub { font-size: var(--text-sm); color: var(--text-2); }
  .badge {
    position: absolute; left: var(--space-3); top: var(--space-3); width: 24px; height: 24px; border-radius: var(--radius-full);
    display: grid; place-items: center; background: var(--accent); color: var(--on-accent); box-shadow: var(--shadow-sm);
  }
  .play { position: absolute; right: var(--space-3); top: calc(100cqw - 34px - var(--space-3)); opacity: 0; transition: opacity var(--duration-fast); }
  .play :global(.gk-icon-button) { box-shadow: var(--shadow-sm); }
  li:hover .play, .play:has(:global(:focus-visible)) { opacity: 1; }
  .row {
    grid-auto-flow: column; grid-template-columns: none; grid-auto-columns: clamp(132px, 16cqw, 176px);
    overflow-x: auto; scrollbar-width: none; scroll-snap-type: x proximity;
    padding: var(--space-2) var(--content-pad, var(--space-7)); scroll-padding: 0 var(--content-pad, var(--space-7));
  }
  .row::-webkit-scrollbar { display: none; }
  .row li { scroll-snap-align: start; }
</style>
