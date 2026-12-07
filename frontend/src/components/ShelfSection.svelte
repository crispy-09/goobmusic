<!--
  A titled section of a page (Home's shelves, an artist's albums, search results): the bold title, its own buttons
  (`actions`), "Show all" when there is more (`onshowall`), and on the right, for a shelf that scrolls sideways
  (`scroller`, the element that scrolls) or pages (`onpage(dir)` with `canBack`/`canForward`), a paired ‹ › group
  that moves it by a screenful.
-->
<script>
  import { IconButton } from '@goobkit/ui'
  import ChevronLeft from '@lucide/svelte/icons/chevron-left'
  import ChevronRight from '@lucide/svelte/icons/chevron-right'

  let {
    title, onshowall = undefined, showAllLabel = 'Show all', scroller = null, actions = undefined, head = undefined,
    onpage = undefined, canBack = false, canForward = false, children,
  } = $props()

  // Which way the shelf can still scroll.
  let canLeft = $state(false)
  let canRight = $state(false)
  $effect(() => {
    const s = scroller
    if (!s) return
    const update = () => {
      canLeft = s.scrollLeft > 4
      canRight = s.scrollLeft + s.clientWidth < s.scrollWidth - 4
    }
    update()
    const ro = new ResizeObserver(update)
    ro.observe(s)
    const mo = new MutationObserver(update)
    mo.observe(s, { childList: true })
    s.addEventListener('scroll', update, { passive: true })
    return () => { ro.disconnect(); mo.disconnect(); s.removeEventListener('scroll', update) }
  })
  const page = (dir) => scroller?.scrollBy({ left: dir * scroller.clientWidth * 0.85, behavior: 'smooth' })
</script>

<section class="shelf">
  <div class="head">
    <h2>{title}</h2>
    {@render head?.()}
    <div class="tools">
      {@render actions?.()}
      {#if onshowall}<button type="button" class="all" onclick={onshowall}>{showAllLabel}</button>{/if}
      {#if onpage && (canBack || canForward)}
        <span class="pair">
          <IconButton icon={ChevronLeft} label="Back" size="sm" disabled={!canBack} onclick={() => onpage(-1)} />
          <IconButton icon={ChevronRight} label="More" size="sm" disabled={!canForward} onclick={() => onpage(1)} />
        </span>
      {:else if scroller && (canLeft || canRight)}
        <span class="pair">
          <IconButton icon={ChevronLeft} label="Scroll back" size="sm" disabled={!canLeft} onclick={() => page(-1)} />
          <IconButton icon={ChevronRight} label="Scroll forward" size="sm" disabled={!canRight} onclick={() => page(1)} />
        </span>
      {/if}
    </div>
  </div>
  {@render children()}
</section>

<style>
  .shelf { display: flex; flex-direction: column; gap: var(--space-5); min-width: 0; }
  .head { display: flex; align-items: center; gap: var(--space-4); padding: 0 var(--content-pad, var(--space-7)); min-height: 34px; }
  h2 {
    flex: 1; min-width: 0; margin: 0; font-size: var(--text-2xl); font-weight: 700; letter-spacing: -0.005em;
    overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  }
  .tools { display: flex; align-items: center; gap: var(--space-3); flex: none; }
  /* ‹ › as one group: two outlined squares side by side. */
  .pair { display: inline-flex; gap: var(--space-3); }
  .pair :global(.gk-icon-button) {
    width: 32px; height: 32px; border-radius: var(--radius-md); color: var(--text);
    box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--text) 16%, transparent);
  }
  .pair :global(.gk-icon-button:focus-visible) { box-shadow: var(--focus-ring); }
  .all {
    border: none; background: none; padding: var(--space-2) var(--space-3); border-radius: var(--radius-sm);
    font-size: var(--text-md); font-weight: var(--weight-medium); color: var(--text-2);
  }
  .all:hover { background: var(--hover); color: var(--text); }
</style>
