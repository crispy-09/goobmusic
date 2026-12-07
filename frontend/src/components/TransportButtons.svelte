<!--
  Shuffle, previous, play/pause, next and repeat. `size` 'md' (the transport bar) or 'lg' (Now Playing).
-->
<script>
  import { IconButton } from '@goobkit/ui'
  import Play from '@lucide/svelte/icons/play'
  import Pause from '@lucide/svelte/icons/pause'
  import SkipBack from '@lucide/svelte/icons/skip-back'
  import SkipForward from '@lucide/svelte/icons/skip-forward'
  import Shuffle from '@lucide/svelte/icons/shuffle'
  import Repeat from '@lucide/svelte/icons/repeat'
  import Repeat1 from '@lucide/svelte/icons/repeat-1'
  import { music, player } from '../lib/music.svelte.js'

  let { size = 'md' } = $props()

  const np = $derived(music.np)
  const song = $derived(np.song)
  const playing = $derived(np.playback === 'playing' || np.playback === 'buffering')
  const repeatLabel = $derived({ off: 'Repeat', all: 'Repeat all', one: 'Repeat one' }[np.repeat] ?? 'Repeat')
  const small = $derived(size === 'lg' ? 'md' : 'sm')
</script>

<div class="buttons {size}">
  <IconButton icon={Shuffle} label={np.shuffle ? 'Shuffle is on' : 'Shuffle'} pressed={np.shuffle} size={small} onclick={() => player.setShuffle(!np.shuffle)} />
  <IconButton icon={SkipBack} label="Previous" disabled={!song || !np.canPrevious} onclick={player.previous} />
  <IconButton icon={playing ? Pause : Play} label={playing ? 'Pause' : 'Play'} variant="round-accent" size={size === 'lg' ? 'lg' : 'md'} disabled={!song} onclick={player.toggle} />
  <IconButton icon={SkipForward} label="Next" disabled={!song || !np.canNext} onclick={player.next} />
  <IconButton icon={np.repeat === 'one' ? Repeat1 : Repeat} label={repeatLabel} pressed={np.repeat !== 'off'} size={small} onclick={player.cycleRepeat} />
</div>

<style>
  .buttons { display: flex; align-items: center; justify-content: center; gap: var(--space-4); }
  .lg { gap: var(--space-6); }
  /* A pressed toggle (shuffle, repeat) gets a dot under it, so "on" doesn't rest on colour alone. */
  .buttons :global(.gk-icon-button[aria-pressed='true']) { position: relative; }
  .buttons :global(.gk-icon-button[aria-pressed='true'])::after {
    content: ''; position: absolute; left: 50%; bottom: -3px; width: 4px; height: 4px; margin-left: -2px;
    border-radius: var(--radius-full); background: currentColor;
  }
</style>
