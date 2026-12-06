<!--
  The macOS menu bar panel: the same web UI in a small NSPanel under the menu bar icon. It is created hidden at
  start and kept loaded, so it opens at once. Typing goes straight to the search field; ↑/↓ move through the list,
  Enter opens the main window there; Escape closes an open menu first, then the panel.
-->
<script>
  import { SearchField, ListRow, IconButton, onEscape, listNav } from '@goobkit/ui'
  import { Events, Window } from '@wailsio/runtime'
  import AppWindowIcon from '@lucide/svelte/icons/app-window'
  import Settings from '@lucide/svelte/icons/settings'
  import Power from '@lucide/svelte/icons/power'
  import House from '@lucide/svelte/icons/house'

  const places = [
    { id: 'home', title: 'Home', subtitle: 'Open the window', icon: House },
    { id: 'general', title: 'General', subtitle: 'Theme, menu bar, startup', icon: Settings },
  ]

  let search = $state(null)
  let query = $state('')
  let chosen = $state(0)
  const shown = $derived(places.filter((p) => p.title.toLowerCase().includes(query.trim().toLowerCase())))
  $effect(() => { query; chosen = 0 })

  const open = (pane) => Events.Emit('panel:open-main', pane)

  // Each time the panel opens: start fresh, with the caret in the search field.
  Events.On('panel:shown', () => {
    query = ''
    chosen = 0
    document.querySelector('.places')?.scrollTo(0, 0)
    search?.focus()
  })
  // Nothing open inside the panel: Escape hides it.
  onEscape(() => Window.Hide())

  function fieldKeys(e) {
    if (e.key === 'ArrowDown' && shown.length) {
      e.preventDefault()
      document.querySelector('.places [role="option"]')?.focus()
    } else if (e.key === 'Enter' && shown[chosen]) {
      open(shown[chosen].id)
    }
  }
</script>

<div class="panel">
  <header>
    <span class="title">GoobKit Template</span>
    <IconButton icon={AppWindowIcon} label="Open window" size="sm" onclick={() => open('home')} />
    <IconButton icon={Settings} label="Settings" size="sm" onclick={() => open('general')} />
    <IconButton icon={Power} label="Quit" size="sm" onclick={() => Events.Emit('app:quit')} />
  </header>
  <div class="search"><SearchField bind:value={query} bind:ref={search} onkeydown={fieldKeys} /></div>
  <div class="places gk-scroll" role="listbox" aria-label="Places" use:listNav={{ select: false }}>
    {#each shown as p, i (p.id)}
      <ListRow
        title={p.title}
        subtitle={p.subtitle}
        selected={i === chosen}
        onclick={() => open(p.id)}
        onfocus={() => (chosen = i)}
      >
        {#snippet leading()}<p.icon size={16} strokeWidth={2} aria-hidden="true" />{/snippet}
      </ListRow>
    {:else}
      <p class="none">No matches</p>
    {/each}
  </div>
</div>

<style>
  /* The window is transparent with native rounded corners and shadow; the page paints the panel. */
  :global(html[data-surface='panel']), :global(html[data-surface='panel'] body) { background: transparent; }
  .panel { height: 100vh; display: flex; flex-direction: column; background: var(--bg); }
  header { display: flex; align-items: center; gap: var(--space-1); padding: var(--space-4) var(--space-4) var(--space-3) var(--space-6); }
  .title { flex: 1; font-weight: var(--weight-semibold); font-size: var(--text-lg); }
  .search { padding: 0 var(--space-5) var(--space-4); }
  .places { flex: 1; padding: 0 var(--space-4) var(--space-4); display: flex; flex-direction: column; gap: 1px; outline: none; }
  .none { color: var(--text-2); text-align: center; margin-top: var(--space-8); }
</style>
