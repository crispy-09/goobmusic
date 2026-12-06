<!--
  A long list drawn a screenful at a time: only the rows in view (and `overscan` either side) are in the page, at
  a fixed `rowHeight`, so a playlist of thousands of songs scrolls as smoothly as one of ten. The list scrolls with
  its nearest scrolling ancestor (the view), so a page header and other sections can sit above it.
  row: snippet(item, index). start/end (bindable): the rows drawn. onend(): called when the rows in view come within `endRows` of the end (load more).
  scrollToIndex(i) brings a row into view (keyboard moves).
-->
<script>
  import { onMount } from 'svelte'

  let {
    items = [], rowHeight = 52, overscan = 10, endRows = 40, row, onend = undefined, key = (it, i) => i,
    start = $bindable(0), end = $bindable(30), ...rest
  } = $props()

  let el = $state()
  let scroller = null

  // Where the list starts inside the scroller's content (headers above it move it down).
  function offset() {
    return el.getBoundingClientRect().top - scroller.getBoundingClientRect().top + scroller.scrollTop
  }

  function measure() {
    if (!el || !scroller) return
    const top = scroller.scrollTop - offset()
    const first = Math.max(0, Math.floor(top / rowHeight) - overscan)
    const last = Math.min(items.length, Math.ceil((top + scroller.clientHeight) / rowHeight) + overscan)
    if (first !== start) start = first
    if (last !== end) end = last
    if (onend && last >= items.length - endRows) onend()
  }

  function scrollParent(node) {
    for (let p = node.parentElement; p; p = p.parentElement) {
      const o = getComputedStyle(p).overflowY
      if (o === 'auto' || o === 'scroll') return p
    }
    return document.scrollingElement
  }

  onMount(() => {
    scroller = scrollParent(el)
    const ro = new ResizeObserver(measure)
    ro.observe(scroller)
    scroller.addEventListener('scroll', measure, { passive: true })
    measure()
    return () => {
      ro.disconnect()
      scroller.removeEventListener('scroll', measure)
    }
  })

  // More rows (a page loaded, a filter changed): draw what is now in view.
  $effect(() => { items.length; rowHeight; queueMicrotask(measure) })

  /** Scrolls just enough to show row i. */
  export function scrollToIndex(i) {
    if (!el || !scroller) return
    const top = offset() + i * rowHeight
    const view = scroller.scrollTop
    // a sticky bar over the scroller's top edge would hide the row: keep a little room
    const pad = rowHeight
    if (top < view + pad) scroller.scrollTop = Math.max(0, top - pad)
    else if (top + rowHeight > view + scroller.clientHeight) scroller.scrollTop = top + rowHeight - scroller.clientHeight
    measure()
  }

  const shown = $derived(items.slice(start, Math.max(start, end)))
</script>

<div bind:this={el} class="virtual" style="height: {items.length * rowHeight}px" {...rest}>
  <div class="window" style="transform: translateY({start * rowHeight}px)">
    {#each shown as it, j (key(it, start + j))}
      {@render row(it, start + j)}
    {/each}
  </div>
</div>

<style>
  .virtual { position: relative; contain: layout; }
  .window { position: absolute; left: 0; right: 0; top: 0; will-change: transform; }
</style>
