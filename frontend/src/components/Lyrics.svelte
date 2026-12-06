<!--
  The current song's lyrics. Synced lyrics follow the clock: the current line is lit and kept in view, and with word
  timings each word fills in as it is sung. A click on a synced line seeks there. Unsynced lyrics are shown as text.
  Scrolling by hand pauses the following for a few seconds.
-->
<script>
  import MicVocal from '@lucide/svelte/icons/mic-vocal'
  import Empty from './Empty.svelte'
  import { music, clock, player } from '../lib/music.svelte.js'

  const view = $derived(music.lyrics)
  const ours = $derived(!!music.np.song && view.uid === music.np.uid)
  const lyrics = $derived(ours ? view.lyrics : null)
  const lines = $derived(lyrics?.lines ?? [])
  const synced = $derived(!!lyrics?.synced && lines.length > 0)

  // The line being sung: the last one that has started.
  const current = $derived.by(() => {
    if (!synced) return -1
    const pos = clock.pos
    let lo = 0, hi = lines.length - 1, found = -1
    while (lo <= hi) {
      const mid = (lo + hi) >> 1
      if (lines[mid].t <= pos) { found = mid; lo = mid + 1 } else hi = mid - 1
    }
    return found
  })

  let scroller = $state()
  let heldUntil = 0
  const hold = () => (heldUntil = Date.now() + 4000)

  function follow(smooth) {
    if (!scroller || current < 0 || Date.now() < heldUntil) return
    const el = scroller.querySelector(`[data-line="${current}"]`)
    if (!el) return
    const top = el.offsetTop - scroller.clientHeight * 0.38 + el.offsetHeight / 2
    scroller.scrollTo({ top: Math.max(0, top), behavior: smooth ? 'smooth' : 'auto' })
  }
  $effect(() => { current; follow(true) })
  // A new song starts at the top.
  $effect(() => { music.np.uid; heldUntil = 0; scroller?.scrollTo(0, 0) })

  // How far a word has been sung, 0..1.
  function fill(words, j, line, next) {
    const w = words[j]
    const end = w.end ?? words[j + 1]?.t ?? line.end ?? next?.t ?? w.t + 0.5
    const p = (clock.pos - w.t) / Math.max(0.05, end - w.t)
    return Math.min(1, Math.max(0, p))
  }

  function seek(line) {
    heldUntil = 0
    player.seek(line.t)
  }
</script>

{#if !music.np.song}
  <Empty icon={MicVocal} text="Lyrics show up here while a song plays." />
{:else if !ours || view.loading}
  <Empty text="Looking for lyrics…" delay={800} />
{:else if !lines.length}
  <Empty icon={MicVocal} text="No lyrics for this song." />
{:else}
  <!-- svelte-ignore a11y_no_static_element_interactions (scrolling by hand only pauses the following) -->
  <div class="lyrics gk-scroll" class:synced bind:this={scroller} onwheel={hold} ontouchmove={hold}>
    {#if synced}
      <div class="lines">
        {#each lines as line, i}
          {@const st = i === current ? 'now' : i < current ? 'past' : 'next'}
          <button
            type="button"
            class="line {st}"
            data-line={i}
            aria-current={st === 'now' ? 'true' : undefined}
            onclick={() => seek(line)}
          >
            {#if st === 'now' && line.words?.length}
              {#each line.words as w, j}<span class="word" style="--p: {fill(line.words, j, line, lines[i + 1]) * 100}%">{w.text}</span>{/each}
            {:else}
              {line.text || '♪'}
            {/if}
          </button>
        {/each}
      </div>
    {:else}
      <div class="plain gk-selectable">
        {#each lines as line}<p>{line.text || ' '}</p>{/each}
      </div>
    {/if}
    {#if lyrics?.credit}<p class="credit">{lyrics.credit}</p>{/if}
  </div>
{/if}

<style>
  .lyrics { position: relative; height: 100%; padding: 30% var(--space-4) 50%; scrollbar-width: none; }
  .lyrics::-webkit-scrollbar { display: none; }
  .lines { display: flex; flex-direction: column; gap: var(--space-2); }
  .line {
    display: block; width: 100%; text-align: left; border: none; background: none; border-radius: var(--radius-md);
    padding: var(--space-3) var(--space-4); font-size: 22px; line-height: 1.3; font-weight: var(--weight-semibold);
    color: var(--text-3); overflow-wrap: anywhere; white-space: pre-wrap;
    transition: color var(--duration-slow), opacity var(--duration-slow);
  }
  .line:hover { background: var(--hover); }
  .line.past { color: var(--text-2); opacity: 0.6; }
  .line.now { color: var(--text); }
  .word {
    color: transparent; -webkit-background-clip: text; background-clip: text;
    background-image: linear-gradient(90deg, var(--text) var(--p), var(--text-3) var(--p));
  }
  .plain { font-size: var(--text-lg); line-height: 1.6; color: var(--text); padding: 0 var(--space-4); }
  .plain p { margin: 0; overflow-wrap: anywhere; }
  .lyrics:has(.plain) { padding-top: var(--space-4); }
  .credit { margin: var(--space-7) var(--space-4) 0; font-size: var(--text-sm); color: var(--text-2); }
  @media (prefers-reduced-motion: reduce) { .line { transition: none; } }
</style>
