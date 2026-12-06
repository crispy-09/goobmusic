<!--
  What is playing: big artwork, title, artist and album, and the lyrics beside it ("Show lyrics" setting). When
  playback stopped because of a problem, it is said under the title; Play tries again.
-->
<script>
  import { tooltip } from '@goobkit/ui'
  import AudioLines from '@lucide/svelte/icons/audio-lines'
  import PaneHeader from '../components/PaneHeader.svelte'
  import Cover from '../components/Cover.svelte'
  import Lyrics from '../components/Lyrics.svelte'
  import Empty from '../components/Empty.svelte'
  import LikeButton from '../components/LikeButton.svelte'
  import { music } from '../lib/music.svelte.js'
  import { settings } from '../lib/settings.svelte.js'
  import { open as openPage } from '../lib/nav.svelte.js'

  const song = $derived(music.np.song)
  const problem = $derived(music.np.problem)
</script>

<div class="page">
  <PaneHeader title="Now Playing" />
  {#if !song}
    <Empty icon={AudioLines} title="Nothing playing" text="Pick an album, a playlist or a song to start." />
  {:else}
    <div class="body" class:solo={!settings.lyrics}>
      <section class="now">
        <div class="art"><Cover id={song.coverArt} size="100%" px={900} radius="var(--radius-xl)" /></div>
        <div class="text">
          <div class="titles">
            <h2 class="gk-selectable" use:tooltip={song.title}>{song.title || 'Untitled'}</h2>
            {#if song.artist}
              {#if song.artistId}
                <button type="button" class="link" onclick={() => openPage({ kind: 'artist', id: song.artistId, title: song.artist })}>{song.artist}</button>
              {:else}<span class="sub">{song.artist}</span>{/if}
            {/if}
            {#if song.album}
              {#if song.albumId}
                <button type="button" class="link sub" onclick={() => openPage({ kind: 'album', id: song.albumId, title: song.album })}>{song.album}</button>
              {:else}<span class="sub">{song.album}</span>{/if}
            {/if}
            {#if problem}<p class="problem" role="status">{problem}</p>{/if}
          </div>
          <LikeButton {song} />
        </div>
      </section>
      {#if settings.lyrics}<section class="words"><Lyrics /></section>{/if}
    </div>
  {/if}
</div>

<style>
  .page { height: 100%; display: flex; flex-direction: column; container-type: inline-size; }
  .body { flex: 1; min-height: 0; display: grid; grid-template-columns: minmax(220px, 360px) minmax(0, 1fr); gap: var(--space-8); padding: 0 var(--space-7) 0; }
  .now { display: flex; flex-direction: column; gap: var(--space-6); padding-top: var(--space-4); min-width: 0; }
  .art { width: 100%; max-width: 360px; }
  .art :global(.cover) { box-shadow: var(--shadow-md); }
  .text { display: flex; align-items: flex-start; gap: var(--space-4); min-width: 0; }
  .titles { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
  h2 {
    margin: 0; font-size: var(--text-xl); font-weight: var(--weight-semibold); line-height: var(--leading-tight);
    display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere;
  }
  .link, .sub {
    align-self: flex-start; max-width: 100%; border: none; background: none; padding: 0; text-align: left;
    font-size: var(--text-base); overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  }
  .link { color: var(--accent-text); }
  .link.sub { color: var(--text-2); }
  .link:hover { text-decoration: underline; }
  .sub { color: var(--text-2); }
  .problem { margin: var(--space-3) 0 0; font-size: var(--text-md); color: var(--text-2); line-height: var(--leading-tight); }
  /* Lyrics turned off: the artwork and titles stand alone, centred. */
  .body.solo { grid-template-columns: minmax(220px, 360px); justify-content: center; }
  .words { position: relative; min-width: 0; min-height: 0; overflow: hidden; display: flex; flex-direction: column; }
  .words > :global(.lyrics) { position: absolute; inset: 0; height: auto; }
  .words :global(.lyrics.synced) {
    mask-image: linear-gradient(transparent, #000 12%, #000 85%, transparent);
    -webkit-mask-image: linear-gradient(transparent, #000 12%, #000 85%, transparent);
  }
  /* Narrow windows: the artwork shrinks to a row above the lyrics. */
  @container (max-width: 680px) {
    .body { grid-template-columns: 1fr; grid-template-rows: auto minmax(0, 1fr); gap: var(--space-4); }
    .now { flex-direction: row; align-items: center; padding-top: 0; }
    .art { width: 96px; flex: none; }
    .text { flex: 1; }
  }
</style>
