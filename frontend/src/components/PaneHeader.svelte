<!--
  The bar at the top of a library pane: Back (on pages opened from a pane), the title and the pane's controls.
  It sits over the window's drag strip and drags the window itself; its controls don't.
-->
<script>
  import { IconButton } from '@goobkit/ui'
  import ChevronLeft from '@lucide/svelte/icons/chevron-left'

  let { title = '', onback = undefined, showTitle = true, actions = undefined } = $props()
</script>

<header class="gk-drag">
  {#if onback}<IconButton icon={ChevronLeft} label="Back" onclick={onback} />{/if}
  <h1 class:hidden={!showTitle} class:small={!!onback}>{title}</h1>
  {#if actions}<div class="actions">{@render actions()}</div>{/if}
</header>

<style>
  header {
    position: relative; z-index: 3; flex: none; display: flex; align-items: center; gap: var(--space-4);
    height: max(52px, var(--gk-titlebar)); padding: 0 var(--space-6) 0 var(--space-7);
  }
  header:has(:global(.gk-icon-button:first-child)) { padding-left: var(--space-5); }
  header :global(button), header :global(input), header :global([role='slider']) { --wails-draggable: no-drag; }
  h1 {
    flex: 1; min-width: 0; margin: 0; font-size: var(--text-2xl); font-weight: var(--weight-semibold);
    overflow: hidden; text-overflow: ellipsis; white-space: nowrap; transition: opacity var(--duration);
  }
  h1.small { font-size: var(--text-lg); }
  h1.hidden { opacity: 0; }
  .actions { flex: none; display: flex; align-items: center; gap: var(--space-3); min-width: 0; }
</style>
