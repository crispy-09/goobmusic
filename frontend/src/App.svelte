<!--
  The main window: the library and the player in a sidebar of panes, the transport bar along the bottom, and the
  settings. Until there is a login, the main area is the sign-in form.
-->
<script>
  import { AppWindow, Sidebar, SidebarItem, Toaster } from '@goobkit/ui'
  import { Events, System } from '@wailsio/runtime'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import MicVocal from '@lucide/svelte/icons/mic-vocal'
  import ListMusic from '@lucide/svelte/icons/list-music'
  import Heart from '@lucide/svelte/icons/heart'
  import SearchIcon from '@lucide/svelte/icons/search'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import ListOrdered from '@lucide/svelte/icons/list-ordered'
  import ServerIcon from '@lucide/svelte/icons/server'
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal'
  import Cast from '@lucide/svelte/icons/cast'
  import Settings from '@lucide/svelte/icons/settings'
  import LogIn from '@lucide/svelte/icons/log-in'
  import Albums from './panes/Albums.svelte'
  import Artists from './panes/Artists.svelte'
  import Playlists from './panes/Playlists.svelte'
  import Liked from './panes/Liked.svelte'
  import Search from './panes/Search.svelte'
  import NowPlaying from './panes/NowPlaying.svelte'
  import Queue from './panes/Queue.svelte'
  import SignIn from './panes/SignIn.svelte'
  import ArtistPage from './panes/ArtistPage.svelte'
  import Server from './panes/Server.svelte'
  import Playback from './panes/Playback.svelte'
  import ShownIn from './panes/ShownIn.svelte'
  import General from './panes/General.svelte'
  import Collection from './components/Collection.svelte'
  import TransportBar from './components/TransportBar.svelte'
  import { music, player, startMusic } from './lib/music.svelte.js'
  import { nav, go } from './lib/nav.svelte.js'
  import { spaceBelongsToTarget } from './lib/util.js'

  const sections = [
    {
      heading: 'Library',
      panes: [
        { id: 'albums', label: 'Albums', icon: Disc3, tint: 'pink', component: Albums },
        { id: 'artists', label: 'Artists', icon: MicVocal, tint: 'purple', component: Artists },
        { id: 'playlists', label: 'Playlists', icon: ListMusic, tint: 'orange', component: Playlists },
        { id: 'liked', label: 'Liked', icon: Heart, tint: 'red', component: Liked },
        { id: 'search', label: 'Search', icon: SearchIcon, tint: 'blue', component: Search },
      ],
    },
    {
      heading: 'Playing',
      panes: [
        { id: 'nowplaying', label: 'Now Playing', icon: AudioLines, tint: 'pink', component: NowPlaying },
        { id: 'queue', label: 'Queue', icon: ListOrdered, tint: 'indigo', component: Queue },
      ],
    },
    {
      heading: 'Settings',
      settings: true,
      panes: [
        { id: 'server', label: 'Server', icon: ServerIcon, tint: 'blue', component: Server },
        { id: 'playback', label: 'Playback', icon: SlidersHorizontal, tint: 'green', component: Playback },
        { id: 'shownin', label: 'Shown in', icon: Cast, tint: 'teal', component: ShownIn },
        { id: 'general', label: 'General', icon: Settings, tint: 'gray', component: General },
      ],
    },
  ]
  const all = sections.flatMap((s) => s.panes.map((p) => ({ ...p, settings: !!s.settings })))

  startMusic()

  const signedIn = $derived(music.account.signedIn)
  // Signed out, only the settings are open; everything else is the sign-in form.
  const pane = $derived.by(() => {
    const p = all.find((x) => x.id === nav.pane) ?? all[0]
    return signedIn || p.settings ? p : { id: 'signin', component: SignIn }
  })
  const page = $derived(pane.id === 'signin' ? null : nav.stack.at(-1))

  // Signing in starts at the albums; signing out leaves the settings where they are.
  let wasSignedIn = null
  $effect(() => {
    if (!music.ready) return
    const now = signedIn
    if (wasSignedIn !== null && now !== wasSignedIn && (now || !pane.settings)) go('albums')
    wasSignedIn = now
  })

  // Toasts move up while the transport bar is shown.
  $effect(() => { document.documentElement.toggleAttribute('data-transport', signedIn) })

  // Search gets the caret each time it is chosen.
  let searchFocus = $state(0)
  function choose(id) {
    go(id)
    if (id === 'search') searchFocus++
  }

  // The menu bar panel can open the window at a pane.
  Events.On('navigate', (e) => {
    const id = Array.isArray(e.data) ? e.data[0] : e.data
    if (all.some((p) => p.id === id)) choose(id)
  })

  function keys(e) {
    const mod = System.IsMac() ? e.metaKey : e.ctrlKey
    if (mod && e.key === ',') {
      // Cmd/Ctrl+, opens the settings, as in every desktop app.
      e.preventDefault()
      choose('server')
    } else if (mod && e.key.toLowerCase() === 'f' && signedIn) {
      e.preventDefault()
      choose('search')
    } else if (e.key === ' ' && !e.metaKey && !e.ctrlKey && !e.altKey && !e.defaultPrevented && !spaceBelongsToTarget(e) && !document.querySelector('.gk-menu, dialog[open]')) {
      // Space plays and pauses, unless typing or pressing a focused control.
      e.preventDefault()
      if (music.np.song) player.toggle()
    }
  }
</script>

<svelte:window onkeydown={keys} />

<AppWindow>
  {#snippet sidebar()}
    <Sidebar>
      {#each sections as s}
        {#if s.settings || signedIn}
          <p class="gk-sidebar-heading">{s.heading}</p>
          {#each s.panes as p}
            <SidebarItem icon={p.icon} label={p.label} tint={p.tint} selected={pane.id === p.id} onclick={() => choose(p.id)} />
          {/each}
        {:else if s.heading === 'Library'}
          <SidebarItem icon={LogIn} label="Sign in" tint="pink" selected={pane.id === 'signin'} onclick={() => choose('albums')} />
        {/if}
      {/each}
    </Sidebar>
  {/snippet}
  <div class="main">
    <div class="stage">
      {#if music.ready}
        {#key pane.id}
          <div class="layer" class:covered={!!page}>
            {#if pane.id === 'search'}<Search focus={searchFocus} />{:else}<pane.component />{/if}
          </div>
        {/key}
        {#if page}
          {#key page}
            <div class="layer">
              {#if page.kind === 'artist'}
                <ArtistPage id={page.id} title={page.title} />
              {:else}
                <Collection kind={page.kind} id={page.id} title={page.title} />
              {/if}
            </div>
          {/key}
        {/if}
      {/if}
    </div>
    {#if signedIn}<TransportBar onopen={() => choose('nowplaying')} />{/if}
  </div>
</AppWindow>
<Toaster />

<style>
  .main { height: 100%; display: flex; flex-direction: column; min-width: 0; container: main / inline-size; }
  .stage { flex: 1; min-height: 0; position: relative; overflow: hidden; }
  .layer { position: absolute; inset: 0; display: flex; flex-direction: column; overflow: hidden; background: var(--bg); }
  .layer > :global(*) { flex: 1; min-height: 0; }
  /* The pane under an opened page stays loaded, so Back returns to the same scroll position. */
  .layer.covered { visibility: hidden; }
  /* Toasts sit above the transport bar. */
  :global(html[data-transport] .gk-toaster) { bottom: 92px; }
</style>
