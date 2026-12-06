<!-- The user's playlists as a grid of covers, and "New playlist" (a name; it opens once made). -->
<script>
  import { Button, Notice } from '@goobkit/ui'
  import Plus from '@lucide/svelte/icons/plus'
  import ListMusic from '@lucide/svelte/icons/list-music'
  import PaneHeader from '../components/PaneHeader.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import Empty from '../components/Empty.svelte'
  import PlaylistGrid from '../components/PlaylistGrid.svelte'
  import AddToPlaylist from '../components/AddToPlaylist.svelte'
  import { playlists, libraryState } from '../lib/library.svelte.js'
  import { Music } from '../../bindings/goobmusic/index.js'
  import DownloadedFilter from '../components/DownloadedFilter.svelte'
  import { offlineNow } from '../lib/downloads.svelte.js'
  import { settings } from '../lib/settings.svelte.js'
  import { navigate } from '../lib/nav.svelte.js'
  import { keepScroll } from '../lib/scroll.js'
  import { errorText, plural } from '../lib/util.js'

  let { route } = $props()

  let lists = $state(null)
  let error = $state('')
  let creating = $state(false)

  const showDownloaded = $derived(offlineNow() || libraryState.downloaded)
  $effect(() => {
    libraryState.playlistsRev
    const d = showDownloaded
    error = ''
    const p = d ? Music.DownloadedPlaylists(!!settings.sharedPlaylists) : playlists()
    p.then((v) => { if (d === showDownloaded) lists = v ?? [] })
      .catch((e) => { if (d === showDownloaded) error = errorText(e, "Couldn't load the playlists.") })
  })
</script>

<div class="view gk-scroll" use:keepScroll={route}>
  <PaneHeader title="Playlists" note={lists?.length ? plural(lists.length, 'playlist') : ''}>
    {#snippet actions()}
      <DownloadedFilter />
      <Button size="sm" icon={Plus} disabled={offlineNow()} onclick={() => (creating = true)}>New playlist</Button>
    {/snippet}
  </PaneHeader>
  <div class="body">
    {#if error}
      <Notice tone="error">{error}</Notice>
    {:else if !lists}
      <Skeleton kind="grid" count={8} />
    {:else if lists.length}
      <PlaylistGrid {lists} />
    {:else}
      {#if showDownloaded}
        <Empty icon={ListMusic} title="No playlists downloaded" text="Download a playlist with the download button on its page." />
      {:else}
        <Empty icon={ListMusic} title="No playlists yet" text="Make one with New playlist, or add songs from a song’s menu." />
      {/if}
    {/if}
  </div>
</div>
<AddToPlaylist bind:open={creating} oncreated={(pl) => pl?.id && navigate({ view: 'playlist', id: pl.id, title: pl.name })} />

<style>
  .view { height: 100%; container-type: inline-size; }
  .body { padding: var(--space-2) var(--content-pad, var(--space-7)) var(--space-8); }
</style>
