<!--
  The macOS menu bar panel: what is playing with its controls, and the next few songs. It is created hidden at start
  and kept loaded, so it opens at once. Space plays and pauses; Escape closes an open menu first, then the panel.
-->
<script>
  import { Transport, ListRow, IconButton, Button, onEscape, listNav, formatTime } from '@goobkit/ui'
  import { Events, Window } from '@wailsio/runtime'
  import AppWindowIcon from '@lucide/svelte/icons/app-window'
  import Power from '@lucide/svelte/icons/power'
  import Cover from './components/Cover.svelte'
  import { music, clock, player, startMusic, attempt } from './lib/music.svelte.js'
  import { coverURL, spaceBelongsToTarget } from './lib/util.js'

  startMusic()

  const np = $derived(music.np)
  const song = $derived(np.song)
  const playing = $derived(np.playback === 'playing' || np.playback === 'buffering')
  const upNext = $derived(
    (music.queue.items ?? []).slice(music.queue.index + 1, music.queue.index + 6),
  )

  const open = (pane) => Events.Emit('panel:open-main', pane)

  // Each time the panel opens: no control starts focused (a focus ring on the seek bar looks like a fault).
  Events.On('panel:shown', () => {
    if (document.activeElement instanceof HTMLElement) document.activeElement.blur()
  })

  // Nothing open inside the panel: Escape hides it.
  onEscape(() => Window.Hide())

  function keys(e) {
    if (e.key === ' ' && !spaceBelongsToTarget(e) && !document.querySelector('.gk-menu')) {
      e.preventDefault()
      if (song) player.toggle()
    }
  }
</script>

<svelte:window onkeydown={keys} />

<div class="panel">
  <header>
    <span class="title">GoobMusic</span>
    <IconButton icon={AppWindowIcon} label="Open GoobMusic" size="sm" onclick={() => open(song ? 'nowplaying' : 'albums')} />
    <IconButton icon={Power} label="Quit" size="sm" onclick={() => Events.Emit('app:quit')} />
  </header>

  {#if music.ready && !music.account.signedIn}
    <div class="signed-out">
      <p>Sign in to your music server to start.</p>
      <Button variant="primary" onclick={() => open('albums')}>Open GoobMusic</Button>
    </div>
  {:else}
    <div class="transport box">
      <Transport
        title={song?.title ?? ''}
        artist={song?.artist ?? ''}
        artwork={coverURL(song?.coverArt, 120)}
        {playing}
        position={clock.pos}
        duration={np.duration || song?.duration || 0}
        can={{ play: !!song, pause: !!song, next: !!song && np.canNext, previous: !!song && np.canPrevious, seek: !!song }}
        onplay={player.play}
        onpause={player.pause}
        onnext={player.next}
        onprevious={player.previous}
        onseek={(v) => player.seek(v)}
      />
      {#if np.problem}<p class="problem" role="status">{np.problem}</p>{/if}
    </div>

    {#if upNext.length}
      <p class="heading">Up next</p>
      <div class="next box gk-scroll" role="listbox" aria-label="Up next" use:listNav={{ select: false }}>
        {#each upNext as it (it.uid)}
          <ListRow
            title={it.song.title || 'Untitled'}
            subtitle={it.song.artist}
            meta={it.song.duration ? formatTime(it.song.duration) : ''}
            onclick={() => attempt(() => player.jumpTo(it.uid), "Couldn't play that song.")}
          >
            {#snippet leading()}<Cover id={it.song.coverArt} size={30} px={64} />{/snippet}
          </ListRow>
        {/each}
      </div>
    {:else if song}
      <p class="quiet">Nothing else in the queue.</p>
    {/if}
  {/if}
</div>

<style>
  /* GoobKit's menu bar panel (as GoobLink's and GoobMessages'): the window is transparent with native 12 pt corners
     and shadow; the page paints the frame's colour with the card's thin outline along those corners. Its boxes (what
     plays, Up next) are small cards on the frame: the card's colour and outline. */
  :global(html[data-surface='panel']), :global(html[data-surface='panel'] body) { background: transparent; }
  .panel {
    height: 100vh; display: flex; flex-direction: column; background: var(--frame);
    border-radius: 12px; box-shadow: inset 0 0 0 1px var(--card-border);
  }
  header { display: flex; align-items: center; gap: var(--space-1); padding: var(--space-4) var(--space-4) var(--space-3) var(--space-6); }
  .title { flex: 1; font-weight: var(--weight-semibold); font-size: var(--text-lg); }
  .box { background: var(--card); border: 1px solid var(--card-border); border-radius: var(--radius-lg); }
  .transport { margin: 0 var(--space-4); padding: var(--space-5) var(--space-5) var(--space-4); }
  .heading { margin: var(--space-5) var(--space-6) var(--space-2); font-size: var(--text-xs); font-weight: var(--weight-semibold); color: var(--text-2); }
  .next { flex: 0 1 auto; min-height: 0; margin: 0 var(--space-4) var(--space-4); padding: var(--space-1); display: flex; flex-direction: column; gap: 1px; outline: none; }
  .next :global(.gk-list-row) { min-height: 40px; padding-top: var(--space-2); padding-bottom: var(--space-2); }
  .problem { margin: var(--space-4) 0 0; font-size: var(--text-md); color: var(--text-2); line-height: var(--leading-tight); }
  .quiet { margin: var(--space-6); color: var(--text-2); font-size: var(--text-md); text-align: center; }
  .signed-out { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: var(--space-5); padding: var(--space-7); text-align: center; color: var(--text-2); }
  .signed-out p { margin: 0; }
</style>
