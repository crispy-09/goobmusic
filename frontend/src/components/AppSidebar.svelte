<!--
  The sidebar holds the library only: Home, the library's views, then the user's playlists by name with small
  covers and song counts (the one playing is marked). GoobKit's Sidebar size="lg" with two-line SidebarItems. `compact` (narrow windows) shows icons and covers only, named by tooltips.
  Signed out, it offers the sign-in alone.
-->
<script>
  import { Sidebar, SidebarItem, tooltip } from '@goobkit/ui'
  import House from '@lucide/svelte/icons/house'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import MicVocal from '@lucide/svelte/icons/mic-vocal'
  import Music2 from '@lucide/svelte/icons/music-2'
  import ListMusic from '@lucide/svelte/icons/list-music'
  import Heart from '@lucide/svelte/icons/heart'
  import LogIn from '@lucide/svelte/icons/log-in'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import Cover from './Cover.svelte'
  import { music, isPlayingFrom } from '../lib/music.svelte.js'
  import { nav, navigate } from '../lib/nav.svelte.js'
  import { playlists as fetchPlaylists, libraryState } from '../lib/library.svelte.js'

  let { compact = false } = $props()

  const library = [
    { view: 'albums', label: 'Albums', icon: Disc3 },
    { view: 'artists', label: 'Artists', icon: MicVocal },
    { view: 'songs', label: 'Songs', icon: Music2 },
    { view: 'playlists', label: 'Playlists', icon: ListMusic },
    { view: 'liked', label: 'Liked', icon: Heart },
  ]

  const signedIn = $derived(music.account.signedIn)
  // The open view is marked, unless Now Playing or Settings covers it.
  const at = (view, id) => !nav.overlay && nav.route.view === view && (id === undefined || nav.route.id === id)
  const playing = $derived(music.np.playback === 'playing' || music.np.playback === 'buffering')

  // The playlists: fetched once per session (lib/library caches them) and again when they change here or the
  // account changes. A failure leaves the list as it was; the Playlists view says what went wrong.
  let playlists = $state([])
  $effect(() => {
    libraryState.playlistsRev
    const key = `${music.account.server}|${music.account.user}`
    if (!signedIn) { playlists = []; return }
    let live = true
    fetchPlaylists()
      .then((v) => { if (live && key === `${music.account.server}|${music.account.user}`) playlists = v ?? [] })
      .catch(() => {})
    return () => (live = false)
  })
</script>

<div class="side" class:compact>
  <Sidebar label="Library" size="lg">
    {#if signedIn}
      <span class="item" use:tooltip={compact ? 'Home' : ''}>
        <SidebarItem icon={House} label="Home" selected={at('home')} onclick={() => navigate({ view: 'home' })} />
      </span>
      <p class="gk-sidebar-heading">Library</p>
      {#each library as l}
        <span class="item" use:tooltip={compact ? l.label : ''}>
          <SidebarItem icon={l.icon} label={l.label} selected={at(l.view)} onclick={() => navigate({ view: l.view })} />
        </span>
      {/each}
      {#if playlists.length}
        <p class="gk-sidebar-heading">Playlists</p>
        {#each playlists as p (p.id)}
          {@const on = isPlayingFrom('playlist', p.id)}
          <span class="item" use:tooltip={compact ? p.name : ''}>
            <SidebarItem
              label={p.name || 'Untitled playlist'}
              subtitle={p.songCount === 1 ? '1 song' : `${(p.songCount ?? 0).toLocaleString()} songs`}
              selected={at('playlist', p.id)}
              onclick={() => navigate({ view: 'playlist', id: p.id, title: p.name })}
            >
              {#snippet leading()}<Cover id={p.coverArt} size={compact ? 32 : 34} px={80} radius="var(--radius-sm)" />{/snippet}
              {#snippet trailing()}
                {#if on}
                  <span class="now" class:paused={!playing}><AudioLines size={13} strokeWidth={2.25} aria-hidden="true" /></span>
                  <span class="gk-visually-hidden">{playing ? ', playing' : ', paused'}</span>
                {/if}
              {/snippet}
            </SidebarItem>
          </span>
        {/each}
      {/if}
    {:else}
      <span class="item" use:tooltip={compact ? 'Sign in' : ''}>
        <SidebarItem icon={LogIn} label="Sign in" selected={!nav.overlay} onclick={() => (nav.overlay = null)} />
      </span>
    {/if}
  </Sidebar>
</div>

<style>
  .side { display: contents; }
  .item { display: block; flex: none; position: relative; }
  .now { display: grid; color: var(--accent-text); }
  .now.paused { color: var(--text-2); }

  /* Narrow windows: icons and covers only (the names stay for screen readers). */
  .compact :global(.gk-sidebar-heading) { height: 0; margin: var(--space-3) var(--space-4); overflow: hidden; border-top: 0.5px solid var(--separator); }
  .compact :global(.gk-sidebar-item) { justify-content: center; padding: 0; }
  .compact :global(.gk-sidebar-item.two) { padding: var(--space-1) 0; }
  .compact :global(.gk-sidebar-item .label), .compact :global(.gk-sidebar-item .text) {
    position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap;
  }
  .compact :global(.gk-sidebar-item .trail) { position: absolute; right: 2px; bottom: 2px; }
  .compact .now { background: var(--frame); border-radius: var(--radius-full); padding: 1px; }
</style>
