<!--
  The panel beside the card, on the window's frame: the queue or the lyrics (setting "panel": '' closed, 'queue',
  'lyrics'), toggled by the transport bar's buttons and Cmd+U / Cmd+L; no tabs. Its header: the name, Clear (the
  queue, with Undo) and the close button. In narrow windows (`overlay`) it floats over the card and Escape closes it.
-->
<script>
  import { IconButton, pushLayer } from '@goobkit/ui'
  import X from '@lucide/svelte/icons/x'
  import QueueList from './QueueList.svelte'
  import Lyrics from './Lyrics.svelte'
  import { settings } from '../lib/settings.svelte.js'
  import { music, setPanel, clearQueue } from '../lib/music.svelte.js'

  let { overlay = false } = $props()

  $effect(() => { if (overlay) return pushLayer(() => setPanel('')) })
</script>

<aside class="panel" class:overlay aria-label={settings.panel === 'lyrics' ? 'Lyrics' : 'Queue'}>
  <header>
    <h2>{settings.panel === 'lyrics' ? 'Lyrics' : 'Queue'}</h2>
    <span class="grow"></span>
    {#if settings.panel !== 'lyrics'}
      <button type="button" class="text-button" disabled={!music.queue.items?.length} onclick={clearQueue}>Clear</button>
    {/if}
    <IconButton icon={X} label="Close" size="sm" onclick={() => setPanel('')} />
  </header>
  <div class="body">
    {#if settings.panel === 'lyrics'}<Lyrics size="md" />{:else}<QueueList />{/if}
  </div>
</aside>

<style>
  /* Docked: on the frame, no background or line of its own. */
  .panel {
    width: var(--panel-width, 320px); flex: none; min-height: 0; display: flex; flex-direction: column;
  }
  /* Floating (narrow windows): a raised sheet over the card's right edge. */
  .overlay {
    position: absolute; top: 0; right: var(--space-5); bottom: var(--space-2); z-index: 20;
    width: min(var(--panel-width, 320px), calc(100% - 64px));
    background: var(--raised); border: 1px solid var(--card-border); border-radius: var(--radius-xl); box-shadow: var(--shadow-lg);
    overflow: hidden; animation: slide var(--duration) var(--ease);
  }
  @keyframes slide { from { transform: translateX(16px); opacity: 0; } }
  header { flex: none; display: flex; align-items: center; gap: var(--space-3); height: 44px; padding: 0 var(--space-4) 0 var(--space-6); }
  h2 { margin: 0; font-size: var(--text-lg); font-weight: var(--weight-semibold); color: var(--text); }
  .grow { flex: 1; }
  .text-button {
    border: none; background: none; padding: var(--space-2) var(--space-4); border-radius: var(--radius-md);
    font-size: var(--text-md); font-weight: var(--weight-medium); color: var(--text-2);
  }
  .text-button:hover:not(:disabled) { background: var(--hover); color: var(--text); }
  .text-button:disabled { opacity: 0.45; }
  .body { flex: 1; min-height: 0; display: flex; flex-direction: column; position: relative; }
  .body > :global(.lyrics) { position: absolute; inset: 0; height: auto; }
</style>
