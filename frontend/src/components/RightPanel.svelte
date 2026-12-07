<!--
  The panel beside the card, on the window's frame (GoobKit's SidePanel): the queue or the lyrics (setting "panel":
  '' closed, 'queue', 'lyrics'), toggled by the transport bar's buttons and Cmd+U / Cmd+L; no tabs. Its header: the
  name, Clear (the queue, with Undo) and the close button. Whether it is open doesn't depend on the page: it stays
  beside Settings too. In narrow windows (`overlay`) it floats over the card and Escape closes it.
-->
<script>
  import { SidePanel } from '@goobkit/ui'
  import QueueList from './QueueList.svelte'
  import Lyrics from './Lyrics.svelte'
  import { settings } from '../lib/settings.svelte.js'
  import { music, setPanel, clearQueue } from '../lib/music.svelte.js'

  let { overlay = false } = $props()

  const lyrics = $derived(settings.panel === 'lyrics')
</script>

<SidePanel
  title={lyrics ? 'Lyrics' : 'Queue'}
  action={lyrics ? undefined : { label: 'Clear', onclick: clearQueue, disabled: !music.queue.items?.length }}
  onclose={() => setPanel('')}
  floating={overlay}
>
  {#if lyrics}<div class="lyrics-box"><Lyrics size="md" /></div>{:else}<QueueList />{/if}
</SidePanel>

<style>
  .lyrics-box { flex: 1; min-height: 0; position: relative; }
  .lyrics-box > :global(.lyrics) { position: absolute; inset: 0; height: auto; }
</style>
