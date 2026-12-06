<!-- A calm message in the middle of an empty or loading pane. `delay` (ms) keeps quick loads from flashing it. -->
<script>
  let { icon: Icon = null, title = '', text = '', delay = 0, children = undefined } = $props()
  let shown = $state(false)
  $effect(() => {
    if (!delay) { shown = true; return }
    const t = setTimeout(() => (shown = true), delay)
    return () => clearTimeout(t)
  })
</script>

<div class="empty" class:shown>
  {#if Icon}<Icon size={36} strokeWidth={1.25} aria-hidden="true" />{/if}
  {#if title}<p class="title">{title}</p>{/if}
  {#if text}<p class="text">{text}</p>{/if}
  {@render children?.()}
</div>

<style>
  .empty {
    flex: 1; min-height: 160px; display: flex; flex-direction: column; align-items: center; justify-content: center;
    gap: var(--space-3); padding: var(--space-8) var(--space-7); text-align: center; color: var(--text-2);
    opacity: 0; transition: opacity var(--duration-slow);
  }
  .shown { opacity: 1; }
  .empty > :global(svg) { color: var(--text-3); margin-bottom: var(--space-3); }
  p { margin: 0; max-width: 360px; }
  .title { font-size: var(--text-lg); font-weight: var(--weight-medium); color: var(--text); }
  .text { font-size: var(--text-md); }
</style>
