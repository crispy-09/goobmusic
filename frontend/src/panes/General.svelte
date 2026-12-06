<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Switch, Segmented, Picker, toast } from '@goobkit/ui'
  import { System } from '@wailsio/runtime'
  import { settings, setSetting, launchAtLogin } from '../lib/settings.svelte.js'

  const mac = System.IsMac()
  const artworkHelp = {
    headers: 'Album pages and Now Playing take a soft colour from the artwork.',
    app: 'The accent colour also follows the song that is playing.',
    off: 'No colours from artwork.',
  }
  let atLogin = $state(false)
  launchAtLogin.get().then((v) => (atLogin = v)).catch(() => {})

  async function setAtLogin(on) {
    try {
      await launchAtLogin.set(on)
    } catch {
      atLogin = !on
      toast("Couldn't change this setting", { tone: 'error' })
    }
  }
</script>

<SettingsPane title="General">
  <SettingsGroup title="Appearance">
    <SettingsRow title="Theme">
      <Segmented
        value={settings.theme}
        onchange={(v) => setSetting('theme', v)}
        options={[{ value: 'system', label: 'System' }, { value: 'light', label: 'Light' }, { value: 'dark', label: 'Dark' }]}
      />
    </SettingsRow>
    <SettingsRow title="Artwork colours" description={artworkHelp[settings.artworkColors] ?? ''}>
      <Picker
        value={settings.artworkColors}
        onchange={(v) => setSetting('artworkColors', v)}
        options={[
          { value: 'headers', label: 'Headers and Now Playing' },
          { value: 'app', label: 'Whole app' },
          { value: 'off', label: 'Off' },
        ]}
      />
    </SettingsRow>
  </SettingsGroup>

  <SettingsGroup
    title={mac ? 'Menu bar' : 'Tray'}
    footer="Without the icon, closing the window quits the app."
  >
    <SettingsRow title={mac ? 'Show in the menu bar' : 'Show in the tray'}>
      <Switch checked={settings.tray} onchange={(on) => setSetting('tray', on)} />
    </SettingsRow>
  </SettingsGroup>

  <SettingsGroup title="Startup">
    <SettingsRow title="Open at login">
      <Switch bind:checked={atLogin} onchange={setAtLogin} />
    </SettingsRow>
  </SettingsGroup>
</SettingsPane>
