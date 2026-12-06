<!--
  Search results for route.q (the top bar's field): songs (the first few, then "Show all songs", which fetches
  more with Music.SearchSongs as the end comes near), albums, artists, and the user's playlists whose name matches.
  The query is looked up after a short pause; the last results stay shown while the next arrive.
-->
<script module>
  // The last answer, so typing one more letter (a new route, a new view) doesn't blank the page meanwhile.
  let last = { q: '', result: null, lists: [] }
</script>

<script>
  import { Notice, toast } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import SearchIcon from '@lucide/svelte/icons/search'
  import ShelfSection from '../components/ShelfSection.svelte'
  import SongList from '../components/SongList.svelte'
  import AlbumGrid from '../components/AlbumGrid.svelte'
  import ArtistList from '../components/ArtistList.svelte'
  import PlaylistGrid from '../components/PlaylistGrid.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import Empty from '../components/Empty.svelte'
  import { playlists } from '../lib/library.svelte.js'
  import { keepScroll } from '../lib/scroll.js'
  import { errorText } from '../lib/util.js'

  let { route } = $props()

  const FEW = 5
  const q = $derived((route.q ?? '').trim())

  let result = $state(last.result)
  let lists = $state(last.lists)
  let resultFor = $state(last.q)
  let error = $state('')
  let allSongs = $state(false)
  let songsDone = $state(false)
  let scrollers = $state({})

  $effect(() => {
    const query = q
    if (!query) { result = null; resultFor = ''; return }
    let gone = false
    const t = setTimeout(async () => {
      try {
        const [r, pls] = await Promise.all([Music.Search(query), playlists().catch(() => [])])
        if (gone) return
        const needle = query.toLocaleLowerCase()
        result = { songs: r?.songs ?? [], albums: r?.albums ?? [], artists: r?.artists ?? [] }
        lists = pls.filter((p) => (p.name ?? '').toLocaleLowerCase().includes(needle))
        resultFor = query
        songsDone = result.songs.length < 50
        error = ''
        last = { q: query, result, lists }
      } catch (e) {
        if (!gone) error = errorText(e, "Couldn't search right now.")
      }
    }, 200)
    return () => { gone = true; clearTimeout(t) }
  })

  let busy = false
  async function moreSongs() {
    if (busy || songsDone || !result) return
    busy = true
    const query = resultFor
    try {
      const page = (await Music.SearchSongs(query, result.songs.length)) ?? []
      if (query !== resultFor) return
      const seen = new Set(result.songs.map((s) => s.id))
      result.songs = [...result.songs, ...page.filter((s) => !seen.has(s.id))]
      songsDone = page.length === 0
    } catch (e) {
      toast(errorText(e, "Couldn't load more songs."), { tone: 'error' })
      songsDone = true
    } finally {
      busy = false
    }
  }

  const none = $derived(result && !result.songs.length && !result.albums.length && !result.artists.length && !lists.length)
  const songs = $derived(!result ? [] : allSongs ? result.songs : result.songs.slice(0, FEW))
</script>

<div class="view gk-scroll" use:keepScroll={route}>
  {#if !q}
    <Empty icon={SearchIcon} text="Find songs, albums, artists and playlists in your library." />
  {:else if error}
    <div class="pad"><Notice tone="error">{error}</Notice></div>
  {:else if !result}
    <div class="pad"><Skeleton kind="rows" count={5} /></div>
    <Skeleton kind="shelf" count={6} />
  {:else if none}
    <Empty icon={SearchIcon} text="Nothing found for “{resultFor}”." />
  {:else}
    <h1 class="gk-visually-hidden">Results for {resultFor}</h1>
    {#if result.songs.length}
      <ShelfSection
        title="Songs"
        showAllLabel={allSongs ? 'Show fewer' : 'Show all songs'}
        onshowall={result.songs.length > FEW || !songsDone ? () => (allSongs = !allSongs) : undefined}
      >
        <div class="songs">
          <SongList {songs} numbers="cover" label="Songs" onend={allSongs && !songsDone ? moreSongs : undefined} />
        </div>
      </ShelfSection>
    {/if}
    {#if result.albums.length}
      <ShelfSection title="Albums" scroller={scrollers.albums}>
        <AlbumGrid albums={result.albums} row bind:scroller={scrollers.albums} />
      </ShelfSection>
    {/if}
    {#if result.artists.length}
      <ShelfSection title="Artists" scroller={scrollers.artists}>
        <ArtistList artists={result.artists} row bind:scroller={scrollers.artists} />
      </ShelfSection>
    {/if}
    {#if lists.length}
      <ShelfSection title="Playlists" scroller={scrollers.lists}>
        <PlaylistGrid {lists} row bind:scroller={scrollers.lists} />
      </ShelfSection>
    {/if}
  {/if}
</div>

<style>
  .view {
    height: 100%; container-type: inline-size; display: flex; flex-direction: column; gap: var(--space-7);
    padding: var(--space-6) 0 var(--space-8);
  }
  .view > :global(*) { flex: none; }
  .pad { padding: 0 var(--content-pad, var(--space-7)); }
  .songs { padding: 0 calc(var(--content-pad, var(--space-7)) - var(--space-4)); }
</style>
