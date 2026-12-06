<!--
  Appearance: the suite theme shared by every Goob app (GoobKit's AppearancePane: light or dark, where the colour
  comes from), then GoobMusic's own artwork colours, which stay in this app.
-->
<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Picker, AppearancePane } from '@goobkit/ui'
  import { settings, setSetting } from '../lib/settings.svelte.js'

  const artworkHelp = {
    headers: 'Album pages and Now Playing take a soft colour from the artwork.',
    app: 'GoobMusic’s colour also follows the song that is playing. Other Goob apps keep the colour above.',
    off: 'No colours from artwork.',
  }
</script>

<SettingsPane title="Appearance">
  <AppearancePane embedded />
  <SettingsGroup title="Artwork" footer={artworkHelp[settings.artworkColors] ?? ''}>
    <SettingsRow title="Colours from artwork">
      <Picker
        value={settings.artworkColors}
        onchange={(v) => setSetting('artworkColors', v)}
        options={[
          { value: 'headers', label: 'Headers and Now Playing' },
          { value: 'app', label: 'Whole app follows the song' },
          { value: 'off', label: 'Off' },
        ]}
      />
    </SettingsRow>
  </SettingsGroup>
</SettingsPane>
