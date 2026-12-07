<!--
  Settings as a full view over the content (nav.overlay === 'settings'): its panes listed on the left, the chosen
  pane on the right. Opens at nav.settingsPane (Cmd+, or the top bar's button). The Home pane is the Home editor
  from views/HomeSettings.svelte, loaded only if that file exists. In narrow windows the list shows icons only.
-->
<script>
  import { SidebarItem, SettingsPane, tooltip } from '@goobkit/ui'
  import ServerIcon from '@lucide/svelte/icons/server'
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal'
  import Cast from '@lucide/svelte/icons/cast'
  import Settings from '@lucide/svelte/icons/settings'
  import House from '@lucide/svelte/icons/house'
  import Keyboard from '@lucide/svelte/icons/keyboard'
  import Server from '../panes/Server.svelte'
  import Playback from '../panes/Playback.svelte'
  import ShownIn from '../panes/ShownIn.svelte'
  import General from '../panes/General.svelte'
  import Appearance from '../panes/Appearance.svelte'
  import Downloads from '../panes/Downloads.svelte'
  import ArrowDownToLine from '@lucide/svelte/icons/arrow-down-to-line'
  import Palette from '@lucide/svelte/icons/palette'
  import { nav } from '../lib/nav.svelte.js'

  let { onshortcuts = undefined } = $props()

  // Guarded: the Home editor is another part of the app, and may not be there in every build.
  const homeModules = import.meta.glob('../views/HomeSettings.svelte')
  const homeLoader = Object.values(homeModules)[0]
  let HomeSettings = $state(null)
  homeLoader?.().then((m) => (HomeSettings = m.default)).catch(() => {})

  const panes = [
    { id: 'server', label: 'Server', icon: ServerIcon },
    { id: 'playback', label: 'Playback', icon: SlidersHorizontal },
    { id: 'downloads', label: 'Downloads', icon: ArrowDownToLine },
    { id: 'home', label: 'Home', icon: House },
    { id: 'appearance', label: 'Appearance', icon: Palette },
    { id: 'shownin', label: 'Shown in', icon: Cast },
    { id: 'general', label: 'General', icon: Settings },
  ]
  // Narrow: names hidden, so the items get tooltips.
  let width = $state(1000)
  const compact = $derived(width <= 640)
  const pane = $derived(panes.some((p) => p.id === nav.settingsPane) ? nav.settingsPane : 'server')
</script>

<section class="settings" aria-label="Settings" bind:clientWidth={width}>
  <nav class="list gk-scroll" aria-label="Settings">
    {#each panes as p}
      <span class="item" use:tooltip={compact ? p.label : ''}>
        <SidebarItem icon={p.icon} label={p.label} selected={pane === p.id} onclick={() => (nav.settingsPane = p.id)} />
      </span>
    {/each}
    <span class="grow"></span>
    {#if onshortcuts}
      <span class="item" use:tooltip={compact ? 'Keyboard shortcuts' : ''}>
        <SidebarItem icon={Keyboard} label="Keyboard shortcuts" onclick={onshortcuts} />
      </span>
    {/if}
  </nav>
  <div class="pane">
    {#key pane}
      {#if pane === 'server'}<Server />
      {:else if pane === 'playback'}<Playback />
      {:else if pane === 'downloads'}<Downloads />
      {:else if pane === 'shownin'}<ShownIn />
      {:else if pane === 'general'}<General />
      {:else if pane === 'appearance'}<Appearance />
      {:else if pane === 'home'}
        <SettingsPane title="Home">
          {#if HomeSettings}<HomeSettings />{:else}<p class="quiet">The Home settings aren't available.</p>{/if}
        </SettingsPane>
      {/if}
    {/key}
  </div>
</section>

<style>
  /* Over the page, in the card: the card's own colour, the panes listed left of a hairline. The panes are GoobKit
     SettingsPanes, which inside the card draw no background and put their groups on --card-group. */
  .settings { position: absolute; inset: 0; z-index: 10; display: flex; background: var(--bg); container: settings / inline-size; }
  .list {
    width: 200px; flex: none; display: flex; flex-direction: column; gap: 1px; padding: var(--space-6) var(--space-4);
    border-right: 0.5px solid var(--separator);
  }
  .item { display: block; flex: none; }
  .grow { flex: 1; min-height: var(--space-6); }
  .pane { flex: 1; min-width: 0; min-height: 0; }
  .quiet { margin: 0; color: var(--text-2); }
  @container settings (max-width: 640px) {
    .list { width: 56px; padding: var(--space-6) var(--space-3); }
    .list :global(.gk-sidebar-item) { justify-content: center; padding: 0; }
    .list :global(.gk-sidebar-item .label) { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
  }
</style>
