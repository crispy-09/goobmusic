<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Switch, toast } from '@goobkit/ui'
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
  <SettingsGroup
    title={mac ? 'Menu bar' : 'Tray'}
    footer="Without the icon, closing the window quits the app."
  >
    <SettingsRow title={mac ? 'Show in the menu bar' : 'Show in the tray'}>
      <Switch checked={settings.tray} onchange={(on) => setSetting('tray', on)} />
    </SettingsRow>
    {#if mac}
      <SettingsRow title="Show in the Dock">
        <Switch checked={settings.dock} disabled={!settings.tray} onchange={(on) => setSetting('dock', on)} />
      </SettingsRow>
    {/if}
  </SettingsGroup>

  <SettingsGroup title="Playlists">
    <SettingsRow title="Show playlists shared by others" description="Playlists other users of the server made public.">
      <Switch checked={settings.sharedPlaylists} onchange={(on) => setSetting('sharedPlaylists', on)} />
    </SettingsRow>
  </SettingsGroup>

  <SettingsGroup title="Startup">
    <SettingsRow title="Open at login">
      <Switch bind:checked={atLogin} onchange={setAtLogin} />
    </SettingsRow>
  </SettingsGroup>
</SettingsPane>
