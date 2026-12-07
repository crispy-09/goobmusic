<!--
  The current song's lyrics. Synced lyrics follow the clock: the line being sung is lit and kept in view, and with
  word timings each word fills in as it is sung. A pause of more than 1.5 s between lines lights nothing until the
  next line starts (as GoobBar does). A click on a synced line, or Enter on it, seeks there; the lines are one list
  (one Tab stop, arrow keys move between lines). Unsynced lyrics are shown as text. Scrolling by hand, or moving
  through the lines with the keys, pauses the following for a few seconds.
  Settings: "lyricsFollow" (keep the line in view), "lyricsWords" (fill in the words).
  Used in the right panel (size "md") and in Now Playing (size "lg"). The clock ticks faster only while synced
  lyrics are shown here: 30 times a second while words are being lit, else ten.
-->
<script>
  import { tick, untrack } from 'svelte'
  import { listNav } from '@goobkit/ui'
  import MicVocal from '@lucide/svelte/icons/mic-vocal'
  import Empty from './Empty.svelte'
  import { music, clock, player, wantClock } from '../lib/music.svelte.js'
  import { settings } from '../lib/settings.svelte.js'

  let { size = 'md' } = $props()

  // Only the song (its queue uid) is read from the playback state, so play, pause, seek and buffering changes
  // don't count as a new song.
  const uid = $derived(music.np.uid)
  const hasSong = $derived(!!music.np.song)
  const duration = $derived(music.np.duration)

  const view = $derived(music.lyrics)
  const ours = $derived(hasSong && view.uid === uid)
  const lyrics = $derived(ours ? view.lyrics : null)
  const lines = $derived(lyrics?.lines ?? [])
  const synced = $derived(!!lyrics?.synced && lines.length > 0)
  const hasWords = $derived(synced && settings.lyricsWords && lines.some((l) => l.words?.length))
  $effect(() => { if (synced) return wantClock(hasWords ? 30 : 10) })

  // The last line that has started (-1 before the first): where the view follows to.
  const at = $derived.by(() => {
    if (!synced) return -1
    const pos = clock.pos
    let lo = 0, hi = lines.length - 1, found = -1
    while (lo <= hi) {
      const mid = (lo + hi) >> 1
      if (lines[mid].t <= pos) { found = mid; lo = mid + 1 } else hi = mid - 1
    }
    return found
  })

  // The line lit: the one that has started, unless it has ended and the next starts more than 1.5 s later (or
  // the song ends that much later); then nothing is lit until the next line.
  const active = $derived.by(() => {
    if (at < 0) return -1
    const line = lines[at]
    if (typeof line.end === 'number' && clock.pos >= line.end) {
      const next = lines[at + 1]?.t ?? (duration > 0 ? duration : Infinity)
      if (next - line.end > 1.5) return -1
    }
    return at
  })

  let scroller = $state()
  let heldUntil = 0
  const hold = () => (heldUntil = Date.now() + 4000)
  // The scroll box last positioned: a new one (lyrics just shown) jumps to the line instead of gliding.
  let placed = null

  function follow(smooth) {
    if (!scroller || !settings.lyricsFollow || Date.now() < heldUntil) return
    const glide = smooth && placed === scroller
    placed = scroller
    const el = at >= 0 ? scroller.querySelector(`[data-line="${at}"]`) : null
    const top = el ? el.offsetTop - scroller.clientHeight * 0.38 + el.offsetHeight / 2 : 0
    scroller.scrollTo({ top: Math.max(0, top), behavior: glide ? 'smooth' : 'auto' })
  }
  // Follow the line as it changes, and as soon as the lyrics are shown (opening Now Playing mid-song).
  $effect(() => { at; scroller; untrack(() => follow(true)) })
  // A new song: following starts again.
  $effect(() => { uid; untrack(() => { heldUntil = 0; follow(false) }) })

  // How far a word has been sung, 0..1.
  function fill(words, j, line, next) {
    const w = words[j]
    const end = w.end ?? words[j + 1]?.t ?? line.end ?? next?.t ?? w.t + 0.5
    const p = (clock.pos - w.t) / Math.max(0.05, end - w.t)
    return Math.min(1, Math.max(0, p))
  }

  async function seek(line) {
    heldUntil = 0
    await player.seek(line.t)
    await tick()
    follow(true)
  }

  // The line that takes Tab: the one last moved to with the keys, else the line being sung.
  let focusLine = $state(-1)
  $effect(() => { uid; focusLine = -1 })
  const tabLine = $derived(focusLine >= 0 && focusLine < lines.length ? focusLine : Math.max(0, at))

  function lineKey(e, line) {
    if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); seek(line) }
    else if (['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(e.key)) hold()
  }
</script>

{#if !hasSong}
  <Empty icon={MicVocal} text="Lyrics show up here while a song plays." />
{:else if !ours || view.loading}
  <Empty text="Looking for lyrics…" delay={800} />
{:else if view.unavailable}
  <Empty icon={MicVocal} text="The lyrics can't be fetched right now." />
{:else if !lines.length}
  <Empty icon={MicVocal} text="No lyrics for this song." />
{:else}
  <!-- svelte-ignore a11y_no_static_element_interactions (scrolling by hand only pauses the following) -->
  <div class="lyrics gk-scroll {size}" class:synced bind:this={scroller} onwheel={hold} ontouchmove={hold}>
    {#if synced}
      <div class="lines" role="listbox" aria-label="Lyrics" use:listNav={{ select: false }}>
        {#each lines as line, i}
          {@const st = i === active ? 'now' : i <= at ? 'past' : 'next'}
          {@const words = st === 'now' && settings.lyricsWords && line.words?.length ? line.words : null}
          <div
            class="line {st}"
            role="option"
            tabindex={i === tabLine ? 0 : -1}
            data-line={i}
            aria-selected={st === 'now'}
            onclick={() => seek(line)}
            onkeydown={(e) => lineKey(e, line)}
            onfocus={() => (focusLine = i)}
          >
            {#if words}
              {#each words as w, j}<span class="word" style="--p: {fill(words, j, line, lines[i + 1]) * 100}%">{w.text}</span>{/each}
            {:else}
              {line.text || '♪'}
            {/if}
          </div>
        {/each}
      </div>
    {:else}
      <div class="plain gk-selectable">
        {#each lines as line}<p>{line.text || ' '}</p>{/each}
      </div>
    {/if}
    {#if lyrics?.credit}<p class="credit">{lyrics.credit}</p>{/if}
  </div>
{/if}

<style>
  .lyrics { position: relative; height: 100%; padding: 30% var(--space-4) 50%; scrollbar-width: none; }
  /* Synced lines fade out at the edges. */
  .lyrics.synced {
    mask-image: linear-gradient(transparent, #000 10%, #000 85%, transparent);
    -webkit-mask-image: linear-gradient(transparent, #000 10%, #000 85%, transparent);
  }
  .lyrics::-webkit-scrollbar { display: none; }
  .lines { display: flex; flex-direction: column; gap: var(--space-2); outline: none; }
  /* Lines not being sung use --text-2 (at least 4.5:1 on the window in both themes), so they stay readable; the
     line being sung is --text. */
  .line {
    display: block; width: 100%; text-align: left; border-radius: var(--radius-md); cursor: default;
    padding: var(--space-3) var(--space-4); font-size: 22px; line-height: 1.3; font-weight: var(--weight-semibold);
    color: var(--text-2); overflow-wrap: anywhere; white-space: pre-wrap;
    transition: color var(--duration-slow);
  }
  .line:hover { background: var(--hover); }
  .line.now { color: var(--text); }
  .md .line { font-size: var(--text-lg); padding: var(--space-3); line-height: var(--leading-tight); }
  .lg .line { font-size: 30px; line-height: 1.25; padding: var(--space-4) var(--space-4); }
  .word {
    color: transparent; -webkit-background-clip: text; background-clip: text;
    background-image: linear-gradient(90deg, var(--text) var(--p), var(--text-2) var(--p));
  }
  .plain { font-size: var(--text-lg); line-height: 1.6; color: var(--text); padding: 0 var(--space-4); }
  .plain p { margin: 0; overflow-wrap: anywhere; }
  .lyrics:has(.plain) { padding-top: var(--space-4); }
  .credit { margin: var(--space-7) var(--space-4) 0; font-size: var(--text-sm); color: var(--text-2); }
  @media (prefers-reduced-motion: reduce) { .line { transition: none; } }
</style>
