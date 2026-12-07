<!--
  The bar over the content: Back and Forward (the history in lib/nav), the search field (always there; typing opens
  the results page and keeps it up to date without piling up history; Escape clears it), Downloads, the hand-over
  buttons while GoobLink offers a linked phone, and Settings. The bar
  drags the window; its controls don't. Bind `search` to focus the field from a shortcut.
-->
<script>
  import { IconButton, SearchField } from '@goobkit/ui'
  import ChevronLeft from '@lucide/svelte/icons/chevron-left'
  import ChevronRight from '@lucide/svelte/icons/chevron-right'
  import Settings from '@lucide/svelte/icons/settings'
  import CloudOff from '@lucide/svelte/icons/cloud-off'
  import ArrowDownToLine from '@lucide/svelte/icons/arrow-down-to-line'
  import { toast, tooltip } from '@goobkit/ui'
  import { dl, downloads, downloadsOn } from '../lib/downloads.svelte.js'
  import Smartphone from '@lucide/svelte/icons/smartphone'
  import MonitorDown from '@lucide/svelte/icons/monitor-down'
  import { music, moveMusic } from '../lib/music.svelte.js'
  import { settings } from '../lib/settings.svelte.js'
  import { nav, navigate, replace, back, forward, canBack, canForward, openOverlay } from '../lib/nav.svelte.js'

  let { search = $bindable(null), signedIn = true, compact = false } = $props()

  // Once anything is downloaded: a button opening the Downloads view, with a ring that fills while songs download.
  const busy = $derived(dl.status.active.length > 0 || dl.status.waiting > 0 || dl.status.failed > 0)
  const frac = $derived(dl.status.songs + dl.status.waiting > 0 ? dl.status.songs / (dl.status.songs + dl.status.waiting + dl.status.failed) : 0)
  const dlLabel = $derived(
    dl.status.failed && !dl.status.waiting
      ? `Downloads: ${dl.status.failed} couldn’t be downloaded`
      : busy
        ? `Downloads: ${dl.status.waiting} to go${dl.status.paused ? ' (paused)' : ''}`
        : 'Downloads',
  )

  // Hand-over with the phone, through GoobLink: while it offers a linked phone, and each only when it makes sense.
  const device = $derived(settings.phoneButtons && signedIn ? (music.source.devices ?? []).find((d) => d.reachable) : null)
  const toPhone = $derived(!!device && music.np.playback === 'playing')
  const fromPhone = $derived(!!device && device.playing)

  async function tryAgain() {
    if (!(await downloads.checkServer())) toast("Still can't reach the server.", {})
  }

  // The field shows the query of the results page; leaving that page empties it.
  let q = $state('')
  $effect(() => { q = nav.route.view === 'search' ? (nav.route.q ?? '') : '' })

  function typed(e) {
    const v = e.currentTarget.value
    q = v
    if (nav.route.view === 'search') {
      // Typing on the results page updates it in place (an emptied field leaves an empty results page).
      replace({ view: 'search', q: v })
      if (nav.overlay) nav.overlay = null
    } else if (v.trim()) {
      navigate({ view: 'search', q: v })
    }
  }
  // Escape or the clear button empties the field (GoobKit's SearchField): the results page goes with it.
  $effect(() => {
    if (q === '' && nav.route.view === 'search' && nav.route.q) replace({ view: 'search', q: '' })
  })
</script>

<div class="top" class:compact>
  <div class="history">
    <IconButton icon={ChevronLeft} label="Back" disabled={!canBack()} onclick={back} />
    <IconButton icon={ChevronRight} label="Forward" disabled={!canForward()} onclick={forward} />
  </div>
  {#if signedIn}
    <div class="search">
      <SearchField bind:ref={search} bind:value={q} placeholder="Songs, albums, artists" label="Search the library" oninput={typed} />
    </div>
  {/if}
  <span class="grow"></span>
  {#if signedIn && !dl.online}
    <button type="button" class="offline" use:tooltip={"The server can't be reached. Downloaded music still plays. Click to try again."} onclick={tryAgain}>
      <CloudOff size={15} strokeWidth={2} aria-hidden="true" /><span>Offline</span>
    </button>
  {/if}
  {#if signedIn && downloadsOn() && (busy || dl.status.collections.length || nav.route.view === 'downloads')}
    <button
      type="button"
      class="dl"
      class:on={nav.route.view === 'downloads'}
      aria-label={dlLabel}
      use:tooltip={dlLabel}
      onclick={() => navigate({ view: 'downloads' })}
    >
      <svg width="28" height="28" viewBox="0 0 28 28" aria-hidden="true">
        {#if busy}
          <circle cx="14" cy="14" r="12" fill="none" stroke="currentColor" stroke-opacity="0.25" stroke-width="2" />
          <circle cx="14" cy="14" r="12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" pathLength="100"
            stroke-dasharray="{Math.max(3, frac * 100)} 100" transform="rotate(-90 14 14)" />
        {/if}
      </svg>
      <ArrowDownToLine size={15} strokeWidth={2} />
    </button>
  {/if}
  {#if fromPhone}
    <IconButton icon={MonitorDown} label="Play here what the phone plays" onclick={() => moveMusic(device, 'source')} />
  {/if}
  {#if toPhone}
    <IconButton icon={Smartphone} label="Play on the phone" onclick={() => moveMusic(device, 'device')} />
  {/if}
  <IconButton icon={Settings} label="Settings" pressed={nav.overlay === 'settings'} onclick={() => openOverlay('settings')} />
</div>

<style>
  .top { display: flex; align-items: center; gap: var(--space-4); width: 100%; min-width: 0; }
  /* Back and Forward sit over the sidebar, after the traffic lights (FrameWindow's --lights), so the search field
     starts where the card does. With icons only in the sidebar they simply come first. */
  .history {
    display: flex; gap: var(--space-2); flex: none; box-sizing: border-box;
    width: calc(var(--sidebar-width) - var(--space-4)); padding-left: var(--lights);
  }
  .compact .history { width: auto; }
  .search { flex: 0 1 340px; min-width: 120px; }
  .grow { flex: 1; }
  .offline {
    display: inline-flex; align-items: center; gap: var(--space-2); height: 28px; padding: 0 var(--space-4);
    border: none; border-radius: var(--radius-full); background: var(--fill); color: var(--text-2);
    font: inherit; font-size: var(--text-md); flex: none;
  }
  .offline:hover { color: var(--text); background: var(--hover); }
  .dl {
    position: relative; width: 32px; height: 32px; display: grid; place-items: center; flex: none;
    border: none; border-radius: var(--radius-md); background: none; color: var(--text-2);
  }
  .dl > svg { position: absolute; inset: 2px; }
  .dl:hover { background: var(--hover); color: var(--text); }
  .dl.on { color: var(--accent-text); }
</style>
