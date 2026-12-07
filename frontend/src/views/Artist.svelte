<!--
  An artist: the header (picture, name, album count; Play and Shuffle across all their albums' songs, fetched when
  pressed), their top songs (Music.ArtistExtras; left out when the server has none), their albums, and similar
  artists (left out when there are none).
-->
<script>
  import { Button, IconButton, Notice, toast } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Play from '@lucide/svelte/icons/play'
  import Pause from '@lucide/svelte/icons/pause'
  import Shuffle from '@lucide/svelte/icons/shuffle'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import PageHeader from '../components/PageHeader.svelte'
  import ShelfSection from '../components/ShelfSection.svelte'
  import SongList from '../components/SongList.svelte'
  import AlbumGrid from '../components/AlbumGrid.svelte'
  import ArtistList from '../components/ArtistList.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import Empty from '../components/Empty.svelte'
  import { cached, albumSongs } from '../lib/library.svelte.js'
  import { music, player, isPlayingFrom } from '../lib/music.svelte.js'
  import { keepScroll } from '../lib/scroll.js'
  import { playAll } from '../lib/menus.js'
  import { errorText, plural } from '../lib/util.js'

  let { route } = $props()
  const id = $derived(route.id)

  let data = $state(null)
  let error = $state('')
  let extras = $state({ topSongs: [], similar: [] })
  let topAll = $state(false)
  let scrollers = $state({})

  cached('artist:' + route.id, () => Music.Artist(route.id))
    .then((v) => {
      data = v
      // Extras come second: they need the name, and a slow server shouldn't hold up the albums.
      const name = v?.artist?.name || route.title || ''
      return cached('artist-extras:' + route.id, () => Music.ArtistExtras(route.id, name))
    })
    .then((x) => { if (x) extras = { topSongs: x.topSongs ?? [], similar: x.similar ?? [] } })
    .catch((e) => { if (!data) error = errorText(e, "Couldn't load this artist.") })

  const artist = $derived(data?.artist)
  const albums = $derived(data?.albums ?? [])
  const top = $derived(topAll ? extras.topSongs : extras.topSongs.slice(0, 5))

  // Every song of every album, in album order (fetched once, when Play or Shuffle is pressed).
  let all = null
  async function allSongs() {
    all ??= Promise.all(albums.map((a) => albumSongs(a.id).catch(() => []))).then((l) => l.flat())
    return all
  }

  const ours = $derived(isPlayingFrom('artist', id))
  const playing = $derived(ours && (music.np.playback === 'playing' || music.np.playback === 'buffering'))
  async function play(shuffle) {
    if (!shuffle && ours) return player.toggle()
    const songs = await allSongs()
    if (!songs.length) return toast('No songs to play.', { tone: 'error' })
    playAll(songs, shuffle, { view: 'artist', id })
  }
</script>

<div class="view gk-scroll" use:keepScroll={route}>
  {#if error}
    <div class="pad"><Notice tone="error">{error}</Notice></div>
  {:else if !data}
    <Skeleton kind="header" />
    <Skeleton kind="shelf" count={6} />
  {:else}
    <PageHeader cover={artist?.coverArt} round kind="Artist" title={artist?.name || route.title || 'Unknown artist'} meta={plural(albums.length, 'album')}>
      {#snippet actions()}
        <Button variant="primary" size="lg" pill iconFilled icon={playing ? Pause : Play} disabled={!albums.length} onclick={() => play(false)}>{playing ? 'Pause' : 'Play'}</Button>
        <IconButton variant="outlined" icon={Shuffle} label="Shuffle" disabled={!albums.length} onclick={() => play(true)} />
      {/snippet}
    </PageHeader>

    {#if extras.topSongs.length}
      <ShelfSection
        title="Top songs"
        showAllLabel={topAll ? 'Show fewer' : 'Show all'}
        onshowall={extras.topSongs.length > 5 ? () => (topAll = !topAll) : undefined}
      >
        <div class="songs"><SongList songs={top} numbers="cover" header={false} label="Top songs" /></div>
      </ShelfSection>
    {/if}

    <ShelfSection title="Albums">
      {#if albums.length}
        <div class="pad"><AlbumGrid {albums} showArtist={false} label="Albums" /></div>
      {:else}
        <Empty icon={Disc3} text="No albums by this artist." />
      {/if}
    </ShelfSection>

    {#if extras.similar.length}
      <ShelfSection title="Similar artists" scroller={scrollers.similar}>
        <ArtistList artists={extras.similar} row label="Similar artists" bind:scroller={scrollers.similar} />
      </ShelfSection>
    {/if}
  {/if}
</div>

<style>
  .view { height: 100%; container-type: inline-size; display: flex; flex-direction: column; gap: var(--space-7); padding-bottom: var(--space-8); }
  .view > :global(*) { flex: none; }
  .pad { padding: 0 var(--content-pad, var(--space-7)); }
  .songs { padding: 0; }
</style>
