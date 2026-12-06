<!--
  Albums as covers: a wrapping grid, or one row that scrolls sideways (`row`, Home's shelves). Each tile opens its
  album, plays it from the cover, and has a menu (Play, Shuffle, Play next, Add to queue, Add to playlist, Go to
  artist). `lead`: a tile of the caller's before the albums (Home's "Liked songs").
-->
<script>
  import { Menu } from '@goobkit/ui'
  import AlbumTile from './AlbumTile.svelte'
  import AddToPlaylist from './AddToPlaylist.svelte'
  import { groupItems } from '../lib/menus.js'
  import { albumSongs } from '../lib/library.svelte.js'

  let { albums = [], showArtist = true, label = 'Albums', row = false, scroller = $bindable(), lead = undefined } = $props()

  let menu = $state({ open: false, anchor: null, album: null })
  let adding = $state({ open: false, songs: [] })

  const items = $derived.by(() => {
    const a = menu.album
    if (!a) return []
    return groupItems(() => albumSongs(a.id).catch(() => []), {
      withPlay: true,
      ctx: { view: 'album', id: a.id },
      addTo: (s) => (adding = { open: true, songs: s }),
      artist: a.artistId ? { id: a.artistId, name: a.artist } : null,
    })
  })
</script>

<ul class="grid" class:row aria-label={label} bind:this={scroller}>
  {#if lead}<li>{@render lead()}</li>{/if}
  {#each albums as a (a.id)}
    <li><AlbumTile album={a} {showArtist} onmenu={(album, anchor) => (menu = { open: true, anchor, album })} /></li>
  {/each}
</ul>
<Menu bind:open={menu.open} anchor={menu.anchor} {items} label="Album" />
<AddToPlaylist bind:open={adding.open} songs={adding.songs} />

<style>
  .grid {
    list-style: none; margin: 0; padding: 0; display: grid; gap: var(--space-6) var(--space-5);
    grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  }
  .grid:not(.row) li { content-visibility: auto; contain-intrinsic-size: auto 220px; }
  li { min-width: 0; }
  /* A shelf: one row, scrolled sideways (a trackpad, Shift+wheel, the shelf's arrows, or Tab through the tiles). */
  .row {
    grid-auto-flow: column; grid-template-columns: none; grid-auto-columns: clamp(132px, 16cqw, 176px);
    overflow-x: auto; overscroll-behavior-x: contain; scroll-snap-type: x proximity; scrollbar-width: none;
    padding: var(--space-2) var(--content-pad, var(--space-7)); margin: calc(-1 * var(--space-2)) 0;
    scroll-padding: 0 var(--content-pad, var(--space-7));
  }
  .row::-webkit-scrollbar { display: none; }
  .row li { scroll-snap-align: start; }
</style>
