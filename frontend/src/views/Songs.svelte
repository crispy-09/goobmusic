<!--
  Every song in the library, fetched 200 at a time (Music.Songs) as the end of what is loaded comes near, and drawn
  a screenful at a time. Playing a song queues it and the next 500 loaded (not the whole library). Shuffle plays a
  random pick from the whole library (Music.RandomSongs).
-->
<script>
  import { Button, Notice, toast } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Shuffle from '@lucide/svelte/icons/shuffle'
  import Music2 from '@lucide/svelte/icons/music-2'
  import PaneHeader from '../components/PaneHeader.svelte'
  import SongList from '../components/SongList.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import Empty from '../components/Empty.svelte'
  import { keepScroll } from '../lib/scroll.js'
  import { playAll } from '../lib/menus.js'
  import { errorText, plural } from '../lib/util.js'

  let { route } = $props()

  const PAGE = 200
  let songs = $state.raw(null)
  let error = $state('')
  let done = $state(false)
  let busy = false

  async function more() {
    if (busy || done) return
    busy = true
    try {
      const page = (await Music.Songs(songs?.length ?? 0, PAGE)) ?? []
      songs = [...(songs ?? []), ...page]
      done = page.length < PAGE
    } catch (e) {
      if (!songs) error = errorText(e, "Couldn't load the songs.")
      else toast(errorText(e, "Couldn't load more songs."), { tone: 'error' })
      done = true
    } finally {
      busy = false
    }
  }
  more()

  async function shuffle() {
    try {
      const pick = (await Music.RandomSongs(200)) ?? []
      await playAll(pick, false, null)
    } catch (e) {
      toast(errorText(e, "Couldn't shuffle the library."), { tone: 'error' })
    }
  }
</script>

<div class="view gk-scroll" use:keepScroll={route}>
  <PaneHeader title="Songs" note={songs?.length ? (done ? plural(songs.length, 'song') : `${songs.length}+ songs`) : ''}>
    {#snippet actions()}
      <Button size="sm" icon={Shuffle} disabled={!songs?.length} onclick={shuffle}>Shuffle all</Button>
    {/snippet}
  </PaneHeader>
  <div class="body">
    {#if error}
      <Notice tone="error">{error}</Notice>
    {:else if !songs}
      <Skeleton kind="rows" count={12} />
    {:else if songs.length}
      <SongList {songs} numbers="cover" label="Songs" onend={done ? undefined : more} playLimit={500} />
    {:else}
      <Empty icon={Music2} title="No songs yet" text="Songs on your server show up here." />
    {/if}
  </div>
</div>

<style>
  .view { height: 100%; container-type: inline-size; }
  .body { padding: 0 calc(var(--content-pad, var(--space-7)) - var(--space-4)) var(--space-8); }
</style>
