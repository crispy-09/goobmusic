<!-- Settings → Server: who is signed in where, and signing out. -->
<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Button, Notice, toast, tooltip } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import LogOut from '@lucide/svelte/icons/log-out'
  import LogIn from '@lucide/svelte/icons/log-in'
  import { music } from '../lib/music.svelte.js'
  import { nav } from '../lib/nav.svelte.js'
  import { errorText, insecureText } from '../lib/util.js'

  let busy = $state(false)

  async function signOut() {
    busy = true
    try {
      await Music.SignOut()
      toast('Signed out')
    } catch (e) {
      toast(errorText(e, "Couldn't sign out. Try again."), { tone: 'error' })
    } finally {
      busy = false
    }
  }
</script>

<SettingsPane title="Server">
  {#if music.account.signedIn}
    {#if music.account.insecure}
      <Notice tone="warning">{insecureText}</Notice>
    {/if}
    <SettingsGroup title="Account" footer="Signing out stops playback, empties the queue and removes the login from this computer.">
      <SettingsRow title="User"><span class="value" use:tooltip={music.account.user}>{music.account.user}</span></SettingsRow>
      <SettingsRow title="Server"><span class="value gk-selectable" use:tooltip={music.account.server}>{music.account.server}</span></SettingsRow>
      <SettingsRow title="Sign out of this server">
        <Button size="sm" icon={LogOut} disabled={busy} onclick={signOut}>Sign out</Button>
      </SettingsRow>
    </SettingsGroup>
  {:else}
    <SettingsGroup title="Account" footer="GoobMusic plays your Navidrome or Subsonic library.">
      <SettingsRow title="Not signed in">
        <Button size="sm" variant="primary" icon={LogIn} onclick={() => (nav.overlay = null)}>Sign in…</Button>
      </SettingsRow>
    </SettingsGroup>
  {/if}
</SettingsPane>

<style>
  .value {
    display: block; max-width: 300px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    color: var(--text-2); font-size: var(--text-md);
  }
</style>
