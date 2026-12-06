<!--
  Downloads: how much they take (against the limit and the disk), what is downloading now (with progress), and
  everything downloaded (albums, playlists, the liked songs, single songs), each with its progress, "Keep
  downloaded" and a menu (open, pause or resume, try again, remove). Pause all / Resume all in the header.
-->
<script>
  import { Button, IconButton, Menu, Notice, ProgressBar, Switch, tooltip } from '@goobkit/ui'
  import Pause from '@lucide/svelte/icons/pause'
  import Play from '@lucide/svelte/icons/play'
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw'
  import Ellipsis from '@lucide/svelte/icons/ellipsis'
  import Trash2 from '@lucide/svelte/icons/trash-2'
  import ArrowDownToLine from '@lucide/svelte/icons/arrow-down-to-line'
  import Settings from '@lucide/svelte/icons/settings'
  import Heart from '@lucide/svelte/icons/heart'
  import ExternalLink from '@lucide/svelte/icons/arrow-up-right'
  import PaneHeader from '../components/PaneHeader.svelte'
  import Cover from '../components/Cover.svelte'
  import Empty from '../components/Empty.svelte'
  import { dl, downloads, downloadsOn, bytes, problemText } from '../lib/downloads.svelte.js'
  import { navigate, openOverlay } from '../lib/nav.svelte.js'
  import { keepScroll } from '../lib/scroll.js'
  import { plural } from '../lib/util.js'

  let { route } = $props()

  const st = $derived(dl.status)
  const cols = $derived([...st.collections].reverse()) // newest first
  const usage = $derived.by(() => {
    const parts = [st.limit > 0 ? `${bytes(st.used)} of ${bytes(st.limit)} used` : `${bytes(st.used)} used`]
    if (st.free >= 0) parts.push(`${bytes(st.free)} free on this disk`)
    return parts.join(' · ')
  })
  const kindName = { album: 'Album', playlist: 'Playlist', liked: 'Liked songs', song: 'Song' }

  function open(c) {
    if (c.kind === 'album') navigate({ view: 'album', id: c.id, title: c.name })
    else if (c.kind === 'playlist') navigate({ view: 'playlist', id: c.id, title: c.name })
    else if (c.kind === 'liked') navigate({ view: 'liked' })
  }

  function line(c) {
    const size = c.bytes ? ` · ${bytes(c.bytes)}` : ''
    if (c.kind === 'song') return (c.done ? 'Downloaded' : c.failed ? 'Couldn’t be downloaded' : 'Waiting') + size
    const base = c.done === c.total ? plural(c.total, 'song') : `${c.done} of ${plural(c.total, 'song')}`
    const extra = c.failed ? ` · ${c.failed} couldn’t be downloaded` : c.paused && c.done < c.total ? ' · paused' : ''
    return base + size + extra
  }

  let menu = $state({ open: false, anchor: null, c: null })
  const items = $derived.by(() => {
    const c = menu.c
    if (!c) return []
    return [
      ...(c.kind !== 'song' ? [{ label: 'Open', icon: ExternalLink, onSelect: () => open(c) }] : []),
      ...(c.done < c.total
        ? [c.paused
            ? { label: 'Resume', icon: Play, onSelect: () => downloads.pause(c.key, false) }
            : { label: 'Pause', icon: Pause, onSelect: () => downloads.pause(c.key, true) }]
        : []),
      ...(c.failed ? [{ label: 'Try again', icon: RotateCcw, onSelect: () => downloads.retry(c.key) }] : []),
      { separator: true },
      { label: 'Remove download', icon: Trash2, danger: true, onSelect: () => downloads.remove(c.kind, c.id) },
    ]
  })
  function pendingText(c) {
    const name = c.name || kindName[c.kind]
    if (c.pendingWhole) return `“${name}” is no longer on the server. Remove its ${plural(c.pending, 'downloaded song')}, or keep them (it stops following the server)?`
    return `${plural(c.pending, 'song')} of “${name}” ${c.pending === 1 ? 'is' : 'are'} no longer on the server. Remove ${c.pending === 1 ? 'it' : 'them'} from this computer, or keep ${c.pending === 1 ? 'it' : 'them'}?`
  }
  const rate = (a) => (a.rate > 0 ? ` · ${bytes(a.rate)}/s` : '')
</script>

<div class="view gk-scroll" use:keepScroll={route}>
  <PaneHeader title="Downloads" note={st.songs ? `${plural(st.songs, 'song')} · ${bytes(st.used)}` : ''}>
    {#snippet actions()}
      {#if st.failed}
        <Button size="sm" icon={RotateCcw} onclick={() => downloads.retry('')}>Try again</Button>
      {/if}
      {#if st.waiting || st.paused}
        <Button size="sm" icon={st.paused ? Play : Pause} onclick={() => downloads.pause('', !st.paused)}>{st.paused ? 'Resume all' : 'Pause all'}</Button>
      {/if}
      <IconButton icon={Settings} label="Download settings" onclick={() => openOverlay('settings', 'downloads')} />
    {/snippet}
  </PaneHeader>

  <div class="body">
    {#if !downloadsOn()}
      <Empty icon={ArrowDownToLine} title="Downloads are off" text="Turn them on in Settings > Downloads to keep music on this computer." />
    {:else}
      <div class="usage">
        {#if st.limit > 0}
          <ProgressBar value={st.used / st.limit} label={usage} />
        {:else}
          <p class="quiet">{usage}</p>
        {/if}
      </div>
      {#if st.moving}
        <Notice>Moving the downloads to the new folder…</Notice>
      {:else if problemText() && (st.waiting || ['move', 'unavailable', 'newer', 'folder'].includes(st.problem))}
        <Notice tone={st.problem === 'offline' ? 'info' : 'warning'}>{problemText()}</Notice>
      {/if}

      {#each cols.filter((c) => c.pending) as c (c.key)}
        <!-- songs the server no longer lists, a large share: kept until the user says (offline.ResolvePending) -->
        <div class="pending">
          <Notice tone="warning">{pendingText(c)}</Notice>
          <div class="pending-actions">
            <Button size="sm" variant="danger" onclick={() => downloads.resolve(c.key, true)}>Remove</Button>
            <Button size="sm" onclick={() => downloads.resolve(c.key, false)}>Keep</Button>
          </div>
        </div>
      {/each}

      {#if st.active.length}
        <section>
          <h2>Downloading now</h2>
          {#each st.active as a (a.id)}
            <div class="row">
              <Cover id={a.coverArt} size={40} px={80} />
              <div class="main">
                <span class="title">{a.title || 'Untitled'}</span>
                <ProgressBar value={a.total > 0 ? a.done / a.total : undefined} label={a.artist} detail={`${bytes(a.done)} of ${bytes(a.total)}${rate(a)}`} />
              </div>
            </div>
          {/each}
          {#if st.waiting > st.active.length}
            <p class="quiet">{plural(st.waiting - st.active.length, 'more song')} to go{st.paused ? ' (paused)' : st.metered ? ' (waiting for an unmetered network)' : ''}.</p>
          {/if}
        </section>
      {/if}

      {#if cols.length}
        <section>
          <h2>Downloaded</h2>
          {#each cols as c (c.key)}
            <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions (the name is a button) -->
            <div class="row" oncontextmenu={(e) => { e.preventDefault(); menu = { open: true, anchor: { x: e.clientX, y: e.clientY }, c } }}>
              {#if c.kind === 'liked'}
                <span class="liked"><Heart size={18} strokeWidth={2} aria-hidden="true" /></span>
              {:else}
                <Cover id={c.coverArt} size={40} px={80} />
              {/if}
              <div class="main">
                {#if c.kind === 'song'}
                  <span class="title">{c.name || 'Untitled'}</span>
                {:else}
                  <button type="button" class="title link" onclick={() => open(c)}>{c.name || kindName[c.kind]}</button>
                {/if}
                <span class="sub">{[kindName[c.kind], c.artist].filter(Boolean).join(' · ')} · {line(c)}</span>
              </div>
              {#if c.kind !== 'song'}
                <span class="keep" use:tooltip={'Keep downloaded: songs added on the server are downloaded too, and songs taken out are removed.'}>
                  <Switch checked={c.keep} label="Keep downloaded" onchange={(on) => downloads.setKeep(c.kind, c.id, on)} />
                </span>
              {/if}
              <IconButton icon={Ellipsis} label="More" size="sm" aria-haspopup="menu" onclick={(e) => (menu = { open: true, anchor: e.currentTarget.getBoundingClientRect(), c })} />
            </div>
          {/each}
        </section>
      {:else if !['unavailable', 'newer', 'folder'].includes(st.problem)}
        <Empty icon={ArrowDownToLine} title="Nothing downloaded yet" text="Download an album or playlist with the button on its page, your liked songs from Liked, or a song from its menu. Downloaded music plays without the server." />
      {/if}
    {/if}
  </div>
</div>
<Menu bind:open={menu.open} anchor={menu.anchor} {items} label="Download" />

<style>
  .view { height: 100%; container-type: inline-size; }
  .body { padding: 0 var(--content-pad, var(--space-7)) var(--space-8); display: flex; flex-direction: column; gap: var(--space-6); max-width: 860px; }
  .usage { max-width: 520px; }
  .pending { display: flex; flex-direction: column; gap: var(--space-2); }
  .pending-actions { display: flex; gap: var(--space-3); }
  section { display: flex; flex-direction: column; gap: var(--space-1); }
  h2 { margin: 0 0 var(--space-3); font-size: var(--text-lg); font-weight: var(--weight-semibold); }
  .row { display: flex; align-items: center; gap: var(--space-5); padding: var(--space-3) var(--space-3); border-radius: var(--radius-md); min-height: 56px; }
  .row:hover { background: var(--hover); }
  .main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: var(--space-1); }
  .title { font-size: var(--text-base); font-weight: var(--weight-medium); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .link { border: none; background: none; padding: 0; color: inherit; font: inherit; font-weight: var(--weight-medium); text-align: left; max-width: 100%; }
  .link:hover { text-decoration: underline; }
  .sub { font-size: var(--text-md); color: var(--text-2); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-variant-numeric: tabular-nums; }
  .liked { width: 40px; height: 40px; flex: none; display: grid; place-items: center; border-radius: var(--radius-sm); background: var(--fill); color: var(--text-2); }
  .keep { display: inline-flex; }
  .quiet { margin: var(--space-2) 0 0; color: var(--text-2); font-size: var(--text-md); }
</style>
