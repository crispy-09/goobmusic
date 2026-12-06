<!-- Songs, albums and artists in sections (Liked, Search). Sections with nothing in them are left out. -->
<script>
  import { IconButton, toast } from '@goobkit/ui'
  import Play from '@lucide/svelte/icons/play'
  import Shuffle from '@lucide/svelte/icons/shuffle'
  import SongList from './SongList.svelte'
  import AlbumGrid from './AlbumGrid.svelte'
  import ArtistList from './ArtistList.svelte'
  import { player } from '../lib/music.svelte.js'
  import { errorText } from '../lib/util.js'

  let { songs = [], albums = [], artists = [], playable = false, onliked = undefined } = $props()

  async function playAll(shuffle) {
    try {
      await player.playAll(songs, shuffle)
    } catch (e) {
      toast(errorText(e, "Couldn't play that."), { tone: 'error' })
    }
  }
</script>

{#if songs.length}
  <section>
    <div class="head">
      <h2>Songs</h2>
      {#if playable}
        <IconButton icon={Play} label="Play all" onclick={() => playAll(false)} />
        <IconButton icon={Shuffle} label="Shuffle all" onclick={() => playAll(true)} />
      {/if}
    </div>
    <div class="songs"><SongList {songs} numbers="cover" label="Songs" {onliked} /></div>
  </section>
{/if}
{#if albums.length}
  <section>
    <div class="head"><h2>Albums</h2></div>
    <div class="albums"><AlbumGrid {albums} /></div>
  </section>
{/if}
{#if artists.length}
  <section>
    <div class="head"><h2>Artists</h2></div>
    <ArtistList {artists} />
  </section>
{/if}

<style>
  section { display: flex; flex-direction: column; gap: var(--space-3); margin-bottom: var(--space-7); }
  .head { display: flex; align-items: center; gap: var(--space-2); padding: 0 var(--space-4); min-height: 30px; }
  h2 { flex: 1; margin: 0; font-size: var(--text-xl); font-weight: var(--weight-semibold); }
  .albums { padding: var(--space-2) var(--space-4) 0; }
</style>
