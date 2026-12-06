<!-- Settings → Playback. -->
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
  </SettingsGroup>
</SettingsPane>
