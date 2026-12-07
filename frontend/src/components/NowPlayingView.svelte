<!--
  Now Playing, a full view over the card (nav.overlay === 'nowplaying'): the cover large on the left with the title
  and its heart, the artist, the seek bar and the transport buttons under it; the lyrics large on the right ("Show
  lyrics" setting), the line being sung bright and the others dimmed. Behind it a soft wash of the cover's colour
  (setting "artworkColors"; 'off' leaves the card's colour): several blurred pools of the colour mixed with the
  card's background, so text keeps the theme's contrast with any cover and any accent. A new song cross-fades the
  wash once; nothing here animates continuously (no filter, no moving gradient), so an open Now Playing costs
  nothing while it sits still. Escape, Back or the transport bar's Now Playing button close it.
-->
<script>
  import { tooltip } from '@goobkit/ui'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import Cover from './Cover.svelte'
  import Lyrics from './Lyrics.svelte'
  import Empty from './Empty.svelte'
  import LikeButton from './LikeButton.svelte'
  import SeekBar from './SeekBar.svelte'
  import TransportButtons from './TransportButtons.svelte'
  import { music } from '../lib/music.svelte.js'
  import { settings } from '../lib/settings.svelte.js'
  import { navigate } from '../lib/nav.svelte.js'
  import { artworkColorsOn } from '../lib/accent.js'
  import { coverColor, rgbVar } from '../lib/tint.js'

  const song = $derived(music.np.song)
  const problem = $derived(music.np.problem)

  // Backdrop layers: each new colour is a new layer that fades in over the last one; older layers are dropped once
  // covered. A layer is an element with a fixed background, so the fade is one opacity transition.
  let layers = $state([])
  let seq = 0
  $effect(() => {
    const id = artworkColorsOn() ? song?.coverArt : ''
    const n = ++seq
    ;(id ? coverColor(id) : Promise.resolve(null)).then((c) => {
      if (n !== seq) return
      const rgb = rgbVar(c)
      if (layers.at(-1)?.rgb === rgb) return
      layers = [...layers.slice(-1), { key: n, rgb }]
    })
  })

  const go = (route) => navigate(route)
</script>

<section class="np" aria-label="Now Playing">
  <div class="backdrop" aria-hidden="true">
    {#each layers as l (l.key)}
      <div class="layer" class:tinted={!!l.rgb} style={l.rgb ? `--art-rgb: ${l.rgb}` : ''}></div>
    {/each}
  </div>

  {#if !song}
    <Empty icon={AudioLines} title="Nothing playing" text="Pick an album, a playlist or a song to start." />
  {:else}
    <div class="body" class:solo={!settings.lyrics}>
      <div class="now">
        <div class="art"><Cover id={song.coverArt} size="100%" px={900} radius="var(--radius-xl)" /></div>
        <div class="titles">
          <div class="titleline">
            <h2 class="gk-selectable" use:tooltip={song.title}>{song.title || 'Untitled'}</h2>
            <LikeButton {song} />
          </div>
          {#if song.artist}
            {#if song.artistId}
              <button type="button" class="link" onclick={() => go({ view: 'artist', id: song.artistId, title: song.artist })}>{song.artist}</button>
            {:else}<span class="sub">{song.artist}</span>{/if}
          {/if}
        </div>
        {#if problem}
          <p class="problem" role="status">{problem}</p>
        {:else}
          <div class="seek"><SeekBar /></div>
        {/if}
        <div class="controls"><TransportButtons size="lg" /></div>
      </div>
      {#if settings.lyrics}<div class="words"><Lyrics size="lg" /></div>{/if}
    </div>
  {/if}
</section>

<style>
  .np { position: absolute; inset: 0; z-index: 10; display: flex; flex-direction: column; background: var(--bg); container: np / inline-size; overflow: hidden; }
  .backdrop { position: absolute; inset: 0; pointer-events: none; }
  /* The wash: the cover's colour only ever reaches the page mixed with the card's colour. Pools of it, strongest
     behind the artwork, over a faint overall tint; soft edges stand in for a blur (no filter to draw). */
  .layer { position: absolute; inset: 0; background: var(--bg); animation: in var(--duration-slow) ease-out; }
  .layer.tinted {
    background:
      radial-gradient(55% 75% at 24% 42%, color-mix(in srgb, rgb(var(--art-rgb)) 42%, var(--bg)), transparent 72%),
      radial-gradient(45% 55% at 78% 22%, color-mix(in srgb, rgb(var(--art-rgb)) 20%, var(--bg)), transparent 70%),
      radial-gradient(60% 50% at 62% 105%, color-mix(in srgb, rgb(var(--art-rgb)) 18%, var(--bg)), transparent 70%),
      color-mix(in srgb, rgb(var(--art-rgb)) 9%, var(--bg));
  }
  @keyframes in { from { opacity: 0; } }
  .body {
    position: relative; flex: 1; min-height: 0; display: grid;
    grid-template-columns: minmax(240px, 1fr) minmax(0, 1.25fr); gap: var(--space-8);
    padding: var(--space-8) var(--space-8) var(--space-6); align-items: center;
  }
  .now {
    justify-self: center; width: min(100%, 440px, calc(100vh - 340px)); min-width: 220px;
    display: flex; flex-direction: column; align-items: stretch; gap: var(--space-5);
  }
  .art { width: 100%; }
  .art :global(.cover) { box-shadow: var(--shadow-lg); }
  .titles { display: flex; flex-direction: column; align-items: center; gap: var(--space-1); min-width: 0; text-align: center; margin-top: var(--space-2); }
  .titleline { display: flex; align-items: center; justify-content: center; gap: var(--space-3); max-width: 100%; }
  h2 {
    margin: 0; font-size: var(--text-2xl); font-weight: 700; line-height: var(--leading-tight); min-width: 0;
    overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  }
  .link, .sub {
    max-width: 100%; border: none; background: none; padding: 0; font-size: var(--text-lg);
    overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-2);
  }
  .link:hover { text-decoration: underline; color: var(--text); }
  .problem { margin: 0; font-size: var(--text-md); color: var(--text-2); line-height: var(--leading-tight); text-align: center; }
  .controls { margin-top: calc(-1 * var(--space-2)); }
  .body.solo { grid-template-columns: minmax(240px, 440px); justify-content: center; }
  .words { position: relative; min-width: 0; height: 100%; overflow: hidden; display: flex; flex-direction: column; }
  .words > :global(.lyrics) { position: absolute; inset: 0; height: auto; }
  /* Narrow: the artwork shrinks to a row above the lyrics; the transport bar below has the controls. */
  @container np (max-width: 680px) {
    .body { grid-template-columns: 1fr; grid-template-rows: auto minmax(0, 1fr); gap: var(--space-4); padding: var(--space-6) var(--space-6) var(--space-4); align-items: stretch; }
    .now { flex-direction: row; align-items: center; width: 100%; justify-self: stretch; }
    .art { width: 88px; flex: none; }
    .titles { flex: 1; align-items: flex-start; text-align: left; margin: 0; }
    .titleline { justify-content: flex-start; }
    h2 { font-size: var(--text-xl); }
    .seek, .controls, .problem { display: none; }
  }
</style>
