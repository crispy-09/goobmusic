<!--
  Albums as a grid of covers. Click opens the album. The ⋯ button on a cover (shown on hover and keyboard focus), a
  right-click, or the menu key / Shift+F10 on a tile offers Play, Shuffle, Play next and Add to queue.
-->
<script>
  import { IconButton, Menu, toast } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Ellipsis from '@lucide/svelte/icons/ellipsis'
  import Play from '@lucide/svelte/icons/play'
  import Shuffle from '@lucide/svelte/icons/shuffle'
  import ListStart from '@lucide/svelte/icons/list-start'
  import ListEnd from '@lucide/svelte/icons/list-end'
  import Cover from './Cover.svelte'
  import { open as openPage } from '../lib/nav.svelte.js'
  import { cached } from '../lib/library.svelte.js'
  import { player, enqueue } from '../lib/music.svelte.js'
  import { errorText } from '../lib/util.js'

  let { albums = [], showArtist = true, label = 'Albums' } = $props()

  let menu = $state({ open: false, anchor: null, album: null })

  async function withSongs(album, fn) {
    let songs
    try {
      songs = (await cached('album:' + album.id, () => Music.Album(album.id))).songs ?? []
    } catch (e) {
      toast(errorText(e, "Couldn't open that album."), { tone: 'error' })
      return
    }
    await fn(songs)
  }

  async function playAll(songs, shuffle) {
    try {
      await player.playAll(songs, shuffle)
    } catch (e) {
      toast(errorText(e, "Couldn't play that album."), { tone: 'error' })
    }
  }

  const items = $derived.by(() => {
    const a = menu.album
    if (!a) return []
    return [
      { label: 'Play', icon: Play, onSelect: () => withSongs(a, (s) => playAll(s, false)) },
      { label: 'Shuffle', icon: Shuffle, onSelect: () => withSongs(a, (s) => playAll(s, true)) },
      { separator: true },
      { label: 'Play next', icon: ListStart, onSelect: () => withSongs(a, (s) => enqueue(s, true)) },
      { label: 'Add to queue', icon: ListEnd, onSelect: () => withSongs(a, (s) => enqueue(s, false)) },
    ]
  })

  const showMenu = (album, anchor) => (menu = { open: true, anchor, album })

  function tileKey(e, a) {
    if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
      e.preventDefault()
      showMenu(a, e.currentTarget.getBoundingClientRect())
    }
  }
</script>

<ul class="grid" aria-label={label}>
  {#each albums as a (a.id)}
    <li>
      <button
        type="button"
        class="tile"
        onclick={() => openPage({ kind: 'album', id: a.id, title: a.name })}
        onkeydown={(e) => tileKey(e, a)}
        oncontextmenu={(e) => { e.preventDefault(); showMenu(a, { x: e.clientX, y: e.clientY }) }}
      >
        <Cover id={a.coverArt} size="100%" px={360} radius="var(--radius-md)" />
        <span class="name">{a.name || 'Untitled'}</span>
        {#if showArtist && a.artist}<span class="sub">{a.artist}</span>
        {:else if a.year}<span class="sub">{a.year}</span>{/if}
      </button>
      <span class="more">
        <IconButton
          icon={Ellipsis}
          label="More"
          variant="round"
          size="sm"
          aria-haspopup="menu"
          onclick={(e) => showMenu(a, e.currentTarget.getBoundingClientRect())}
        />
      </span>
    </li>
  {/each}
</ul>
<Menu bind:open={menu.open} anchor={menu.anchor} {items} label="Album" />

<style>
  .grid {
    list-style: none; margin: 0; padding: 0; display: grid; gap: var(--space-6) var(--space-5);
    grid-template-columns: repeat(auto-fill, minmax(148px, 1fr));
  }
  li { position: relative; min-width: 0; content-visibility: auto; contain-intrinsic-size: auto 220px; }
  .tile {
    width: 100%; display: flex; flex-direction: column; gap: 1px; padding: var(--space-2); margin: calc(-1 * var(--space-2));
    border: none; background: none; text-align: left; border-radius: var(--radius-lg); min-width: 0;
    box-sizing: content-box;
  }
  .tile :global(.cover) { margin-bottom: var(--space-3); transition: filter var(--duration-fast); }
  .tile:hover :global(.cover) { filter: brightness(0.92); }
  .name, .sub { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .name { font-size: var(--text-md); font-weight: var(--weight-medium); }
  .sub { font-size: var(--text-sm); color: var(--text-2); }
  /* The ⋯ button sits on the cover's top right corner, shown on hover and keyboard focus. */
  .more { position: absolute; right: var(--space-3); top: var(--space-3); opacity: 0; transition: opacity var(--duration-fast); }
  .more :global(.gk-icon-button) { box-shadow: var(--shadow-sm); }
  li:hover .more, .more:has(:global(:focus-visible)) { opacity: 1; }
</style>
