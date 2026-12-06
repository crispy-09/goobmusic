<!--
  Now Playing, a full view over the content (nav.overlay === 'nowplaying'): large artwork on one side, the lyrics on
  the other ("Show lyrics" setting), over a soft backdrop made from the cover's colour mixed with the theme (setting
  "artworkColors"; 'off' leaves the plain window colour). A new song cross-fades the backdrop once; nothing here
  animates continuously (no blur, no moving gradient), so an open Now Playing costs nothing while it sits still.
  Escape, Back or the close button close it; the transport bar stays below.
-->
<script>
  import { IconButton, tooltip } from '@goobkit/ui'
  import ChevronDown from '@lucide/svelte/icons/chevron-down'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import Cover from './Cover.svelte'
  import Lyrics from './Lyrics.svelte'
  import Empty from './Empty.svelte'
  import LikeButton from './LikeButton.svelte'
  import { music } from '../lib/music.svelte.js'
  import { settings } from '../lib/settings.svelte.js'
  import { nav, navigate } from '../lib/nav.svelte.js'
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

  const close = () => (nav.overlay = null)
  const go = (route) => navigate(route)
</script>

<section class="np" aria-label="Now Playing">
  <div class="backdrop" aria-hidden="true">
    {#each layers as l (l.key)}
      <div class="layer" class:tinted={!!l.rgb} style={l.rgb ? `--art-rgb: ${l.rgb}` : ''}></div>
    {/each}
  </div>

  <header class="gk-drag">
    <IconButton icon={ChevronDown} label="Close Now Playing" onclick={close} />
  </header>

  {#if !song}
    <Empty icon={AudioLines} title="Nothing playing" text="Pick an album, a playlist or a song to start." />
  {:else}
    <div class="body" class:solo={!settings.lyrics}>
      <div class="now">
        <div class="art"><Cover id={song.coverArt} size="100%" px={900} radius="var(--radius-xl)" /></div>
        <div class="text">
          <div class="titles">
            <h2 class="gk-selectable" use:tooltip={song.title}>{song.title || 'Untitled'}</h2>
            {#if song.artist}
              {#if song.artistId}
                <button type="button" class="link" onclick={() => go({ view: 'artist', id: song.artistId, title: song.artist })}>{song.artist}</button>
              {:else}<span class="sub">{song.artist}</span>{/if}
            {/if}
            {#if song.album}
              {#if song.albumId}
                <button type="button" class="link sub" onclick={() => go({ view: 'album', id: song.albumId, title: song.album })}>{song.album}</button>
              {:else}<span class="sub">{song.album}</span>{/if}
            {/if}
            {#if problem}<p class="problem" role="status">{problem}</p>{/if}
          </div>
          <LikeButton {song} />
        </div>
      </div>
      {#if settings.lyrics}<div class="words"><Lyrics size="lg" /></div>{/if}
    </div>
  {/if}
</section>

<style>
  .np { position: absolute; inset: 0; z-index: 10; display: flex; flex-direction: column; background: var(--bg); container: np / inline-size; overflow: hidden; }
  .backdrop { position: absolute; inset: 0; pointer-events: none; }
  /* The cover's colour only ever reaches the page mixed with the window colour, so text keeps its contrast with any
     accent and in both themes: a quiet wash at the top fading to the window colour at the bottom. */
  .layer { position: absolute; inset: 0; background: var(--bg); animation: in var(--duration-slow) ease-out; }
  .layer.tinted {
    background:
      radial-gradient(120% 80% at 20% 0%, color-mix(in srgb, rgb(var(--art-rgb)) 30%, var(--bg)), transparent 70%),
      linear-gradient(color-mix(in srgb, rgb(var(--art-rgb)) 16%, var(--bg)), var(--bg));
  }
  @keyframes in { from { opacity: 0; } }
  header { position: relative; flex: none; height: 44px; display: flex; align-items: center; padding: 0 var(--space-5); }
  header :global(button) { --wails-draggable: no-drag; }
  .body {
    position: relative; flex: 1; min-height: 0; display: grid; grid-template-columns: minmax(220px, 420px) minmax(0, 1fr);
    gap: var(--space-8); padding: 0 var(--space-8) var(--space-6); align-items: start;
  }
  .now { display: flex; flex-direction: column; gap: var(--space-6); min-width: 0; padding-top: var(--space-4); }
  .art { width: min(100%, calc(100vh - 300px)); min-width: 180px; }
  .art :global(.cover) { box-shadow: var(--shadow-lg); }
  .text { display: flex; align-items: flex-start; gap: var(--space-4); min-width: 0; }
  .titles { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
  h2 {
    margin: 0; font-size: var(--text-2xl); font-weight: var(--weight-semibold); line-height: var(--leading-tight);
    display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere;
  }
  .link, .sub {
    align-self: flex-start; max-width: 100%; border: none; background: none; padding: 0; text-align: left;
    font-size: var(--text-lg); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-2);
  }
  .link:first-of-type:not(.sub) { color: var(--text); }
  .link:hover { text-decoration: underline; }
  .problem { margin: var(--space-3) 0 0; font-size: var(--text-md); color: var(--text-2); line-height: var(--leading-tight); }
  .body.solo { grid-template-columns: minmax(220px, 420px); justify-content: center; }
  .words { position: relative; min-width: 0; height: 100%; overflow: hidden; display: flex; flex-direction: column; }
  .words > :global(.lyrics) { position: absolute; inset: 0; height: auto; }
  /* Narrow: the artwork shrinks to a row above the lyrics. */
  @container np (max-width: 680px) {
    .body { grid-template-columns: 1fr; grid-template-rows: auto minmax(0, 1fr); gap: var(--space-4); padding: 0 var(--space-6) var(--space-4); align-items: stretch; }
    .now { flex-direction: row; align-items: center; padding-top: 0; }
    .art { width: 88px; min-width: 0; flex: none; }
    .text { flex: 1; }
    h2 { font-size: var(--text-xl); }
  }
</style>
