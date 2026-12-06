<!--
  The panel beside the content: the queue or the lyrics (setting "panel": '' closed, 'queue', 'lyrics'), toggled by
  the transport bar's buttons and Cmd+U / Cmd+L. In narrow windows (`overlay`) it floats over the content and
  Escape closes it.
-->
<script>
  import { IconButton, Segmented, pushLayer } from '@goobkit/ui'
  import X from '@lucide/svelte/icons/x'
  import QueueList from './QueueList.svelte'
  import Lyrics from './Lyrics.svelte'
  import { settings } from '../lib/settings.svelte.js'
  import { setPanel } from '../lib/music.svelte.js'

  let { overlay = false } = $props()

  $effect(() => { if (overlay) return pushLayer(() => setPanel('')) })
</script>

<aside class="panel" class:overlay aria-label={settings.panel === 'lyrics' ? 'Lyrics' : 'Queue'}>
  <header>
    <Segmented
      label="Show"
      value={settings.panel}
      onchange={(v) => setPanel(v)}
      options={[{ value: 'lyrics', label: 'Lyrics' }, { value: 'queue', label: 'Queue' }]}
    />
    <span class="grow"></span>
    <IconButton icon={X} label="Close" size="sm" onclick={() => setPanel('')} />
  </header>
  <div class="body">
    {#if settings.panel === 'lyrics'}<Lyrics size="md" />{:else}<QueueList />{/if}
  </div>
</aside>

<style>
  .panel {
    width: var(--panel-width, 320px); flex: none; min-height: 0; display: flex; flex-direction: column;
    background: var(--bg); border-left: 0.5px solid var(--separator);
  }
  .overlay {
    position: absolute; top: 0; right: 0; bottom: 0; z-index: 20; box-shadow: var(--shadow-lg);
    width: min(var(--panel-width, 320px), calc(100% - 48px));
    animation: slide var(--duration) var(--ease);
  }
  @keyframes slide { from { transform: translateX(16px); opacity: 0; } }
  header { flex: none; display: flex; align-items: center; gap: var(--space-4); height: 44px; padding: 0 var(--space-5) 0 var(--space-6); }
  .grow { flex: 1; }
  .body { flex: 1; min-height: 0; display: flex; flex-direction: column; position: relative; }
  .body > :global(.lyrics) { position: absolute; inset: 0; height: auto; }
</style>
