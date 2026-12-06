<!--
  The main window. The sidebar holds the library (and the user's playlists); the top bar has Back/Forward, the
  search field and Settings; the content area shows one route at a time (lib/nav), with the right panel (queue or
  lyrics) beside it and the transport bar along the bottom. Now Playing and Settings are full views over the
  content. Until there is a login, the content area is the sign-in form (Settings stay reachable).
  Narrow windows: the sidebar shows icons only, and the right panel floats over the content.
-->
<script>
  import { AppWindow, Toaster, onEscape } from '@goobkit/ui'
  import { Events, System } from '@wailsio/runtime'
  import AppSidebar from './components/AppSidebar.svelte'
  import TopBar from './components/TopBar.svelte'
  import TransportBar from './components/TransportBar.svelte'
  import RightPanel from './components/RightPanel.svelte'
  import NowPlayingView from './components/NowPlayingView.svelte'
  import SettingsView from './components/SettingsView.svelte'
  import ShortcutsSheet from './components/ShortcutsSheet.svelte'
  import Empty from './components/Empty.svelte'
  import SignIn from './panes/SignIn.svelte'
  import { music, player, startMusic, togglePanel } from './lib/music.svelte.js'
  import { nav, navigate, back, forward, openOverlay, views, sameRoute } from './lib/nav.svelte.js'
  import { settings, setSetting } from './lib/settings.svelte.js'
  import { showArtAccent } from './lib/accent.js'
  import { coverColor } from './lib/tint.js'
  import { modCommand } from './lib/keys.js'
  import { spaceBelongsToTarget, isTyping } from './lib/util.js'

  // The views come from views/index.js; loaded through a glob so the window still builds without it.
  const viewModule = Object.values(import.meta.glob('./views/index.js', { eager: true }))[0]
  const viewComponents = viewModule?.viewComponents ?? {}

  startMusic()
  const mac = System.IsMac() || /Macintosh/.test(navigator.userAgent)

  const signedIn = $derived(music.account.signedIn)

  // --- the last page, reopened at start and kept as the user moves ---
  const savedRoute = settings.lastRoute
  const restored = !!savedRoute && views.includes(savedRoute.view)
  if (restored) nav.route = { ...savedRoute }
  let saveTimer = 0
  $effect(() => {
    const r = $state.snapshot(nav.route)
    clearTimeout(saveTimer)
    saveTimer = setTimeout(() => { if (!sameRoute(r, settings.lastRoute)) setSetting('lastRoute', r) }, 500)
  })

  // Signing in (not at start) opens Home with a fresh history, unless nothing was opened yet since the last page
  // was put back (signing in again after a start without the login).
  let wasSignedIn = null
  $effect(() => {
    if (!music.ready) return
    const now = signedIn
    if (wasSignedIn === false && now && !(restored && !nav.past.length && sameRoute(nav.route, savedRoute))) {
      nav.past = []
      nav.future = []
      nav.overlay = null
      nav.route = { view: 'home' }
    }
    wasSignedIn = now
  })

  // --- layout by window width ---
  let width = $state(window.innerWidth)
  const compact = $derived(width < 780)
  const sidebarWidth = $derived(compact ? 72 : 220)
  // The panel docks beside the content while the content keeps at least 460 px; else it floats over it.
  const panelFloats = $derived(width - sidebarWidth - 320 < 460)
  // Over Settings the panel is hidden; over Now Playing (which shows the lyrics itself) only the queue floats.
  const panelOpen = $derived(
    signedIn && (settings.panel === 'queue' || settings.panel === 'lyrics') && nav.overlay !== 'settings' &&
      !(nav.overlay === 'nowplaying' && settings.panel === 'lyrics'),
  )
  const panelFloating = $derived(panelFloats || nav.overlay === 'nowplaying')

  // Toasts move up while the transport bar is shown.
  $effect(() => { document.documentElement.toggleAttribute('data-transport', signedIn) })

  // --- artwork colours: the whole app's accent follows the song (setting "artworkColors" = 'app') ---
  let accentSeq = 0
  $effect(() => {
    const cover = settings.artworkColors === 'app' ? music.np.song?.coverArt : ''
    const n = ++accentSeq
    if (!cover) return showArtAccent(null)
    coverColor(cover).then((c) => { if (n === accentSeq) showArtAccent(c) })
  })

  // --- the search field, shortcuts sheet ---
  let search = $state(null)
  let shortcutsOpen = $state(false)
  function focusSearch() {
    if (!signedIn) return
    search?.focus()
    search?.select()
  }

  // The menu bar panel can open the window at Now Playing.
  Events.On('navigate', (e) => {
    const what = Array.isArray(e.data) ? e.data[0] : e.data
    if (what === 'nowplaying' && music.np.song) nav.overlay = 'nowplaying'
    else if (what === 'settings') openOverlay('settings', 'server')
  })

  // Escape with nothing else open (menus, dialogs, the search field and the floating panel take it first): close
  // Now Playing or Settings.
  onEscape(() => { if (nav.overlay) nav.overlay = null })

  function keys(e) {
    if (e.defaultPrevented || e.isComposing) return
    const cmd = modCommand(e, mac)
    if (cmd) {
      // In a field, Cmd+←/→ move the caret.
      if ((cmd === 'previous' || cmd === 'next') && isTyping(e)) return
      if (document.querySelector('dialog[open]') && cmd !== 'shortcuts') return
      e.preventDefault()
      if (cmd === 'settings') openOverlay('settings', nav.overlay === 'settings' ? undefined : 'server')
      else if (cmd === 'search') focusSearch()
      else if (cmd === 'back') back()
      else if (cmd === 'forward') forward()
      else if (cmd === 'lyrics' && signedIn) togglePanel('lyrics')
      else if (cmd === 'queue' && signedIn) togglePanel('queue')
      else if (cmd === 'shortcuts') shortcutsOpen = !shortcutsOpen
      else if (cmd === 'previous' && music.np.song) player.previous()
      else if (cmd === 'next' && music.np.song && music.np.canNext) player.next()
    } else if (e.key === ' ' && !e.metaKey && !e.ctrlKey && !e.altKey && !spaceBelongsToTarget(e) && !document.querySelector('.gk-menu, dialog[open]')) {
      // Space plays and pauses, unless typing or pressing a focused control.
      e.preventDefault()
      if (music.np.song) player.toggle()
    }
  }

  // The mouse's back and forward buttons.
  function mouse(e) {
    if (e.button === 3 || e.button === 4) {
      e.preventDefault()
      if (e.button === 3) back()
      else forward()
    }
  }

  const View = $derived(viewComponents[nav.route.view])
</script>

<svelte:window onkeydown={keys} onmouseup={mouse} bind:innerWidth={width} />

<AppWindow {sidebarWidth}>
  {#snippet sidebar()}<AppSidebar {compact} />{/snippet}
  {#snippet toolbar()}<TopBar bind:search {signedIn} {compact} />{/snippet}
  <div class="main" class:compact>
    <div class="row">
      <div class="stage">
        {#if music.ready}
          {#if !signedIn}
            <SignIn />
          {:else if View}
            {#key nav.route}
              <div class="view"><View route={nav.route} /></div>
            {/key}
          {:else}
            <Empty text="This page isn't available." />
          {/if}
        {/if}
      </div>
      {#if panelOpen && !panelFloating}<RightPanel />{/if}
      {#if nav.overlay === 'nowplaying' && signedIn}<NowPlayingView />{/if}
      {#if nav.overlay === 'settings'}<SettingsView onshortcuts={() => (shortcutsOpen = true)} />{/if}
      {#if panelOpen && panelFloating}<RightPanel overlay />{/if}
    </div>
    {#if signedIn}<TransportBar />{/if}
  </div>
</AppWindow>
<ShortcutsSheet bind:open={shortcutsOpen} />
<Toaster />

<style>
  /* The content area: the top bar already sits under the traffic lights, so nothing in here leaves room for them. */
  .main {
    --gk-titlebar: 0px; --content-pad: var(--space-7); --topbar-height: 44px;
    height: 100%; display: flex; flex-direction: column; min-width: 0; container: main / inline-size;
  }
  :global(html[data-titlebar='inset']) .main { --topbar-height: 52px; }
  .main.compact { --content-pad: var(--space-6); }
  .row { flex: 1; min-height: 0; display: flex; position: relative; }
  .stage { flex: 1; min-width: 0; min-height: 0; position: relative; overflow: hidden; container: content / inline-size; }
  .view { position: absolute; inset: 0; display: flex; flex-direction: column; overflow: hidden; background: var(--bg); }
  .view > :global(*) { flex: 1; min-height: 0; }
  /* Toasts sit above the transport bar. */
  :global(html[data-transport] .gk-toaster) { bottom: 96px; }
</style>
