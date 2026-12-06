<!--
  Home's sections as a list: each switched on or off, and moved with the arrow buttons, Alt+↑/↓ on a row, or by
  dragging. Used in Settings > Home and in Home's Edit Home mode. Edits the "home" setting through lib/home.js.
-->
<script>
  import { tick } from 'svelte'
  import { IconButton, Switch, SettingsGroup } from '@goobkit/ui'
  import ArrowUp from '@lucide/svelte/icons/arrow-up'
  import ArrowDown from '@lucide/svelte/icons/arrow-down'
  import GripVertical from '@lucide/svelte/icons/grip-vertical'
  import { homeSections, setSectionOn, moveSection } from '../lib/home.js'

  const list = $derived(homeSections())

  let box = $state()
  async function move(id, to, refocus) {
    moveSection(id, to)
    if (!refocus) return
    await tick()
    box?.querySelector(`[data-id="${id}"]`)?.focus()
  }

  // On a row: Space or Enter switches it (WebKit's Tab skips buttons unless the system's keyboard navigation is
  // on, so the row itself does what its controls do), Alt+↑/↓ moves it.
  function rowKey(e, s, i) {
    if (e.target !== e.currentTarget) return
    if ((e.key === ' ' || e.key === 'Enter') && !e.altKey) { e.preventDefault(); setSectionOn(s.id, !s.on); return }
    if (!e.altKey) return
    if (e.key === 'ArrowUp' && i > 0) { e.preventDefault(); move(s.id, i - 1, true) }
    else if (e.key === 'ArrowDown' && i < list.length - 1) { e.preventDefault(); move(s.id, i + 1, true) }
  }

  // Dragging: the row taken and the gap it would land in (0..n, "before row g").
  let from = $state(-1)
  let gap = $state(-1)
  function over(e, i) {
    if (from < 0) return
    e.preventDefault()
    const r = e.currentTarget.getBoundingClientRect()
    gap = e.clientY < r.top + r.height / 2 ? i : i + 1
  }
  function drop(e) {
    if (from < 0) return
    e.preventDefault()
    const f = from, g = gap
    from = gap = -1
    if (g >= 0) move(list[f].id, g > f ? g - 1 : g, false)
  }
</script>

<SettingsGroup title="Sections" footer="Switch a section on or off (Space on a row). Drag it, or use the arrows (Alt+↑/↓ on a row), to change the order.">
<!-- svelte-ignore a11y_no_static_element_interactions (dropping is a pointer extra; the buttons and Alt+arrows move rows) -->
<div class="sections" bind:this={box} role="list" aria-label="Home sections" ondragover={(e) => from >= 0 && e.preventDefault()} ondrop={drop}>
  {#each list as s, i (s.id)}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (a row takes focus for Alt+arrow moves) -->
    <div
      class="row"
      class:off={!s.on}
      role="listitem"
      tabindex="0"
      data-id={s.id}
      aria-label="{s.label}, {s.on ? 'shown' : 'hidden'}. Space switches it; Alt and the arrow keys move it."
      draggable="true"
      ondragstart={(e) => { from = i; e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', s.id) }}
      ondragover={(e) => over(e, i)}
      ondragend={() => (from = gap = -1)}
      onkeydown={(e) => rowKey(e, s, i)}
      data-dragging={i === from || undefined}
      data-gap={from >= 0 && gap === i ? 'before' : from >= 0 && gap === i + 1 && i === list.length - 1 ? 'after' : undefined}
    >
      <span class="grip" aria-hidden="true"><GripVertical size={15} strokeWidth={2} /></span>
      <div class="text">
        <span class="label">{s.label}</span>
        <span class="sub">{s.text}</span>
      </div>
      <IconButton icon={ArrowUp} label="Move up" size="sm" disabled={i === 0} onclick={() => move(s.id, i - 1, false)} />
      <IconButton icon={ArrowDown} label="Move down" size="sm" disabled={i === list.length - 1} onclick={() => move(s.id, i + 1, false)} />
      <Switch checked={s.on} label="Show {s.label}" onchange={(on) => setSectionOn(s.id, on)} />
    </div>
  {/each}
</div>
</SettingsGroup>

<style>
  .sections { display: flex; flex-direction: column; }
  .row {
    display: flex; align-items: center; gap: var(--space-3); min-height: 52px; padding: var(--space-3) var(--space-5) var(--space-3) var(--space-3);
    outline-offset: -2px;
  }
  .row + .row { border-top: 0.5px solid var(--separator); }
  .grip { color: var(--text-3); display: grid; place-items: center; cursor: grab; flex: none; }
  .text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 1px; }
  .label { font-size: var(--text-base); }
  .sub { font-size: var(--text-sm); color: var(--text-2); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .off .label { color: var(--text-2); }
  .row :global(.gk-switch) { margin-left: var(--space-3); }
  [data-dragging] { opacity: 0.35; }
  [data-gap='before'] { box-shadow: inset 0 2px 0 var(--accent); }
  [data-gap='after'] { box-shadow: inset 0 -2px 0 var(--accent); }
</style>
