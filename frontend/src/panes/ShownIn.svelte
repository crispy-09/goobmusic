<!-- Settings → Shown in: whether GoobBar and GoobLink may show what's playing, the hand-over buttons for GoobLink's
     phone, and which of them are connected; on
     Linux and macOS also whether the system sees the player (the "mpris" setting: MPRIS on Linux, Now Playing on
     macOS). -->
<script>
  import { SettingsPane, SettingsGroup, SettingsRow, Switch, Notice } from '@goobkit/ui'
  import Cast from '@lucide/svelte/icons/cast'
  import { System } from '@wailsio/runtime'
  import { settings, setSetting } from '../lib/settings.svelte.js'
  import { music } from '../lib/music.svelte.js'

  const consumers = $derived(music.source.consumers ?? [])
  const linux = System.IsLinux()
  const mac = System.IsMac() || /Macintosh/.test(navigator.userAgent)
</script>

<SettingsPane title="Shown in">
  <SettingsGroup footer="They can show the song and its lyrics, and play, pause or skip.">
    <SettingsRow title="Show what's playing in GoobBar and GoobLink">
      <Switch checked={settings.shareNowPlaying} onchange={(on) => setSetting('shareNowPlaying', on)} />
    </SettingsRow>
  </SettingsGroup>

  {#if settings.shareNowPlaying}
    <SettingsGroup title="Phone" footer="While GoobLink is linked to your phone, buttons beside Settings and in the menu bar menu move the music to the phone, or bring what the phone plays here.">
      <SettingsRow title="Buttons to move music to and from the phone">
        <Switch checked={settings.phoneButtons} onchange={(on) => setSetting('phoneButtons', on)} />
      </SettingsRow>
    </SettingsGroup>
    {#if music.source.problem}
      <Notice tone="warning">{music.source.problem}</Notice>
    {:else}
      <SettingsGroup title="Connected now">
        {#if consumers.length}
          {#each consumers as c (c.id)}
            <div class="app"><Cast size={16} strokeWidth={2} aria-hidden="true" /><span>{c.name || 'A Goob app'}</span></div>
          {/each}
        {:else}
          <p class="none">Nothing is connected right now.</p>
        {/if}
      </SettingsGroup>
    {/if}
  {/if}

  {#if linux}
    <SettingsGroup title="Desktop" footer="Media keys, the desktop's panels and tools such as playerctl can show the song and play, pause or skip.">
      <SettingsRow title="Show what's playing to the desktop">
        <Switch checked={settings.mpris} onchange={(on) => setSetting('mpris', on)} />
      </SettingsRow>
    </SettingsGroup>
  {:else if mac}
    <SettingsGroup title="System" footer="Media keys, headphones and the lock screen can also play, pause or skip.">
      <SettingsRow title="Show what's playing in Control Center">
        <Switch checked={settings.mpris} onchange={(on) => setSetting('mpris', on)} />
      </SettingsRow>
    </SettingsGroup>
  {/if}
</SettingsPane>

<style>
  .app { display: flex; align-items: center; gap: var(--space-4); min-height: var(--row-height); padding: var(--space-3) var(--space-5); }
  .app :global(svg) { color: var(--text-2); flex: none; }
  .app span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .none { margin: 0; padding: var(--space-4) var(--space-5); color: var(--text-2); font-size: var(--text-md); }
</style>
