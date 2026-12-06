<!-- The main window: a sidebar of panes and the chosen pane. A new app replaces Home with its own content. -->
<script>
  import { AppWindow, Sidebar, SidebarItem, Toaster } from '@goobkit/ui'
  import { Events, System } from '@wailsio/runtime'
  import House from '@lucide/svelte/icons/house'
  import Settings from '@lucide/svelte/icons/settings'
  import Home from './panes/Home.svelte'
  import General from './panes/General.svelte'

  const panes = [
    { id: 'home', label: 'Home', icon: House, tint: 'blue', component: Home },
    { id: 'general', label: 'General', icon: Settings, tint: 'gray', component: General, settings: true },
  ]
  let current = $state('home')
  const pane = $derived(panes.find((p) => p.id === current) ?? panes[0])

  // The menu bar panel can open the window at a pane.
  Events.On('navigate', (e) => { if (panes.some((p) => p.id === e.data)) current = e.data })

  // Cmd/Ctrl+, opens the settings, as in every desktop app.
  function keys(e) {
    if ((System.IsMac() ? e.metaKey : e.ctrlKey) && e.key === ',') {
      e.preventDefault()
      current = 'general'
    }
  }
</script>

<svelte:window onkeydown={keys} />

<AppWindow>
  {#snippet sidebar()}
    <Sidebar>
      {#each panes.filter((p) => !p.settings) as p}
        <SidebarItem icon={p.icon} label={p.label} tint={p.tint} selected={current === p.id} onclick={() => (current = p.id)} />
      {/each}
      <p class="gk-sidebar-heading">Settings</p>
      {#each panes.filter((p) => p.settings) as p}
        <SidebarItem icon={p.icon} label={p.label} tint={p.tint} selected={current === p.id} onclick={() => (current = p.id)} />
      {/each}
    </Sidebar>
  {/snippet}
  <pane.component />
</AppWindow>
<Toaster />
