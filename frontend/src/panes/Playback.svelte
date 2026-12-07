<!-- Settings → Playback: how songs play, and how the lyrics are shown in Now Playing. -->
<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Switch } from '@goobkit/ui'
  import { settings, setSetting } from '../lib/settings.svelte.js'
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
