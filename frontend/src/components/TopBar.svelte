<!--
  The bar over the content: Back and Forward (the history in lib/nav), the search field (always there; typing opens
  the results page and keeps it up to date without piling up history; Escape clears it), and Settings. The bar
  drags the window; its controls don't. Bind `search` to focus the field from a shortcut.
-->
<script>
  import { IconButton, SearchField } from '@goobkit/ui'
  import ChevronLeft from '@lucide/svelte/icons/chevron-left'
  import ChevronRight from '@lucide/svelte/icons/chevron-right'
  import Settings from '@lucide/svelte/icons/settings'
  import { nav, navigate, replace, back, forward, canBack, canForward, openOverlay } from '../lib/nav.svelte.js'

  let { search = $bindable(null), signedIn = true, compact = false } = $props()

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
  <IconButton icon={Settings} label="Settings" pressed={nav.overlay === 'settings'} onclick={() => openOverlay('settings')} />
</div>

<style>
  .top { display: flex; align-items: center; gap: var(--space-4); width: 100%; min-width: 0; }
  /* With icons only in the sidebar, the buttons keep clear of the traffic lights. */
  :global(html[data-titlebar='inset']) .compact { padding-left: var(--space-4); }
  .history { display: flex; gap: var(--space-1); flex: none; }
  .search { flex: 0 1 320px; min-width: 120px; }
  .grow { flex: 1; }
</style>
