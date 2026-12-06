<!-- The app's own content goes here. The template shows only an empty state. -->
<script>
  import LayoutGrid from '@lucide/svelte/icons/layout-grid'
</script>

<div class="empty gk-drag">
  <LayoutGrid size={40} strokeWidth={1.25} aria-hidden="true" />
  <h1>GoobKit Template</h1>
</div>

<style>
  .empty { height: 100%; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: var(--space-5); color: var(--text-2); }
  h1 { margin: 0; font-size: var(--text-lg); font-weight: var(--weight-medium); color: var(--text-2); }
</style>
