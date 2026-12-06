<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Switch, Segmented, toast } from '@goobkit/ui'
  import { System } from '@wailsio/runtime'
  import { settings, setSetting, launchAtLogin } from '../lib/settings.svelte.js'

  const mac = System.IsMac()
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
