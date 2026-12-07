<!--
  The bar along the bottom of the main window, where playing lives. Left: the cover (opens Now Playing), the title
  (opens the album), the artist (opens the artist) and Like. Middle: the transport buttons with shuffle and repeat,
  and the seek bar with times. Right: the lyrics and queue panel toggles, the volume (the "volume" setting, which
  the player follows; the slider is always shown) and Now Playing. It sits on the window's frame, with no line
  above it. When playback stopped because of a problem, the problem is said in full in place of the seek bar (up
  to two lines); Play tries again. A song of unknown length shows "--:--" and can't be seeked.
  Built from GoobKit's IconButton, Slider and tooltip: GoobKit's Transport has no horizontal bar layout, shuffle,
  repeat or volume yet (docs/feedback.md says what it would need to replace this).
-->
<script>
  import { IconButton, Slider, tooltip } from '@goobkit/ui'
  import Volume2 from '@lucide/svelte/icons/volume-2'
  import Volume1 from '@lucide/svelte/icons/volume-1'
  import VolumeX from '@lucide/svelte/icons/volume-x'
  import MicVocal from '@lucide/svelte/icons/mic-vocal'
  import ListMusic from '@lucide/svelte/icons/list-music'
  import Maximize2 from '@lucide/svelte/icons/maximize-2'
  import Minimize2 from '@lucide/svelte/icons/minimize-2'
  import CircleAlert from '@lucide/svelte/icons/circle-alert'
  import Cover from './Cover.svelte'
  import LikeButton from './LikeButton.svelte'
  import SeekBar from './SeekBar.svelte'
  import TransportButtons from './TransportButtons.svelte'
  import { music, togglePanel } from '../lib/music.svelte.js'
  import { settings, setSetting } from '../lib/settings.svelte.js'
  import { nav, navigate, openOverlay } from '../lib/nav.svelte.js'

  const np = $derived(music.np)
  const song = $derived(np.song)
  const problem = $derived(np.problem)
  const npOpen = $derived(nav.overlay === 'nowplaying')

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
      <button type="button" class="art" class:open={nav.overlay === 'nowplaying'} onclick={() => openOverlay('nowplaying')} use:tooltip={nav.overlay === 'nowplaying' ? 'Close Now Playing' : 'Now Playing'}>
        <Cover id={song.coverArt} size={48} px={100} />
      </button>
      <div class="text">
        {#if song.albumId}
          <button type="button" class="title link" use:tooltip={song.album ? `${song.title} · ${song.album}` : song.title} onclick={() => navigate({ view: 'album', id: song.albumId, title: song.album })}>{song.title || 'Untitled'}</button>
        {:else}
          <span class="title" use:tooltip={song.title}>{song.title || 'Untitled'}</span>
        {/if}
        {#if song.artistId}
          <button type="button" class="artist link" use:tooltip={song.artist} onclick={() => navigate({ view: 'artist', id: song.artistId, title: song.artist })}>{song.artist}</button>
        {:else}
          <span class="artist" use:tooltip={song.artist}>{song.artist}</span>
        {/if}
      </div>
      <span class="like"><LikeButton {song} size="sm" /></span>
    {:else}
      <Cover size={48} />
      <div class="text"><span class="idle">Not playing</span></div>
    {/if}
  </div>

  <div class="middle">
    <TransportButtons />
    {#if song && problem}
      <p class="problem" role="status"><CircleAlert size={13} strokeWidth={2.25} aria-hidden="true" /><span>{problem}</span></p>
    {:else}
      <SeekBar />
    {/if}
  </div>

  <div class="end">
    <IconButton icon={MicVocal} label={settings.panel === 'lyrics' ? 'Hide lyrics' : 'Lyrics'} pressed={settings.panel === 'lyrics'} size="sm" onclick={() => togglePanel('lyrics')} />
    <IconButton icon={ListMusic} label={settings.panel === 'queue' ? 'Hide the queue' : 'Queue'} pressed={settings.panel === 'queue'} size="sm" onclick={() => togglePanel('queue')} />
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
    <IconButton icon={npOpen ? Minimize2 : Maximize2} label={npOpen ? 'Close Now Playing' : 'Now Playing'} pressed={npOpen} size="sm" disabled={!song && !npOpen} onclick={() => openOverlay('nowplaying')} />
  </div>
</footer>

<style>
  /* On the frame: no background or line of its own. */
  .bar {
    flex: none; display: grid; grid-template-columns: minmax(140px, 1fr) minmax(280px, 520px) minmax(0, 1fr); align-items: center;
    gap: var(--space-6); height: 84px; padding: var(--space-2) var(--space-6) var(--space-3) var(--space-6);
    position: relative; z-index: 30;
  }
  .now { display: flex; align-items: center; gap: var(--space-5); min-width: 0; }
  .art { padding: 0; border: none; background: none; border-radius: var(--radius-md); flex: none; }
  .art :global(.cover) { --r: var(--radius-md); }
  .art:hover :global(.cover) { filter: brightness(0.9); }
  .text { min-width: 0; display: flex; flex-direction: column; align-items: flex-start; gap: 1px; }
  .title, .artist { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .link { border: none; background: none; padding: 0; text-align: left; border-radius: var(--radius-xs); }
  .link:hover { text-decoration: underline; }
  .title { font-size: var(--text-base); font-weight: var(--weight-semibold); color: var(--text); }
  .artist { font-size: var(--text-md); color: var(--text-2); }
  .like { flex: none; }
  .idle { font-size: var(--text-md); color: var(--text-2); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .middle { display: flex; flex-direction: column; align-items: stretch; gap: var(--space-2); min-width: 0; }
  /* The problem replaces the seek bar and is never cut: it wraps to a second line in narrow windows. */
  .problem {
    margin: 0; display: flex; align-items: flex-start; justify-content: center; gap: var(--space-3);
    font-size: var(--text-sm); line-height: var(--leading-tight); color: var(--text-2); text-align: left;
  }
  .problem :global(svg) { flex: none; margin-top: 1px; color: var(--danger-text); }
  .end { display: flex; align-items: center; justify-content: flex-end; gap: var(--space-3); min-width: 0; }
  .vol-slider { flex: 0 1 110px; min-width: 56px; margin: 0 var(--space-3) 0 var(--space-1); }
  .vol-slider :global(.gk-slider .thumb) { opacity: 1; transform: none; }
  /* Narrow windows: Like goes and the volume slider shortens, so the song's name has room. */
  @container frame (max-width: 980px) {
    .bar { grid-template-columns: minmax(0, 1fr) minmax(176px, 240px) auto; gap: var(--space-4); padding: var(--space-2) var(--space-4) var(--space-3); }
    .middle :global(.buttons) { gap: var(--space-1); }
    .middle :global(.seek) { grid-template-columns: 30px 1fr 30px; gap: var(--space-3); }
    .now { gap: var(--space-4); }
    .end { gap: var(--space-1); }
    .vol-slider { flex-basis: 56px; margin: 0 var(--space-2); }
    .like { display: none; }
  }
</style>
