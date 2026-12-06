<!--
  A small cover for a list row. On the song playing it carries a badge in the accent colour, and screen readers hear
  "Playing" or "Paused" (`state`; empty for any other song).
-->
<script>
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import Cover from './Cover.svelte'

  let { id = '', size = 36, px = 80, state = '' } = $props()
</script>

<div class="art">
  <Cover {id} {size} {px} />
  {#if state}
    <span class="badge"><AudioLines size={14} strokeWidth={2.25} aria-hidden="true" /></span>
    <span class="gk-visually-hidden">{state}</span>
  {/if}
</div>

<style>
  .art { position: relative; }
  /* A solid accent badge, so the icon stays visible on any artwork (white on the accent is at least 4.5:1). */
  .badge {
    position: absolute; inset: 0; margin: auto; width: 24px; height: 24px; border-radius: var(--radius-full);
    display: grid; place-items: center; background: var(--accent); color: var(--on-accent); box-shadow: var(--shadow-sm);
  }
  /* On a selected (accent) row, a ring keeps the badge apart from the row. */
  :global(.selected) .badge { box-shadow: 0 0 0 1.5px var(--on-accent); }
</style>
