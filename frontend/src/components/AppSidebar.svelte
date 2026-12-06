<!--
  The sidebar holds the library only: Home, the library's views, then the user's playlists by name with small
  covers (the one playing is marked). `compact` (narrow windows) shows icons and covers only, named by tooltips.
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
  import { Music } from '../../bindings/goobmusic/index.js'
  import { music, isPlayingFrom } from '../lib/music.svelte.js'
  import { nav, navigate } from '../lib/nav.svelte.js'
  import { cached, libraryState } from '../lib/library.svelte.js'

  let { compact = false } = $props()

  const library = [
    { view: 'albums', label: 'Albums', icon: Disc3, tint: 'pink' },
    { view: 'artists', label: 'Artists', icon: MicVocal, tint: 'purple' },
    { view: 'songs', label: 'Songs', icon: Music2, tint: 'blue' },
    { view: 'playlists', label: 'Playlists', icon: ListMusic, tint: 'orange' },
    { view: 'liked', label: 'Liked', icon: Heart, tint: 'red' },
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
    cached('playlists', () => Music.Playlists())
      .then((v) => { if (live && key === `${music.account.server}|${music.account.user}`) playlists = v ?? [] })
      .catch(() => {})
    return () => (live = false)
  })
</script>

<div class="side" class:compact>
  <Sidebar label="Library">
    {#if signedIn}
      <span class="item" use:tooltip={compact ? 'Home' : ''}>
        <SidebarItem icon={House} label="Home" tint="gray" selected={at('home')} onclick={() => navigate({ view: 'home' })} />
      </span>
      <p class="gk-sidebar-heading">Library</p>
      {#each library as l}
        <span class="item" use:tooltip={compact ? l.label : ''}>
          <SidebarItem icon={l.icon} label={l.label} tint={l.tint} selected={at(l.view)} onclick={() => navigate({ view: l.view })} />
        </span>
      {/each}
      {#if playlists.length}
        <p class="gk-sidebar-heading">Playlists</p>
        {#each playlists as p (p.id)}
          {@const on = isPlayingFrom('playlist', p.id)}
          <button
            type="button"
            class="playlist"
            class:selected={at('playlist', p.id)}
            aria-current={at('playlist', p.id) ? 'page' : undefined}
            use:tooltip={compact ? p.name : ''}
            onclick={() => navigate({ view: 'playlist', id: p.id, title: p.name })}
          >
            <Cover id={p.coverArt} size={22} px={48} radius="var(--radius-xs)" />
            <span class="name">{p.name || 'Untitled playlist'}</span>
            {#if on}
              <span class="now" class:paused={!playing}><AudioLines size={13} strokeWidth={2.25} aria-hidden="true" /></span>
              <span class="gk-visually-hidden">{playing ? ', playing' : ', paused'}</span>
            {/if}
          </button>
        {/each}
      {/if}
    {:else}
      <span class="item" use:tooltip={compact ? 'Sign in' : ''}>
        <SidebarItem icon={LogIn} label="Sign in" tint="pink" selected={!nav.overlay} onclick={() => (nav.overlay = null)} />
      </span>
    {/if}
  </Sidebar>
</div>

<style>
  .side { display: contents; }
  .item { display: block; flex: none; }
  .playlist {
    display: flex; align-items: center; gap: var(--space-4); width: 100%; min-height: 30px; flex: none;
    padding: var(--space-1) var(--space-4) var(--space-1) var(--space-2); border: none; border-radius: var(--radius-md);
    background: transparent; text-align: left; font-size: var(--text-base); color: var(--text);
  }
  .playlist:hover { background: var(--hover); }
  .playlist.selected { background: color-mix(in srgb, var(--text) 10%, transparent); }
  .name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .now { flex: none; display: grid; color: var(--accent-text); }
  .now.paused { color: var(--text-2); }

  /* Narrow windows: icons and covers only (the names stay for screen readers). */
  .compact :global(.gk-sidebar-heading) { height: 0; margin: var(--space-3) var(--space-4); overflow: hidden; border-top: 0.5px solid var(--separator); }
  .compact :global(.gk-sidebar-item) { justify-content: center; padding: 0; }
  .compact :global(.gk-sidebar-item .label), .compact .name {
    position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap;
  }
  .compact .playlist { justify-content: center; padding: var(--space-1) 0; position: relative; }
  .compact .now { position: absolute; right: 2px; bottom: 2px; background: var(--surface); border-radius: var(--radius-full); padding: 1px; }
</style>
