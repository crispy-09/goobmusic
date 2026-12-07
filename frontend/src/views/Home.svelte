<!--
  Home: the sections of the "home" setting, in its order, those switched on (lib/home.js). Quick picks (random
  songs, three columns in a bordered card, paged with ‹ › and reshuffled on request), playlists as quick tiles, Liked (songs and albums), and album shelves (recently added, recently played, most played, random picks
  with a reshuffle button), each with "Show all". A section still loading shows grey shapes; an empty one is left
  out; a library with nothing in it gets a short explanation. "Edit Home" switches and reorders the sections here.
-->
<script>
  import { untrack } from 'svelte'
  import { Button, IconButton, Notice } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Pencil from '@lucide/svelte/icons/pencil'
  import Check from '@lucide/svelte/icons/check'
  import Shuffle from '@lucide/svelte/icons/shuffle'
  import Heart from '@lucide/svelte/icons/heart'
  import Play from '@lucide/svelte/icons/play'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import LayoutGrid from '@lucide/svelte/icons/layout-grid'
  import ShelfSection from '../components/ShelfSection.svelte'
  import QuickPicks from '../components/QuickPicks.svelte'
  import AlbumGrid from '../components/AlbumGrid.svelte'
  import Cover from '../components/Cover.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import Empty from '../components/Empty.svelte'
  import HomeSettings from './HomeSettings.svelte'
  import { homeSections } from '../lib/home.js'
  import { cached, playlists, libraryState } from '../lib/library.svelte.js'
  import { music, isPlayingFrom } from '../lib/music.svelte.js'
  import { navigate } from '../lib/nav.svelte.js'
  import { settings } from '../lib/settings.svelte.js'
  import { keepScroll } from '../lib/scroll.js'
  import { playAll } from '../lib/menus.js'
  import { plural } from '../lib/util.js'

  let { route } = $props()

  const SHELF = 20
  const TILES = 8

  const sections = $derived(homeSections())
  const shown = $derived(sections.filter((s) => s.on))
  let editing = $state(false)

  // What each section shows: undefined while loading, null when it failed, else its items.
  let got = $state({})
  const PICKS = 15
  const loaders = {
    picks: () => Music.RandomSongs(PICKS * 2),
    playlists: () => playlists(),
    liked: () => cached('liked', () => Music.Liked()),
    // Recently added changes rarely; played lists change as you listen, so they are fetched each visit.
    newest: () => cached('home:newest', () => Music.AlbumList('newest', SHELF, 0)),
    recent: () => Music.AlbumList('recent', SHELF, 0),
    frequent: () => Music.AlbumList('frequent', SHELF, 0),
    random: () => Music.AlbumList('random', SHELF, 0),
  }
  let pickPage = $state(0)
  function load(id) {
    if (id === 'picks') pickPage = 0
    got[id] = undefined
    loaders[id]().then((v) => (got[id] = v ?? [])).catch(() => (got[id] = null))
  }
  // A section switched on loads then; playlists load again after a change made here.
  $effect(() => {
    const ids = shown.map((s) => s.id)
    untrack(() => { for (const id of ids) if (!(id in got)) load(id) })
  })
  let rev = `${libraryState.playlistsRev}|${settings.sharedPlaylists}`
  $effect(() => {
    const r = `${libraryState.playlistsRev}|${settings.sharedPlaylists}`
    if (r !== rev) { rev = r; untrack(() => { if ('playlists' in got) load('playlists') }) }
  })

  const likedAlbums = $derived(got.liked?.albums ?? [])
  const likedSongs = $derived(got.liked?.songs ?? [])
  const isEmpty = (id) => {
    const v = got[id]
    if (v === undefined) return false
    if (v === null) return true
    return id === 'liked' ? !likedAlbums.length && !likedSongs.length : !v.length
  }
  const loading = (id) => got[id] === undefined
  // Nothing at all to show once everything shown has loaded: a new or empty library.
  const allEmpty = $derived(shown.length > 0 && shown.every((s) => isEmpty(s.id)))
  const anyFailed = $derived(shown.some((s) => got[s.id] === null))

  let scrollers = $state({})

  async function playPlaylist(p) {
    const v = await Music.Playlist(p.id).catch(() => null)
    if (v?.songs?.length) playAll(v.songs, false, { view: 'playlist', id: p.id })
  }
</script>

{#snippet likedCard()}
  <div class="liked">
    <button type="button" class="liked-card" onclick={() => navigate({ view: 'liked' })}>
      <span class="heart"><Heart size="34%" strokeWidth={2} aria-hidden="true" /></span>
    </button>
    <span class="lc-play"><IconButton icon={Play} label="Play liked songs" variant="round-accent" onclick={() => playAll(likedSongs, false, null)} /></span>
    <span class="lc-title">Liked songs</span>
    <span class="lc-sub">{plural(likedSongs.length, 'song')}</span>
  </div>
{/snippet}

<div class="view gk-scroll" use:keepScroll={route}>
  <header class="top">
    <h1>Home</h1>
    {#if editing}
      <Button size="sm" variant="primary" icon={Check} onclick={() => (editing = false)}>Done</Button>
    {:else}
      <Button size="sm" icon={Pencil} onclick={() => (editing = true)}>Edit Home</Button>
    {/if}
  </header>

  {#if editing}
    <div class="edit"><HomeSettings /></div>
  {/if}

  {#if !shown.length}
    <Empty icon={LayoutGrid} title="Home is empty" text="Every section is switched off. Use Edit Home to show some." />
  {:else if allEmpty}
    {#if anyFailed}
      <div class="pad"><Notice tone="error">Couldn't reach the server. Try again in a moment.</Notice></div>
    {:else}
      <Empty icon={Disc3} title="Your library is empty" text="Albums, playlists and songs on your server show up here once it has some." />
    {/if}
  {:else}
    {#each shown as s (s.id)}
      {#if loading(s.id)}
        <div class="sk">
          <ShelfSection title={s.label}><Skeleton kind={s.id === 'playlists' || s.id === 'picks' ? 'tiles' : 'shelf'} count={s.id === 'playlists' ? 4 : s.id === 'picks' ? 6 : 8} /></ShelfSection>
        </div>
      {:else if !isEmpty(s.id)}
        {#if s.id === 'picks'}
          <ShelfSection
            title="Quick picks"
            onpage={(d) => (pickPage = Math.max(0, pickPage + d))}
            canBack={pickPage > 0}
            canForward={(pickPage + 1) * PICKS < got.picks.length}
          >
            {#snippet actions()}<IconButton icon={Shuffle} label="New picks" size="sm" onclick={() => load('picks')} />{/snippet}
            <QuickPicks songs={got.picks} page={pickPage} perPage={PICKS} />
          </ShelfSection>
        {:else if s.id === 'playlists'}
          <ShelfSection title="Playlists" onshowall={got.playlists.length > TILES ? () => navigate({ view: 'playlists' }) : undefined}>
            <ul class="tiles" aria-label="Playlists">
              {#each got.playlists.slice(0, TILES) as p (p.id)}
                {@const on = isPlayingFrom('playlist', p.id)}
                <li class="qt" class:on>
                  <button type="button" class="qt-open" onclick={() => navigate({ view: 'playlist', id: p.id, title: p.name })}>
                    <Cover id={p.coverArt} size={56} px={120} radius="var(--radius-lg) 0 0 var(--radius-lg)" />
                    <span class="qt-name">{p.name || 'Untitled'}{#if on}<span class="gk-visually-hidden">, playing</span>{/if}</span>
                  </button>
                  {#if p.songCount}
                    <span class="qt-play"><IconButton icon={Play} label="Play {p.name}" variant="round-accent" size="sm" onclick={() => playPlaylist(p)} /></span>
                  {/if}
                </li>
              {/each}
            </ul>
          </ShelfSection>
        {:else if s.id === 'liked'}
          <ShelfSection title="Liked" onshowall={() => navigate({ view: 'liked' })} scroller={scrollers.liked}>
            <AlbumGrid albums={likedAlbums.slice(0, SHELF)} row label="Liked" bind:scroller={scrollers.liked} lead={likedSongs.length ? likedCard : undefined} />
          </ShelfSection>
        {:else}
          <ShelfSection
            title={s.label}
            onshowall={() => navigate({ view: 'shelf', kind: s.id, title: s.label })}
            scroller={scrollers[s.id]}
          >
            {#snippet actions()}
              {#if s.id === 'random'}<IconButton icon={Shuffle} label="Reshuffle" size="sm" onclick={() => load('random')} />{/if}
            {/snippet}
            <AlbumGrid albums={got[s.id]} row label={s.label} bind:scroller={scrollers[s.id]} />
          </ShelfSection>
        {/if}
      {/if}
    {/each}
  {/if}
</div>

<style>
  .view { height: 100%; container-type: inline-size; display: flex; flex-direction: column; gap: var(--space-8); padding-bottom: var(--space-8); }
  /* width: WebKitGTK sizes the playlist tiles' grid for another width than it lays it out at when the column only
     stretches it, and the tiles then overlap the next shelf. */
  .view > :global(*) { flex: none; width: 100%; }
  .top { display: flex; align-items: center; gap: var(--space-5); padding: var(--space-7) var(--content-pad, var(--space-7)) 0; margin-bottom: calc(-1 * var(--space-3)); }
  h1 { flex: 1; margin: 0; font-size: calc(var(--text-2xl) * 1.5); font-weight: 700; letter-spacing: -0.01em; }
  .edit { padding: 0 var(--content-pad, var(--space-7)); max-width: 640px; }
  .pad { padding: 0 var(--content-pad, var(--space-7)); }

  /* Playlist quick tiles: cover and name in a soft box, two to four across. */
  .tiles {
    list-style: none; margin: 0; padding: 0 var(--content-pad, var(--space-7)); display: grid; gap: var(--space-4);
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  }
  .qt { position: relative; min-width: 0; }
  .qt-open {
    width: 100%; display: flex; align-items: center; gap: var(--space-5); padding: 0; border: none; text-align: left;
    background: color-mix(in srgb, var(--text) 5%, transparent); border-radius: var(--radius-lg); overflow: hidden;
    transition: background var(--duration-fast);
  }
  .qt-open:hover { background: color-mix(in srgb, var(--text) 9%, transparent); }
  .qt-open :global(.cover) { box-shadow: none; }
  .qt-name {
    flex: 1; min-width: 0; padding-right: 44px; font-size: var(--text-base); font-weight: var(--weight-semibold);
    overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  }
  .on .qt-name { color: var(--accent-text); }
  .qt-play { position: absolute; right: var(--space-4); top: 50%; translate: 0 -50%; opacity: 0; transition: opacity var(--duration-fast); }
  .qt:hover .qt-play, .qt-play:has(:global(:focus-visible)) { opacity: 1; }

  /* Liked: a "Liked songs" tile first on the shelf, the size of an album cover. */
  .liked { position: relative; display: flex; flex-direction: column; gap: 1px; container-type: inline-size; }
  .liked-card {
    width: 100%; aspect-ratio: 1; padding: 0; border: none; margin-bottom: var(--space-3); border-radius: var(--radius-md);
    display: grid; place-items: center; color: var(--text-2);
    background: var(--fill);
  }
  .liked-card:hover { background: var(--hover); color: var(--text); }
  .heart { width: 100%; height: 100%; display: grid; place-items: center; }
  .lc-title { font-size: var(--text-md); font-weight: var(--weight-medium); }
  .lc-sub { font-size: var(--text-sm); color: var(--text-2); }
  .lc-play { position: absolute; right: var(--space-3); top: calc(100cqw - 34px - var(--space-3)); opacity: 0; transition: opacity var(--duration-fast); }
  .lc-play :global(.gk-icon-button) { box-shadow: var(--shadow-sm); }
  .liked:hover .lc-play, .lc-play:has(:global(:focus-visible)) { opacity: 1; }
</style>
