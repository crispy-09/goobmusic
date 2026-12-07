<!--
  The download control in a page header's actions row (album, playlist, Liked). Not downloaded: a Download button.
  Downloaded (or downloading): the same button pressed, opening a menu (pause or resume, retry, remove), a short
  line saying how far it is, and the "Keep downloaded" switch: on, songs added on the server are fetched too and
  removed ones are dropped.
  kind: album | playlist | liked. Hidden while downloads are off. `next`: a snippet drawn right after the button,
  before the line and the switch (the header's ⋯), so the icon buttons stay together.
-->
<script>
  import { IconButton, Menu, Switch, tooltip } from '@goobkit/ui'
  import ArrowDownToLine from '@lucide/svelte/icons/arrow-down-to-line'
  import CircleArrowDown from '@lucide/svelte/icons/circle-arrow-down'
  import Pause from '@lucide/svelte/icons/pause'
  import Play from '@lucide/svelte/icons/play'
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw'
  import Trash2 from '@lucide/svelte/icons/trash-2'
  import ListChecks from '@lucide/svelte/icons/list-checks'
  import { dl, downloads, downloadsOn, keptAs, offlineNow } from '../lib/downloads.svelte.js'
  import { navigate } from '../lib/nav.svelte.js'

  let { kind, id = '', disabled = false, next = undefined } = $props()

  const k = $derived(keptAs(kind, id))
  let busy = $state(false)
  let menu = $state({ open: false, anchor: null })

  const what = $derived({ album: 'album', playlist: 'playlist', liked: 'liked songs' }[kind] ?? 'list')
  const line = $derived.by(() => {
    if (!k) return ''
    if (k.done === k.total) return k.total ? 'Downloaded' : ''
    if (dl.status.paused || k.paused) return `Paused · ${k.done} of ${k.total}`
    if (k.failed && k.done + k.failed === k.total) return `${k.done} of ${k.total} · ${k.failed} couldn’t be downloaded`
    if (dl.status.problem === 'offline' || offlineNow()) return `${k.done} of ${k.total} · waiting for the server`
    if (dl.status.problem === 'limit') return `${k.done} of ${k.total} · size limit reached`
    if (dl.status.problem === 'disk') return `${k.done} of ${k.total} · disk nearly full`
    return `Downloading ${k.done} of ${k.total}`
  })

  async function add() {
    busy = true
    await downloads.add(kind, id)
    busy = false
  }

  const items = $derived(
    k
      ? [
          ...(k.done + k.failed >= k.total && !k.paused
            ? []
            : [k.paused
                ? { label: 'Resume downloading', icon: Play, onSelect: () => downloads.pause(k.key, false) }
                : { label: 'Pause downloading', icon: Pause, onSelect: () => downloads.pause(k.key, true) }]),
          ...(k.failed ? [{ label: 'Try again', icon: RotateCcw, onSelect: () => downloads.retry(k.key) }] : []),
          { label: 'Show downloads', icon: ListChecks, onSelect: () => navigate({ view: 'downloads' }) },
          { separator: true },
          { label: 'Remove download', icon: Trash2, danger: true, onSelect: () => downloads.remove(kind, id) },
        ]
      : [],
  )
</script>

{#if downloadsOn()}
  {#if !k}
    <IconButton variant="outlined" icon={ArrowDownToLine} label="Download the {what}" disabled={disabled || busy || offlineNow()} onclick={add} />
    {@render next?.()}
  {:else}
    <IconButton
      variant="outlined"
      icon={CircleArrowDown}
      label="Download options"
      pressed={true}
      aria-haspopup="menu"
      onclick={(e) => (menu = { open: true, anchor: e.currentTarget.getBoundingClientRect() })}
    />
    {@render next?.()}
    <span class="state">{line}</span>
    {#if kind !== 'song'}
      <span class="keep" use:tooltip={`Songs added to the ${what} on the server are downloaded too, and songs taken out of it are removed.`}>
        <Switch checked={k.keep} label="Keep downloaded" onchange={(on) => downloads.setKeep(kind, id, on)} />
        <span aria-hidden="true">Keep downloaded</span>
      </span>
    {/if}
    <Menu bind:open={menu.open} anchor={menu.anchor} {items} label="Download" />
  {/if}
{:else}
  {@render next?.()}
{/if}

<style>
  .state { font-size: var(--text-md); color: var(--text-2); white-space: nowrap; font-variant-numeric: tabular-nums; }
  .keep { display: inline-flex; align-items: center; gap: var(--space-3); font-size: var(--text-md); color: var(--text-2); white-space: nowrap; }
</style>
