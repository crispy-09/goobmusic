<!-- Settings → Playback: how songs play, and how the lyrics are shown in Now Playing. -->
<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Switch, Button, toast } from '@goobkit/ui'
  import { Scrobbling } from '../../bindings/goobmusic/index.js'
  import { settings, setSetting } from '../lib/settings.svelte.js'
  import { scrobble, watchScrobble } from '../lib/scrobble.svelte.js'
  import { errorText, plural } from '../lib/util.js'
  import ListenBrainzDialog from '../components/ListenBrainzDialog.svelte'
  import LastfmDialog from '../components/LastfmDialog.svelte'

  watchScrobble()

  // the two services: their switch (a setting), their state from Go, and the dialog that connects them
  const services = [
    { id: 'listenbrainz', state: 'listenBrainz', name: 'ListenBrainz', setting: 'scrobbleListenBrainz' },
    { id: 'lastfm', state: 'lastfm', name: 'Last.fm', setting: 'scrobbleLastfm' },
  ]
  let open = $state({ listenbrainz: false, lastfm: false }) // the connect dialogs

  function line(st, name) {
    if (!st.connected) return 'Not connected'
    if (st.reconnect) return `${name} no longer accepts the login. Connect again.`
    const waiting = st.on && st.waiting > 0 ? ` · ${plural(st.waiting, 'listen')} waiting to be sent` : ''
    return `Connected as ${st.user}${waiting}`
  }

  function connected(svc, user) {
    if (!settings[svc.setting]) setSetting(svc.setting, true)
    toast(`Connected to ${svc.name} as ${user}`)
  }

  async function disconnect(svc) {
    try {
      await Scrobbling.Disconnect(svc.id)
    } catch (e) {
      toast(errorText(e, "Couldn't disconnect. Try again."), { tone: 'error' })
    }
  }
</script>

<SettingsPane title="Playback">
  <SettingsGroup>
    <SettingsRow title="Gapless playback">
      <Switch checked={settings.gapless} onchange={(on) => setSetting('gapless', on)} />
    </SettingsRow>
    <SettingsRow title="Report plays to the server" description="Lets the server count what you listen to.">
      <Switch checked={settings.scrobble} onchange={(on) => setSetting('scrobble', on)} />
    </SettingsRow>
    <SettingsRow title="Remember the queue" description="Brings the queue back, paused, at the next start.">
      <Switch checked={settings.rememberQueue} onchange={(on) => setSetting('rememberQueue', on)} />
    </SettingsRow>
    <SettingsRow title="Send sound levels to visualisers" description="Lets a visualiser, such as GoobBar's, move with the music. While one is showing, working out the levels takes a few percent of one processor core.">
      <Switch checked={settings.shareLevels !== false} onchange={(on) => setSetting('shareLevels', on)} />
    </SettingsRow>
  </SettingsGroup>
  <SettingsGroup title="Scrobbling" footer="If your music server also sends plays to the same service, each play counts twice: use one or the other.">
    {#each services as svc (svc.id)}
      {@const st = scrobble[svc.state]}
      <SettingsRow title={svc.name} description={line(st, svc.name)}>
        {#if st.connected && !st.reconnect}
          <Button size="sm" onclick={() => disconnect(svc)}>Disconnect</Button>
        {:else}
          <Button size="sm" onclick={() => (open[svc.id] = true)}>{st.reconnect ? 'Reconnect…' : 'Connect…'}</Button>
        {/if}
        <Switch checked={settings[svc.setting]} disabled={!st.connected} onchange={(on) => setSetting(svc.setting, on)} />
      </SettingsRow>
    {/each}
  </SettingsGroup>
  <SettingsGroup title="Lyrics">
    <SettingsRow title="Show lyrics">
      <Switch checked={settings.lyrics} onchange={(on) => setSetting('lyrics', on)} />
    </SettingsRow>
    <SettingsRow title="Follow the current line">
      <Switch checked={settings.lyricsFollow} disabled={!settings.lyrics} onchange={(on) => setSetting('lyricsFollow', on)} />
    </SettingsRow>
    <SettingsRow title="Light up words" description="When the lyrics have word timings.">
      <Switch checked={settings.lyricsWords} disabled={!settings.lyrics} onchange={(on) => setSetting('lyricsWords', on)} />
    </SettingsRow>
  </SettingsGroup>
</SettingsPane>

<ListenBrainzDialog bind:open={open.listenbrainz} onconnected={(user) => connected(services[0], user)} />
<LastfmDialog bind:open={open.lastfm} onconnected={(user) => connected(services[1], user)} />
