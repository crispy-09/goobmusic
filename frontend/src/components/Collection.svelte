<!-- An album or playlist page: the header with cover, title, artist and counts, Play and Shuffle, then the songs. -->
<script>
  import { Button, Notice, toast, tooltip } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Play from '@lucide/svelte/icons/play'
  import Shuffle from '@lucide/svelte/icons/shuffle'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import PaneHeader from './PaneHeader.svelte'
  import Cover from './Cover.svelte'
  import SongList from './SongList.svelte'
  import Empty from './Empty.svelte'
  import { cached } from '../lib/library.svelte.js'
  import { player } from '../lib/music.svelte.js'
  import { back, open as openPage } from '../lib/nav.svelte.js'
  import { errorText, longDuration, plural } from '../lib/util.js'

  let { kind, id, title = '' } = $props()

  let data = $state(null)
  let error = $state('')
  let scrolled = $state(false)

  $effect(() => {
    const k = kind, i = id
    data = null
    error = ''
    const load = k === 'album' ? () => Music.Album(i) : () => Music.Playlist(i)
    // Playlists change on the server; albums don't, so only albums are kept.
    const p = k === 'album' ? cached('album:' + i, load) : load()
    p.then((v) => { if (k === kind && i === id) data = v })
      .catch((e) => { if (k === kind && i === id) error = errorText(e, `Couldn't load this ${k}.`) })
  })

  const head = $derived(kind === 'album' ? data?.album : data?.playlist)
  const songs = $derived(data?.songs ?? [])
  const total = $derived(songs.reduce((t, s) => t + (s.duration || 0), 0) || head?.duration || 0)
  const meta = $derived(
    [kind === 'album' && head?.year ? String(head.year) : '', plural(songs.length || head?.songCount || 0, 'song'), total ? longDuration(total) : '']
      .filter(Boolean)
      .join(' · '),
  )

  async function playAll(shuffle) {
    try {
      await player.playAll(songs, shuffle)
    } catch (e) {
      toast(errorText(e, "Couldn't play that."), { tone: 'error' })
    }
  }
</script>

<div class="page">
  <PaneHeader title={head?.name ?? title} onback={back} showTitle={scrolled} />
  <div class="scroll gk-scroll" onscroll={(e) => (scrolled = e.currentTarget.scrollTop > 150)}>
    {#if error}
      <div class="pad"><Notice tone="error">{error}</Notice></div>
    {:else if !data}
      <Empty text="Loading…" delay={400} />
    {:else}
      <section class="hero">
        <Cover id={head?.coverArt} size={176} px={400} radius="var(--radius-lg)" />
        <div class="info">
          <span class="kind">{kind === 'album' ? 'Album' : 'Playlist'}</span>
          <h2 class="gk-selectable" use:tooltip={head?.name ?? ''}>{head?.name || title || 'Untitled'}</h2>
          {#if kind === 'album' && head?.artist}
            {#if head.artistId}
              <button type="button" class="artist" onclick={() => openPage({ kind: 'artist', id: head.artistId, title: head.artist })}>{head.artist}</button>
            {:else}
              <span class="artist plain">{head.artist}</span>
            {/if}
          {:else if kind === 'playlist' && head?.owner}
            <span class="artist plain">By {head.owner}</span>
          {/if}
          <span class="meta">{meta}</span>
          <div class="buttons">
            <Button variant="primary" icon={Play} disabled={!songs.length} onclick={() => playAll(false)}>Play</Button>
            <Button icon={Shuffle} disabled={!songs.length} onclick={() => playAll(true)}>Shuffle</Button>
          </div>
        </div>
      </section>
      {#if songs.length}
        <div class="list">
          <SongList {songs} numbers={kind === 'album' ? 'track' : 'cover'} inAlbum={kind === 'album'} label="Songs" />
        </div>
      {:else}
        <Empty icon={Disc3} text={kind === 'album' ? 'This album has no songs.' : 'This playlist is empty.'} />
      {/if}
    {/if}
  </div>
</div>

<style>
  .page { height: 100%; display: flex; flex-direction: column; }
  .scroll { flex: 1; min-height: 0; display: flex; flex-direction: column; }
  .pad { padding: var(--space-5) var(--space-7); }
  .hero { display: flex; gap: var(--space-7); align-items: flex-end; padding: var(--space-2) var(--space-7) var(--space-7); min-width: 0; }
  .info { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: var(--space-2); }
  .kind { font-size: var(--text-sm); font-weight: var(--weight-semibold); color: var(--text-2); }
  h2 {
    margin: 0; font-size: var(--text-2xl); font-weight: var(--weight-semibold); line-height: var(--leading-tight);
    display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere;
  }
  .artist {
    align-self: flex-start; max-width: 100%; border: none; background: none; padding: 0; font-size: var(--text-lg);
    color: var(--accent-text); text-align: left; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  }
  .artist:hover { text-decoration: underline; }
  .artist.plain { color: var(--text-2); }
  .artist.plain:hover { text-decoration: none; }
  .meta { font-size: var(--text-md); color: var(--text-2); }
  .buttons { display: flex; gap: var(--space-4); margin-top: var(--space-4); }
  .list { padding: 0 var(--space-5) var(--space-7); }
  @media (max-width: 720px) {
    .hero :global(.cover) { --size: 120px !important; }
  }
</style>
