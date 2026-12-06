<!--
  The bar along the bottom of the main window: what is playing, the transport buttons with shuffle and repeat, the
  seek bar with times, and the volume (the "volume" setting, which the player follows). When playback stopped
  because of a problem, the problem takes the artist's line; Play tries again. A song of unknown length shows
  "--:--" and can't be seeked.
  Built from GoobKit's IconButton, Slider and tooltip: GoobKit's Transport has no horizontal bar layout, shuffle,
  repeat or volume yet (docs/feedback.md says what it would need to replace this).
-->
<script>
  import { IconButton, Slider, formatTime, tooltip } from '@goobkit/ui'
  import Play from '@lucide/svelte/icons/play'
  import Pause from '@lucide/svelte/icons/pause'
  import SkipBack from '@lucide/svelte/icons/skip-back'
  import SkipForward from '@lucide/svelte/icons/skip-forward'
  import Shuffle from '@lucide/svelte/icons/shuffle'
  import Repeat from '@lucide/svelte/icons/repeat'
  import Repeat1 from '@lucide/svelte/icons/repeat-1'
  import Volume2 from '@lucide/svelte/icons/volume-2'
  import Volume1 from '@lucide/svelte/icons/volume-1'
  import VolumeX from '@lucide/svelte/icons/volume-x'
  import Cover from './Cover.svelte'
  import { music, clock, player } from '../lib/music.svelte.js'
  import { settings, setSetting } from '../lib/settings.svelte.js'

  let { onopen = undefined } = $props()

  const np = $derived(music.np)
  const song = $derived(np.song)
  const playing = $derived(np.playback === 'playing' || np.playback === 'buffering')
  const duration = $derived(np.duration || song?.duration || 0)
  const problem = $derived(np.problem)

  let scrubbing = $state(null)
  const shown = $derived(scrubbing ?? clock.pos)

  const repeatLabel = $derived({ off: 'Repeat', all: 'Repeat all', one: 'Repeat one' }[np.repeat] ?? 'Repeat')

  // Volume: shown at once, sent to Go at most every 80 ms while dragging, and once more when let go.
  let lastSent = 0
  let pending = 0
  let unmuted = 0.8
  function volume(v, final) {
    settings.volume = v
    clearTimeout(pending)
    const send = () => { lastSent = Date.now(); setSetting('volume', v) }
    if (final || Date.now() - lastSent > 80) send()
    else pending = setTimeout(send, 80)
  }
  function toggleMute() {
    if (settings.volume > 0) { unmuted = settings.volume; volume(0, true) }
    else volume(unmuted || 0.8, true)
  }
  const VolumeIcon = $derived(settings.volume <= 0 ? VolumeX : settings.volume < 0.5 ? Volume1 : Volume2)
</script>

<footer class="bar">
  <div class="now">
    {#if song}
      <button type="button" class="art" onclick={onopen} aria-label="Show Now Playing">
        <Cover id={song.coverArt} size={44} px={100} />
      </button>
      <div class="text">
        <span class="title" use:tooltip={song.title}>{song.title || 'Untitled'}</span>
        {#if problem}
          <span class="artist problem" role="status" use:tooltip={problem}>{problem}</span>
        {:else}
          <span class="artist" use:tooltip={song.artist}>{song.artist}</span>
        {/if}
      </div>
    {:else}
      <Cover size={44} />
      <div class="text"><span class="idle">Not playing</span></div>
    {/if}
  </div>

  <div class="middle">
    <div class="buttons">
      <IconButton icon={Shuffle} label={np.shuffle ? 'Shuffle is on' : 'Shuffle'} pressed={np.shuffle} size="sm" onclick={() => player.setShuffle(!np.shuffle)} />
      <IconButton icon={SkipBack} label="Previous" disabled={!song || !np.canPrevious} onclick={player.previous} />
      <IconButton
        icon={playing ? Pause : Play}
        label={playing ? 'Pause' : 'Play'}
        variant="round-accent"
        disabled={!song}
        onclick={player.toggle}
      />
      <IconButton icon={SkipForward} label="Next" disabled={!song || !np.canNext} onclick={player.next} />
      <IconButton icon={np.repeat === 'one' ? Repeat1 : Repeat} label={repeatLabel} pressed={np.repeat !== 'off'} size="sm" onclick={player.cycleRepeat} />
    </div>
    <div class="seek">
      <span class="time">{formatTime(song ? shown : 0)}</span>
      <Slider
        value={shown}
        min={0}
        max={duration || 1}
        label="Position"
        valueText={duration > 0 ? `${formatTime(shown)} of ${formatTime(duration)}` : 'Length unknown'}
        disabled={!song || !duration}
        oninput={(v) => (scrubbing = v)}
        onchange={(v) => { scrubbing = null; player.seek(v) }}
      />
      <span class="time end">{!song ? '0:00' : duration > 0 ? formatTime(duration) : '--:--'}</span>
    </div>
  </div>

  <div class="volume">
    <IconButton icon={VolumeIcon} label={settings.volume > 0 ? 'Mute' : 'Unmute'} size="sm" onclick={toggleMute} />
    <div class="vol-slider">
      <Slider
        value={settings.volume}
        min={0}
        max={1}
        step={0.01}
        label="Volume"
        valueText="{Math.round(settings.volume * 100)}%"
        oninput={(v) => volume(v, false)}
        onchange={(v) => volume(v, true)}
      />
    </div>
  </div>
</footer>

<style>
  .bar {
    flex: none; display: grid; grid-template-columns: minmax(120px, 1fr) minmax(240px, 420px) minmax(0, 1fr); align-items: center;
    gap: var(--space-6); height: 76px; padding: 0 var(--space-6); border-top: 0.5px solid var(--separator); background: var(--bg);
  }
  .now { display: flex; align-items: center; gap: var(--space-5); min-width: 0; }
  .art { padding: 0; border: none; background: none; border-radius: var(--radius-sm); flex: none; }
  .art:hover :global(.cover) { filter: brightness(0.9); }
  .text { min-width: 0; display: flex; flex-direction: column; }
  .title, .artist { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .title { font-size: var(--text-md); font-weight: var(--weight-semibold); }
  .artist { font-size: var(--text-sm); color: var(--text-2); }
  .idle { font-size: var(--text-md); color: var(--text-2); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .middle { display: flex; flex-direction: column; align-items: stretch; gap: var(--space-1); min-width: 0; }
  .buttons { display: flex; align-items: center; justify-content: center; gap: var(--space-4); }
  .seek { display: grid; grid-template-columns: 40px 1fr 40px; align-items: center; gap: var(--space-4); }
  .time { font-size: var(--text-xs); color: var(--text-2); font-variant-numeric: tabular-nums; text-align: right; }
  .time.end { text-align: left; }
  .volume { display: flex; align-items: center; justify-content: flex-end; gap: var(--space-3); }
  .vol-slider { flex: 0 1 110px; min-width: 60px; }
  /* Narrow windows: the volume keeps only its button, so the song's name has room. */
  @container main (max-width: 680px) {
    .bar { grid-template-columns: minmax(0, 1fr) minmax(200px, 280px) auto; gap: var(--space-5); padding: 0 var(--space-5); }
    .buttons { gap: var(--space-2); }
    .vol-slider { display: none; }
  }
</style>
