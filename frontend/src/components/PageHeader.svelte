<!--
  The header of an album, playlist, artist, Liked or Songs page: a large cover with rounded corners (round for an
  artist; `collage`, up to four cover ids, makes a 2×2 collage when there is no cover; `icon` makes a plain tile with
  that glyph, as Liked's heart), a small type label (`kind`: Album, Single, Playlist…), the big title, one meta line
  (`sub`, a snippet such as the artist as a link, then the `meta` parts joined with " • ") and the actions row
  (`actions`): Play as a filled accent pill, then outlined square icon buttons with tooltips, and whatever else the
  page puts there (the download control and "Keep downloaded", a filter).
  With the "artworkColors" setting, the cover's colour is washed into the top of the header, always mixed with the
  card's colour (never used as-is behind text), so text keeps the theme's contrast with any cover and any accent.
-->
<script>
  import { tooltip } from '@goobkit/ui'
  import Cover from './Cover.svelte'
  import { coverColor, rgbVar } from '../lib/tint.js'
  import { artworkColorsOn } from '../lib/accent.js'

  let {
    cover = '', collage = [], icon: Icon = null, round = false, kind = '', title = '', meta = [], sub = undefined,
    actions = undefined,
  } = $props()

  const parts = $derived((Array.isArray(meta) ? meta : [meta]).filter(Boolean))
  // The colour comes from the cover, or from the first cover of a collage.
  const colourFrom = $derived(cover || collage[0] || '')
  let rgb = $state('')
  $effect(() => {
    const id = colourFrom
    rgb = ''
    if (!id) return
    coverColor(id).then((c) => { if (id === colourFrom) rgb = rgbVar(c) })
  })
  const tinted = $derived(!!rgb && artworkColorsOn())
</script>

<header class="page-header" class:tinted style={tinted ? `--art-rgb: ${rgb}` : ''}>
  <div class="art" class:round>
    {#if Icon}
      <div class="tile"><Icon size="38%" strokeWidth={1.75} aria-hidden="true" /></div>
    {:else if !cover && collage.length >= 4}
      <div class="collage">
        {#each collage.slice(0, 4) as id}<Cover {id} size="100%" px={240} radius="0" />{/each}
      </div>
    {:else}
      <Cover id={cover || collage[0] || ''} size="100%" px={480} {round} kind={round ? 'artist' : 'music'} radius={round ? '' : 'var(--radius-xl)'} />
    {/if}
  </div>
  <div class="info">
    {#if kind}<span class="kind">{kind}</span>{/if}
    <h1 class="gk-selectable" use:tooltip={title}>{title || 'Untitled'}</h1>
    {#if sub || parts.length}
      <p class="meta">
        {#if sub}<span class="sub">{@render sub()}</span>{/if}
        {#each parts as p, i}{#if sub || i > 0}<span class="dot" aria-hidden="true">•</span>{/if}<span>{p}</span>{/each}
      </p>
    {/if}
    {#if actions}<div class="actions">{@render actions()}</div>{/if}
  </div>
</header>

<style>
  .page-header {
    display: flex; gap: var(--space-7); align-items: flex-end; min-width: 0;
    padding: var(--space-7) var(--content-pad, var(--space-7)) var(--space-7);
    transition: background var(--duration-slow);
  }
  /* The cover's colour, mixed into the card's background: soft at the top, gone by the songs. */
  .tinted {
    background: linear-gradient(
      to bottom,
      color-mix(in srgb, rgb(var(--art-rgb)) 22%, var(--bg)),
      color-mix(in srgb, rgb(var(--art-rgb)) 8%, var(--bg)) 70%,
      var(--bg)
    );
  }
  .art { width: 200px; flex: none; }
  .art > :global(.cover), .collage, .tile { box-shadow: var(--shadow-md); }
  .collage {
    display: grid; grid-template-columns: 1fr 1fr; aspect-ratio: 1; overflow: hidden; border-radius: var(--radius-xl);
    background: var(--fill);
  }
  .collage :global(.cover) { box-shadow: none; }
  .tile {
    aspect-ratio: 1; border-radius: var(--radius-xl); display: grid; place-items: center;
    background: var(--fill); color: var(--text-2);
  }
  .info { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: var(--space-2); }
  .kind { font-size: var(--text-md); font-weight: var(--weight-semibold); color: var(--text); }
  h1 {
    margin: 0 0 var(--space-1); font-size: clamp(28px, 5cqw, 44px); font-weight: 700; line-height: 1.12; letter-spacing: -0.01em;
    display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere;
  }
  /* A flex line, so stray spaces between the parts don't count; the artist or owner is cut first. */
  .meta { margin: 0; display: flex; align-items: baseline; font-size: var(--text-base); color: var(--text-2); min-width: 0; white-space: nowrap; }
  .meta > span { flex: none; }
  .dot { margin: 0 var(--space-3); }
  .meta > .sub { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; color: var(--text); }
  .sub :global(button) {
    border: none; background: none; padding: 0; font: inherit; color: inherit; max-width: 100%; border-radius: var(--radius-xs);
  }
  .sub :global(button:hover) { text-decoration: underline; }

  /* The actions: Play as a filled pill with its icon and label, then outlined square icon buttons. */
  .actions { display: flex; align-items: center; gap: var(--space-4); margin-top: var(--space-5); flex-wrap: wrap; row-gap: var(--space-4); }
  .actions :global(.gk-button.primary) {
    height: 40px; padding: 0 var(--space-7) 0 var(--space-6); border-radius: var(--radius-full); font-size: var(--text-lg); gap: var(--space-4);
  }
  .actions :global(.gk-button.primary svg) { fill: currentColor; }
  .actions :global(.gk-icon-button.plain) {
    width: 40px; height: 40px; border-radius: var(--radius-lg); color: var(--text);
    box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--text) 16%, transparent);
  }
  .actions :global(.gk-icon-button.plain.on) { color: var(--accent-text); }
  .actions :global(.gk-icon-button.plain:focus-visible) { box-shadow: var(--focus-ring); }

  /* Narrow windows: a smaller cover; very narrow, the cover above the text. */
  @container (max-width: 720px) {
    .art { width: 148px; }
    .page-header { gap: var(--space-6); }
  }
  @container (max-width: 480px) {
    .page-header { flex-direction: column; align-items: flex-start; gap: var(--space-5); }
    .art { width: 160px; }
  }
</style>
