<!--
  The window as a frame: one background (--frame) holding the top bar across the top, the sidebar on the left and
  the bottom bar (the transport) across the bottom, with nothing separating them but space. The page itself goes in
  `children`, which App lays out as the content card and the right panel.
  macOS: the title bar is hidden and the traffic lights sit at the top bar's left end, which leaves them room
  (html[data-titlebar='inset']); the top bar drags the window, its controls don't. Elsewhere there are no traffic
  lights and the bar starts flush.
  A local variant of GoobKit's AppWindow (the frame-and-card look); docs/feedback.md lists it as a kit candidate.
-->
<script>
  let { sidebar, toolbar, bottom = undefined, children, sidebarWidth = 232 } = $props()
</script>

<div class="frame" style="--sidebar-width: {sidebarWidth}px">
  <header class="top gk-drag">{@render toolbar?.()}</header>
  <aside class="side">{@render sidebar?.()}</aside>
  <main class="body">{@render children?.()}</main>
  {#if bottom}<div class="bottom">{@render bottom()}</div>{/if}
</div>

<style>
  .frame {
    --lights: var(--space-5); /* room left of the top bar's first control */
    height: 100%; min-height: 0; display: grid; background: var(--frame); container: frame / inline-size;
    grid-template-columns: var(--sidebar-width) minmax(0, 1fr);
    grid-template-rows: var(--topbar-height, 48px) minmax(0, 1fr) auto;
    grid-template-areas: 'top top' 'side body' 'bottom bottom';
  }
  :global(html[data-titlebar='inset']) .frame { --lights: 84px; --topbar-height: 52px; }
  .top { grid-area: top; min-width: 0; display: flex; align-items: center; padding: 0 var(--space-5) 0 0; }
  .top :global(button), .top :global(input) { --wails-draggable: no-drag; }
  .side { grid-area: side; min-width: 0; min-height: 0; display: flex; flex-direction: column; }
  .body { grid-area: body; min-width: 0; min-height: 0; position: relative; display: flex; }
  .bottom { grid-area: bottom; min-width: 0; }
</style>
