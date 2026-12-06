<!-- Settings → Playback: how songs play, and how the lyrics are shown in Now Playing. -->
<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Switch } from '@goobkit/ui'
  import { settings, setSetting } from '../lib/settings.svelte.js'
</script>

<SettingsPane title="Playback">
  <SettingsGroup>
    <SettingsRow title="Gapless playback" description="Starts the next song right away, with no pause between songs.">
      <Switch checked={settings.gapless} onchange={(on) => setSetting('gapless', on)} />
    </SettingsRow>
    <SettingsRow title="Report plays to the server" description="Lets the server count what you listen to, and pass it on if set up to.">
      <Switch checked={settings.scrobble} onchange={(on) => setSetting('scrobble', on)} />
    </SettingsRow>
    <SettingsRow title="Remember the queue" description="Keeps the queue, the song and where you were in it when the app quits, and brings it back paused at the next start. The list of titles is kept with your settings on this computer.">
      <Switch checked={settings.rememberQueue} onchange={(on) => setSetting('rememberQueue', on)} />
    </SettingsRow>
    <SettingsRow title="Send sound levels to visualisers" description="Lets a visualiser, such as GoobBar's, move with the music. While one is showing, working out the levels takes a few percent of one processor core.">
      <Switch checked={settings.shareLevels !== false} onchange={(on) => setSetting('shareLevels', on)} />
    </SettingsRow>
  </SettingsGroup>
  <SettingsGroup title="Lyrics">
    <SettingsRow title="Show lyrics" description="Shows the song's lyrics beside the artwork in Now Playing.">
      <Switch checked={settings.lyrics} onchange={(on) => setSetting('lyrics', on)} />
    </SettingsRow>
    <SettingsRow title="Follow the current line" description="Scrolls the lyrics so the line being sung stays in view.">
      <Switch checked={settings.lyricsFollow} disabled={!settings.lyrics} onchange={(on) => setSetting('lyricsFollow', on)} />
    </SettingsRow>
    <SettingsRow title="Light up words" description="Fills in each word as it is sung, when the lyrics have word timings.">
      <Switch checked={settings.lyricsWords} disabled={!settings.lyrics} onchange={(on) => setSetting('lyricsWords', on)} />
    </SettingsRow>
  </SettingsGroup>
</SettingsPane>
