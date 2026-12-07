<!--
  The title row at the top of a library view (Albums, Artists, Songs…): the title, a short count beside it, and the
  view's own controls (a sort picker, a filter, "New playlist"). Back, forward and search are in the top bar.
-->
<script>
  let { title = '', note = '', actions = undefined } = $props()
</script>

<header class="pane-header">
  <h1>{title}</h1>
  {#if note}<span class="note">{note}</span>{/if}
  {#if actions}<div class="actions">{@render actions()}</div>{/if}
</header>

<style>
  .pane-header {
    display: flex; align-items: baseline; gap: var(--space-5); flex-wrap: wrap; row-gap: var(--space-4);
    padding: var(--space-6) var(--content-pad, var(--space-7)) var(--space-5);
  }
  h1 { margin: 0; font-size: calc(var(--text-2xl) * 1.5); font-weight: 700; letter-spacing: -0.01em; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .note { flex: 1; font-size: var(--text-md); color: var(--text-2); white-space: nowrap; }
  .actions { margin-left: auto; align-self: center; display: flex; align-items: center; gap: var(--space-3); min-width: 0; }
</style>
