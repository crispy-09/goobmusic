<!--
  The header of an album, playlist or artist page: a large cover (round for an artist), what it is, the title,
  a line under it (`sub`: the artist as a link, the owner), `meta` (year, count, total time) and an actions row
  (`actions`: Play, Shuffle, ⋯, with room for one more, such as a download button).
  The background takes a soft colour from the cover when the "artworkColors" setting allows it: the colour is mixed
  with the theme's background (never used as-is behind text), so text keeps the theme's contrast with any cover
  and any accent.
-->
<script>
  import { tooltip } from '@goobkit/ui'
  import Cover from './Cover.svelte'
  import { coverColor, rgbVar } from '../lib/tint.js'
  import { artworkColorsOn } from '../lib/accent.js'

  let { cover = '', round = false, kind = '', title = '', meta = '', sub = undefined, actions = undefined } = $props()

  let rgb = $state('')
  $effect(() => {
    const id = cover
    rgb = ''
    if (!id) return
    coverColor(id).then((c) => { if (id === cover) rgb = rgbVar(c) })
  })
  const tinted = $derived(!!rgb && artworkColorsOn())
</script>

<header class="page-header" class:tinted style={tinted ? `--art-rgb: ${rgb}` : ''}>
  <div class="art"><Cover id={cover} size="100%" px={480} {round} kind={round ? 'artist' : 'music'} radius={round ? '' : 'var(--radius-lg)'} /></div>
  <div class="info">
    {#if kind}<span class="kind">{kind}</span>{/if}
    <h1 class="gk-selectable" use:tooltip={title}>{title || 'Untitled'}</h1>
    {#if sub}<div class="sub">{@render sub()}</div>{/if}
    {#if meta}<span class="meta">{meta}</span>{/if}
    {#if actions}<div class="actions">{@render actions()}</div>{/if}
  </div>
</header>

<style>
  .page-header {
    display: flex; gap: var(--space-7); align-items: flex-end; min-width: 0;
    padding: var(--space-7) var(--content-pad, var(--space-7)) var(--space-7);
    background: linear-gradient(to bottom, var(--surface), var(--bg));
    transition: background var(--duration-slow);
  }
  /* The cover's colour, mixed into the window's background: strong at the top, gone by the songs. */
  .tinted {
    background: linear-gradient(
      to bottom,
      color-mix(in srgb, rgb(var(--art-rgb)) 30%, var(--bg)),
      color-mix(in srgb, rgb(var(--art-rgb)) 10%, var(--bg)) 70%,
      var(--bg)
    );
  }
  .art { width: 208px; flex: none; }
  .art :global(.cover) { box-shadow: var(--shadow-md); }
  .info { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: var(--space-2); }
  .kind { font-size: var(--text-sm); font-weight: var(--weight-semibold); color: var(--text-2); }
  h1 {
    margin: 0; font-size: calc(var(--text-2xl) * 1.5); font-weight: var(--weight-semibold); line-height: var(--leading-tight);
    display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere;
  }
  .sub { font-size: var(--text-lg); color: var(--text); min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .sub :global(button) {
    border: none; background: none; padding: 0; font: inherit; font-weight: var(--weight-medium); color: inherit; max-width: 100%;
  }
  .sub :global(button:hover) { text-decoration: underline; }
  .meta { font-size: var(--text-md); color: var(--text-2); }
  .actions { display: flex; align-items: center; gap: var(--space-4); margin-top: var(--space-5); flex-wrap: wrap; }
  /* Narrow windows: a smaller cover; very narrow, the cover above the text. */
  @container (max-width: 720px) {
    .art { width: 148px; }
    h1 { font-size: var(--text-2xl); }
  }
  @container (max-width: 480px) {
    .page-header { flex-direction: column; align-items: flex-start; gap: var(--space-5); }
    .art { width: 160px; }
  }
</style>
