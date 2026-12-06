<!--
  A song's download state, for the status slot of song rows: downloaded (an arrow in a circle), downloading (a ring
  that fills), waiting (a dashed circle) or failed (an alert). Nothing when the song isn't kept. One colour: the
  row's secondary text colour.
-->
<script>
  import { tooltip } from '@goobkit/ui'
  import CircleArrowDown from '@lucide/svelte/icons/circle-arrow-down'
  import CircleDashed from '@lucide/svelte/icons/circle-dashed'
  import CircleAlert from '@lucide/svelte/icons/circle-alert'
  import { dl, songState } from '../lib/downloads.svelte.js'

  let { song, size = 15 } = $props()

  const state = $derived(songState(song))
  const frac = $derived.by(() => {
    if (state !== 'active') return 0
    const a = dl.status.active.find((x) => x.id === song.id)
    return a && a.total > 0 ? Math.min(1, a.done / a.total) : 0
  })
  const label = $derived({ done: 'Downloaded', active: 'Downloading', waiting: 'Waiting to download', failed: "Couldn't download" }[state] ?? '')
</script>

{#if state}
  <span class="mark" use:tooltip={label} role="img" aria-label={label}>
    {#if state === 'done'}
      <CircleArrowDown size={size} strokeWidth={2} />
    {:else if state === 'active'}
      <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true">
        <circle cx="12" cy="12" r="9" fill="none" stroke="currentColor" stroke-opacity="0.3" stroke-width="2.5" />
        <circle cx="12" cy="12" r="9" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round"
          pathLength="100" stroke-dasharray="{Math.max(4, frac * 100)} 100" transform="rotate(-90 12 12)" />
      </svg>
    {:else if state === 'waiting'}
      <CircleDashed size={size} strokeWidth={2} />
    {:else}
      <CircleAlert size={size} strokeWidth={2} />
    {/if}
  </span>
{/if}

<style>
  .mark { display: inline-grid; place-items: center; color: var(--text-2); }
</style>
