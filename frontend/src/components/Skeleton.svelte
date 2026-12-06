<!--
  Grey shapes where content is loading, so the page keeps its layout instead of jumping when it arrives.
  kind: 'shelf' (a row of album tiles) | 'grid' (a wrapping grid of tiles) | 'rows' (song rows) | 'tiles' (Home's
  playlist tiles) | 'header' (a page header). They fade in after a moment, so quick loads don't flash.
-->
<script>
  let { kind = 'shelf', count = 8 } = $props()
</script>

<div class="sk {kind}" aria-hidden="true">
  {#if kind === 'header'}
    <div class="box art"></div>
    <div class="lines"><div class="line w30"></div><div class="line big w60"></div><div class="line w40"></div><div class="line btn"></div></div>
  {:else}
    {#each { length: count } as _}
      {#if kind === 'rows'}
        <div class="row"><div class="box sq"></div><div class="lines"><div class="line w40"></div><div class="line w25"></div></div></div>
      {:else if kind === 'tiles'}
        <div class="qt"><div class="box sq"></div><div class="line w60"></div></div>
      {:else}
        <div class="tile"><div class="box cover"></div><div class="line w70"></div><div class="line w40"></div></div>
      {/if}
    {/each}
  {/if}
</div>
<span class="gk-visually-hidden" role="status">Loading</span>

<style>
  .sk { opacity: 0; animation: sk-in var(--duration-slow) 0.25s forwards, sk-pulse 1.6s 0.5s ease-in-out infinite; }
  @keyframes sk-in { to { opacity: 1; } }
  @keyframes sk-pulse { 50% { opacity: 0.55; } }
  @media (prefers-reduced-motion: reduce) { .sk { animation: sk-in 0s 0.25s forwards; } }
  .box, .line { background: var(--fill); border-radius: var(--radius-sm); }
  .line { height: 10px; margin-top: var(--space-3); }
  .line.big { height: 22px; }
  .line.btn { height: 30px; width: 180px; margin-top: var(--space-6); border-radius: var(--radius-lg); }
  .w25 { width: 25%; } .w30 { width: 30%; } .w40 { width: 40%; } .w60 { width: 60%; } .w70 { width: 70%; }
  .shelf { display: flex; gap: var(--space-5); overflow: hidden; padding: 0 var(--content-pad, var(--space-7)); }
  .shelf .tile { flex: none; width: clamp(132px, 16cqw, 176px); }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: var(--space-6) var(--space-5); }
  .cover { aspect-ratio: 1; border-radius: var(--radius-md); }
  .rows { display: flex; flex-direction: column; }
  .row { height: 52px; display: flex; align-items: center; gap: var(--space-4); padding: 0 var(--space-4); }
  .row .lines { flex: 1; }
  .row .line:first-child { margin-top: 0; }
  .sq { width: 36px; height: 36px; flex: none; }
  .tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: var(--space-4); padding: 0 var(--content-pad, var(--space-7)); }
  .qt { display: flex; align-items: center; gap: var(--space-4); height: 56px; padding: 0 var(--space-3); background: var(--surface); border-radius: var(--radius-lg); }
  .qt .sq { width: 40px; height: 40px; }
  .qt .line { flex: 1; margin: 0; }
  .header { display: flex; gap: var(--space-7); align-items: flex-end; padding: var(--space-7) var(--content-pad, var(--space-7)); }
  .art { width: 200px; height: 200px; border-radius: var(--radius-lg); flex: none; }
  .header .lines { flex: 1; }
</style>
