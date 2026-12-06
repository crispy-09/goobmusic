<!-- Artwork from Go's /cover/ route, with a calm placeholder when there is none or it fails to load. -->
<script>
  import Music from '@lucide/svelte/icons/music'
  import UserRound from '@lucide/svelte/icons/user-round'
  import { coverURL } from '../lib/util.js'

  let { id = '', size = 48, px = 0, round = false, kind = 'music', radius = '' } = $props()

  const src = $derived(coverURL(id, px || size * 2))
  let failed = $state(false)
  $effect(() => { src; failed = false })
</script>

<div
  class="cover"
  class:round
  style="--size: {typeof size === 'number' ? size + 'px' : size}; {radius ? `--r: ${radius}` : ''}"
>
  {#if src && !failed}
    <img {src} alt="" loading="lazy" decoding="async" draggable="false" onerror={() => (failed = true)} />
  {:else if kind === 'artist'}
    <UserRound size="40%" strokeWidth={1.5} aria-hidden="true" />
  {:else}
    <Music size="40%" strokeWidth={1.5} aria-hidden="true" />
  {/if}
</div>

<style>
  .cover {
    width: var(--size); height: var(--size); aspect-ratio: 1; flex: none; overflow: hidden;
    border-radius: var(--r, var(--radius-sm)); background: var(--fill); color: var(--text-3);
    display: grid; place-items: center;
    box-shadow: inset 0 0 0 0.5px color-mix(in srgb, var(--text) 10%, transparent);
  }
  .round { --r: 50%; }
  img { width: 100%; height: 100%; object-fit: cover; display: block; }
</style>
