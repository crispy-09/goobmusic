<!-- Settings → Downloads: the feature's switch, where downloads are kept, their quality, the size limit (with how
much is used), whether new downloads follow the server, and checking or removing them. -->
<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Switch, Picker, Button, Dialog, ProgressBar, toast } from '@goobkit/ui'
  import { settings, setSetting } from '../lib/settings.svelte.js'
  import { dl, downloads, bytes } from '../lib/downloads.svelte.js'
  import { navigate } from '../lib/nav.svelte.js'
  import { plural } from '../lib/util.js'
  import { Music } from '../../bindings/goobmusic/index.js'

  let canTellMetered = $state(false)
  Music.CanTellMetered().then((v) => (canTellMetered = v)).catch(() => {})

  const formats = [
    { value: 'original', label: 'Original files' },
    { value: 'mp3', label: 'MP3' },
    { value: 'opus', label: 'Opus' },
    { value: 'aac', label: 'AAC' },
  ]
  const rates = [96, 128, 160, 192, 256, 320].map((r) => ({ value: r, label: `${r} kbps` }))
  const limits = [0, 1, 2, 5, 10, 20, 50, 100, 200, 500].map((g) => ({ value: g, label: g ? `${g} GB` : 'No limit' }))

  const st = $derived(dl.status)
  const on = $derived(settings.downloads !== false)
  const usage = $derived(
    [st.limit > 0 ? `${bytes(st.used)} of ${bytes(st.limit)}` : `${bytes(st.used)} used`, plural(st.songs, 'song'), st.free >= 0 ? `${bytes(st.free)} free on this disk` : '']
      .filter(Boolean)
      .join(' · '),
  )
  let confirming = $state(false)
  let checking = $state(false)

  let stopped = false
  async function check() {
    checking = true
    stopped = false
    const bad = await downloads.check()
    checking = false
    if (stopped) return toast(bad ? `Check stopped. ${plural(bad, 'file')} had changed and will be downloaded again.` : 'Check stopped.')
    toast(bad ? `${plural(bad, 'file')} had changed and will be downloaded again.` : 'Every downloaded file is intact.', { tone: bad ? 'info' : 'success' })
  }
</script>

<SettingsPane title="Downloads">
  <SettingsGroup>
    <SettingsRow title="Downloads" description="Keep albums, playlists, liked songs and single songs on this computer, so they play when the server can't be reached. Off keeps the files but doesn't use them.">
      <Switch checked={on} onchange={(v) => setSetting('downloads', v)} />
    </SettingsRow>
  </SettingsGroup>
  {#if on}
    <SettingsGroup title="Space">
      <div class="usage">
        {#if st.limit > 0}<ProgressBar value={st.used / st.limit} label={usage} />{:else}<span class="line">{usage}</span>{/if}
      </div>
      <SettingsRow title="Size limit" description="Downloads stop before they would take more. At least 1 GB is always left free on the disk.">
        <Picker options={limits} value={settings.downloadLimit ?? 0} onchange={(v) => setSetting('downloadLimit', v)} />
      </SettingsRow>
      <SettingsRow title="Folder" description={st.folder || 'A hidden folder in your home folder'}>
        <Button size="sm" disabled={st.moving} onclick={() => downloads.chooseFolder()}>{st.moving ? 'Moving…' : 'Choose…'}</Button>
      </SettingsRow>
    </SettingsGroup>
    <SettingsGroup title="Quality">
      <SettingsRow title="Format" description="Original files sound exactly as on the server. Another format asks the server for smaller copies; it applies to songs downloaded from now on.">
        <Picker options={formats} value={settings.downloadFormat ?? 'original'} onchange={(v) => setSetting('downloadFormat', v)} />
      </SettingsRow>
      {#if (settings.downloadFormat ?? 'original') !== 'original'}
        <SettingsRow title="Bitrate">
          <Picker options={rates} value={settings.downloadBitrate ?? 192} onchange={(v) => setSetting('downloadBitrate', v)} />
        </SettingsRow>
      {/if}
    </SettingsGroup>
    {#if canTellMetered}
      <SettingsGroup title="Network">
        <SettingsRow title="Wait for an unmetered network" description={st.metered ? 'Downloads are waiting: this network is metered.' : 'Downloads wait while this computer uses a metered network, such as a phone’s hotspot or Low Data Mode, and go on once it doesn’t.'}>
          <Switch checked={!!settings.downloadUnmetered} onchange={(v) => setSetting('downloadUnmetered', v)} />
        </SettingsRow>
      </SettingsGroup>
    {/if}
    <SettingsGroup title="Keeping up to date">
      <SettingsRow title="Keep new downloads in step" description="Albums, playlists and liked songs you download from now on also fetch songs added on the server and drop removed ones. Each has its own switch in its header.">
        <Switch checked={settings.downloadKeep !== false} onchange={(v) => setSetting('downloadKeep', v)} />
      </SettingsRow>
    </SettingsGroup>
    <div class="actions">
      <Button size="sm" onclick={() => navigate({ view: 'downloads' })}>Show downloads</Button>
      {#if checking}
        <Button size="sm" onclick={() => { stopped = true; downloads.stopCheck() }}>Stop checking</Button>
      {:else}
        <Button size="sm" disabled={!st.songs} onclick={check}>Check downloaded files</Button>
      {/if}
      <Button size="sm" variant="danger" disabled={!st.collections.length} onclick={() => (confirming = true)}>Remove all downloads…</Button>
    </div>
  {/if}
</SettingsPane>

<Dialog bind:open={confirming} title="Remove all downloads?">
  <p class="text">{plural(st.songs, 'song')} ({bytes(st.used)}) will be deleted from this computer. They stay on the server.</p>
  {#snippet actions()}
    <Button onclick={() => (confirming = false)}>Cancel</Button>
    <Button variant="danger" onclick={() => { downloads.removeAll(); confirming = false }}>Remove all</Button>
  {/snippet}
</Dialog>

<style>
  .usage { padding: var(--space-4) var(--space-5); }
  .actions { display: flex; gap: var(--space-3); flex-wrap: wrap; margin-top: var(--space-5); }
  .text { margin: 0; color: var(--text-2); }
  .line { font-size: var(--text-md); color: var(--text-2); font-variant-numeric: tabular-nums; }
</style>
