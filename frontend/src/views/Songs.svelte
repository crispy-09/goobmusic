<!--
  Every song in the library, under a header like a playlist's (a note tile, "Songs", the count; Play from the top,
  Shuffle across the whole library, the All / Downloaded filter), fetched 200 at a time (Music.Songs) as the end of what is loaded comes near, and drawn
  a screenful at a time. Playing a song queues it and the next 500 loaded (not the whole library). Shuffle plays a
  random pick from the whole library (Music.RandomSongs).
-->
<script>
  import { Button, IconButton, Notice, toast } from '@goobkit/ui'
  import Play from '@lucide/svelte/icons/play'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Shuffle from '@lucide/svelte/icons/shuffle'
  import Music2 from '@lucide/svelte/icons/music-2'
  import PageHeader from '../components/PageHeader.svelte'
  import SongList from '../components/SongList.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import Empty from '../components/Empty.svelte'
  import DownloadedFilter from '../components/DownloadedFilter.svelte'
  import { offlineNow } from '../lib/downloads.svelte.js'
  import { libraryState } from '../lib/library.svelte.js'
  import { keepScroll } from '../lib/scroll.js'
  import { playAll } from '../lib/menus.js'
  import { errorText, plural } from '../lib/util.js'

  let { route } = $props()

  const PAGE = 200
  let songs = $state.raw(null)
  let error = $state('')
  let done = $state(false)
  let busy = false

  // "Downloaded" (or the server unreachable): every downloaded song at once.
  const showDownloaded = $derived(offlineNow() || libraryState.downloaded)
  let mode = null
  $effect(() => {
    const d = showDownloaded
    if (mode === d) return
    mode = d
    songs = null
    error = ''
    done = false
    busy = false
    more()
  })

  async function more() {
    if (busy || done) return
    busy = true
    const d = mode
    try {
      const page = (await (d ? Music.DownloadedSongs() : Music.Songs(songs?.length ?? 0, PAGE))) ?? []
      if (d !== mode) return
      songs = [...(songs ?? []), ...page]
      done = d || page.length < PAGE
    } catch (e) {
      if (!songs) error = errorText(e, "Couldn't load the songs.")
      else toast(errorText(e, "Couldn't load more songs."), { tone: 'error' })
      done = true
    } finally {
      if (d === mode) busy = false
    }
  }

  async function shuffle() {
    try {
      const pick = mode ? [...songs].sort(() => Math.random() - 0.5).slice(0, 500) : (await Music.RandomSongs(200)) ?? []
      await playAll(pick, false, null)
    } catch (e) {
      toast(errorText(e, "Couldn't shuffle the library."), { tone: 'error' })
    }
  }
</script>

<div class="view gk-scroll" use:keepScroll={route}>
  <PageHeader icon={Music2} kind="Library" title="Songs" meta={songs?.length ? [done ? plural(songs.length, 'song') : `${songs.length.toLocaleString()}+ songs`] : []}>
    {#snippet actions()}
      <Button variant="primary" size="lg" pill iconFilled icon={Play} disabled={!songs?.length} onclick={() => playAll(songs.slice(0, 500), false, null)}>Play</Button>
      <IconButton variant="outlined" icon={Shuffle} label="Shuffle the library" disabled={!songs?.length} onclick={shuffle} />
      <span class="filter"><DownloadedFilter /></span>
    {/snippet}
  </PageHeader>
  <div class="body">
    {#if error}
      <Notice tone="error">{error}</Notice>
    {:else if !songs}
      <Skeleton kind="rows" count={12} />
    {:else if songs.length}
      <SongList {songs} numbers="cover" label="Songs" onend={done ? undefined : more} playLimit={500} />
    {:else}
      <Empty icon={Music2} title={showDownloaded ? 'No songs downloaded' : 'No songs yet'} text={showDownloaded ? 'Download a song from its menu, or an album or playlist from its page.' : 'Songs on your server show up here.'} />
    {/if}
  </div>
</div>

<style>
  .view { height: 100%; container-type: inline-size; }
  .body { padding: 0 0 var(--space-8); }
  .body > :global(.sk), .body > :global(.notice) { margin: 0 var(--content-pad, var(--space-7)); }
  .filter { margin-left: auto; display: inline-flex; }
</style>
