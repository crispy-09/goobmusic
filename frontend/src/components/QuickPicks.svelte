<!--
  Home's Quick picks: compact song rows (cover, title, "Song · artist") in three columns inside a bordered, rounded
  card; one page of `perPage` at a time (`page`, moved by the shelf's ‹ › buttons). Click plays the picks from that
  song; the song playing is marked; right-click, the menu key or Shift+F10 opens the song's menu.
  Narrow cards: two columns, then one.
-->
<script>
  import { Menu, toast } from '@goobkit/ui'
  import Play from '@lucide/svelte/icons/play'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import Cover from './Cover.svelte'
  import AddToPlaylist from './AddToPlaylist.svelte'
  import { music, player } from '../lib/music.svelte.js'
  import { songItems } from '../lib/menus.js'
  import { errorText } from '../lib/util.js'

  let { songs = [], page = 0, perPage = 15, label = 'Quick picks' } = $props()

  const shown = $derived(songs.slice(page * perPage, (page + 1) * perPage))
  const playing = $derived(music.np.playback === 'playing' || music.np.playback === 'buffering')

  async function play(i) {
    try {
      await player.playSongs(songs, page * perPage + i, null)
    } catch (e) {
      toast(errorText(e, "Couldn't play that song."), { tone: 'error' })
    }
  }

  let menu = $state({ open: false, anchor: null, song: null, i: -1 })
  let adding = $state({ open: false, songs: [] })
  const items = $derived(
    menu.song ? songItems(menu.song, { play: () => play(menu.i), addTo: (s) => (adding = { open: true, songs: s }) }) : [],
  )
  function key(e, s, i) {
    if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
      e.preventDefault()
      menu = { open: true, anchor: e.currentTarget.getBoundingClientRect(), song: s, i }
    }
  }
</script>

<ul class="picks" aria-label={label}>
  {#each shown as s, i (s.id + ':' + i)}
    {@const current = music.np.song?.id === s.id}
    <li>
      <button
        type="button"
        class="pick"
        class:current
        onclick={() => play(i)}
        onkeydown={(e) => key(e, s, i)}
        oncontextmenu={(e) => { e.preventDefault(); menu = { open: true, anchor: { x: e.clientX, y: e.clientY }, song: s, i } }}
      >
        <span class="art">
          <Cover id={s.coverArt} size={44} px={96} radius="var(--radius-sm)" />
          <span class="glyph" aria-hidden="true">{#if current && playing}<AudioLines size={16} strokeWidth={2.25} />{:else}<Play size={16} strokeWidth={2.25} />{/if}</span>
        </span>
        <span class="words">
          <span class="title">{s.title || 'Untitled'}{#if current}<span class="gk-visually-hidden">, {playing ? 'playing' : 'paused'}</span>{/if}</span>
          <span class="sub">{s.artist ? `Song · ${s.artist}` : "Song"}</span>
        </span>
      </button>
    </li>
  {/each}
</ul>
<Menu bind:open={menu.open} anchor={menu.anchor} {items} label="Song" />
<AddToPlaylist bind:open={adding.open} songs={adding.songs} />

<style>
  /* Five rows per column, filled column by column; hairlines between the columns. */
  .picks {
    list-style: none; margin: 0 var(--content-pad, var(--space-7)); padding: var(--space-3);
    display: grid; grid-auto-flow: column; grid-template-rows: repeat(5, auto); grid-template-columns: repeat(3, minmax(0, 1fr));
    column-gap: var(--space-5); border: 1px solid var(--card-border); border-radius: var(--radius-xl);
    container-type: inline-size;
  }
  li { min-width: 0; position: relative; }
  li:nth-child(n + 6)::before {
    content: ''; position: absolute; left: calc(-1 * var(--space-5) / 2 - 0.5px); top: 0; bottom: 0;
    border-left: 1px solid var(--separator);
  }
  .pick {
    width: 100%; display: flex; align-items: center; gap: var(--space-5); padding: var(--space-3) var(--space-4);
    border: none; background: none; text-align: left; border-radius: var(--radius-lg); min-width: 0;
  }
  .pick:hover { background: var(--hover); }
  .art { position: relative; flex: none; display: grid; }
  .glyph {
    position: absolute; inset: 0; display: grid; place-items: center; border-radius: var(--radius-sm);
    background: color-mix(in srgb, var(--bg) 55%, transparent); color: var(--text); opacity: 0;
  }
  .pick:hover .glyph, .pick:focus-visible .glyph, .current .glyph { opacity: 1; }
  .current .glyph { color: var(--accent-text); }
  .words { min-width: 0; display: flex; flex-direction: column; gap: 1px; }
  .title, .sub { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .title { font-size: var(--text-base); font-weight: var(--weight-medium); }
  .current .title { color: var(--accent-text); }
  .sub { font-size: var(--text-md); color: var(--text-2); }
  @container content (max-width: 900px) {
    .picks { grid-template-columns: repeat(2, minmax(0, 1fr)); grid-template-rows: repeat(8, auto); }
    li:nth-child(n + 6)::before { display: none; }
    li:nth-child(n + 9)::before { display: block; }
  }
  @container content (max-width: 560px) {
    .picks { grid-auto-flow: row; grid-template-columns: minmax(0, 1fr); grid-template-rows: none; }
    li:nth-child(n)::before { display: none; }
  }
</style>
