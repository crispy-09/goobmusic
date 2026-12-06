<!-- The like toggle for a song: a heart, filled while liked. `onchange(song, on)` follows a change the server took. -->
<script>
  import { IconButton } from '@goobkit/ui'
  import Heart from '@lucide/svelte/icons/heart'
  import { isLiked, setLiked } from '../lib/library.svelte.js'

  let { song, size = 'md', onchange = undefined } = $props()

  const liked = $derived(isLiked(song))

  async function toggle() {
    const s = song, on = !liked
    if (await setLiked(s, on)) onchange?.(s, on)
  }
</script>

<span class="like" class:liked><IconButton icon={Heart} label={liked ? 'Unlike' : 'Like'} pressed={liked} {size} onclick={toggle} /></span>

<style>
  .like { display: contents; }
  .liked :global(.gk-icon-button svg) { fill: currentColor; }
</style>
