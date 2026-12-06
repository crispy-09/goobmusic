<!-- The keyboard shortcuts (Cmd+/, or from Settings), listed from the same table the window handles them with. -->
<script>
  import { Dialog, Button, formatShortcut } from '@goobkit/ui'
  import { shortcutGroups } from '../lib/keys.js'

  let { open = $bindable(false) } = $props()
  const show = (k) => (k.includes('+') ? formatShortcut(k) : k)
</script>

<Dialog bind:open title="Keyboard shortcuts" width={440}>
  <div class="groups">
    {#each shortcutGroups as g}
      <section>
        <h3>{g.title}</h3>
        <dl>
          {#each g.items as it}
            <div class="row">
              <dt>{it.label}</dt>
              <dd>{#each it.keys as k, i}{#if i}<span class="or">or</span>{/if}<kbd>{show(k)}</kbd>{/each}</dd>
            </div>
          {/each}
        </dl>
      </section>
    {/each}
  </div>
  {#snippet actions()}<Button variant="primary" onclick={() => (open = false)}>Done</Button>{/snippet}
</Dialog>

<style>
  .groups { display: flex; flex-direction: column; gap: var(--space-6); }
  h3 { margin: 0 0 var(--space-3); font-size: var(--text-xs); font-weight: var(--weight-semibold); color: var(--text-2); }
  dl { margin: 0; display: flex; flex-direction: column; gap: var(--space-2); }
  .row { display: flex; align-items: center; gap: var(--space-5); }
  dt { flex: 1; min-width: 0; font-size: var(--text-md); }
  dd { margin: 0; display: flex; align-items: center; gap: var(--space-2); flex: none; }
  kbd {
    font-family: var(--font-sans); font-size: var(--text-sm); min-width: 22px; text-align: center;
    padding: 1px var(--space-3); border-radius: var(--radius-xs); background: var(--fill); color: var(--text);
  }
  .or { font-size: var(--text-xs); color: var(--text-2); }
</style>
