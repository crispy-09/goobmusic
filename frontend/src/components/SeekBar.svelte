<!--
  The seek bar with the times either side: the clock while playing, the dragged position while scrubbing (sent to
  the player when let go). A song of unknown length shows "--:--" and can't be seeked. Its thumb is always shown (GoobKit's `thumb="always"`).
  Used by the transport bar and Now Playing.
-->
<script>
  import { Slider, formatTime } from '@goobkit/ui'
  import { music, clock, player } from '../lib/music.svelte.js'

  const song = $derived(music.np.song)
  const duration = $derived(music.np.duration || song?.duration || 0)
  let scrubbing = $state(null)
  const shown = $derived(scrubbing ?? clock.pos)
</script>

<div class="seek">
  <span class="time">{formatTime(song ? shown : 0)}</span>
  <Slider
    value={shown}
    min={0}
    max={duration || 1}
    label="Position"
    valueText={duration > 0 ? `${formatTime(shown)} of ${formatTime(duration)}` : 'Length unknown'}
    disabled={!song || !duration}
    thumb="always"
    oninput={(v) => (scrubbing = v)}
    onchange={(v) => { scrubbing = null; player.seek(v) }}
  />
  <span class="time end">{!song ? '0:00' : duration > 0 ? formatTime(duration) : '--:--'}</span>
</div>

<style>
  .seek { display: grid; grid-template-columns: 40px 1fr 40px; align-items: center; gap: var(--space-4); min-width: 0; }
  .time { font-size: var(--text-sm); color: var(--text-2); font-variant-numeric: tabular-nums; text-align: right; }
  .time.end { text-align: left; }
</style>
