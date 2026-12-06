<!-- What the user has liked (starred on the server): songs, albums, artists. Unliking a song here takes it off the list. -->
<script>
  import { Notice, toast } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Heart from '@lucide/svelte/icons/heart'
  import PaneHeader from '../components/PaneHeader.svelte'
  import Sections from '../components/Sections.svelte'
  import Empty from '../components/Empty.svelte'
  import { cached, setLiked } from '../lib/library.svelte.js'
  import { errorText } from '../lib/util.js'

  let liked = $state(null)
  let error = $state('')

  cached('liked', () => Music.Liked())
    .then((v) => (liked = { ...v, songs: [...(v.songs ?? [])] }))
    .catch((e) => (error = errorText(e, "Couldn't load what you like.")))

  const empty = $derived(liked && !liked.songs?.length && !liked.albums?.length && !liked.artists?.length)

  // An unliked song leaves the list; Undo likes it again and puts it back where it was.
  function changed(song, on) {
    if (on || !liked) return
    const at = liked.songs.findIndex((s) => s.id === song.id)
    if (at < 0) return
    liked.songs.splice(at, 1)
    toast('Removed from Liked', {
      action: 'Undo',
      onaction: async () => {
        if (!(await setLiked(song, true)) || liked.songs.some((s) => s.id === song.id)) return
        liked.songs.splice(Math.min(at, liked.songs.length), 0, song)
      },
    })
  }
</script>

<div class="page">
  <PaneHeader title="Liked" />
  <div class="scroll gk-scroll">
    {#if error}
      <Notice tone="error">{error}</Notice>
    {:else if !liked}
      <Empty text="Loading…" delay={400} />
    {:else if empty}
      <Empty icon={Heart} title="Nothing liked yet" text="Songs, albums and artists you like show up here." />
    {:else}
      <Sections songs={liked.songs} albums={liked.albums ?? []} artists={liked.artists ?? []} playable onliked={changed} />
    {/if}
  </div>
</div>

<style>
  .page { height: 100%; display: flex; flex-direction: column; }
  .scroll { flex: 1; min-height: 0; padding: var(--space-2) var(--space-5) var(--space-7); display: flex; flex-direction: column; }
</style>
