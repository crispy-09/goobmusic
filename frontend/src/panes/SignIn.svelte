<!-- Signing in to the music server: shown in place of the library until there is a login. -->
<script>
  import { TextField, Button, Notice } from '@goobkit/ui'
  import { Music } from '../../bindings/goobmusic/index.js'
  import Disc3 from '@lucide/svelte/icons/disc-3'
  import { music } from '../lib/music.svelte.js'
  import { errorText, insecureText } from '../lib/util.js'

  let server = $state(music.account.server || '')
  let user = $state(music.account.user || '')
  let password = $state('')
  let busy = $state(false)
  let error = $state('')
  const insecure = $derived(/^http:\/\//i.test(server.trim()))

  async function submit(e) {
    e.preventDefault()
    if (busy) return
    error = ''
    busy = true
    try {
      await Music.SignIn(server.trim(), user.trim(), password)
      password = ''
    } catch (err) {
      error = errorText(err, "Couldn't reach the server. Check the address and try again.")
    } finally {
      busy = false
    }
  }
</script>

<div class="page gk-scroll">
  <form class="card" onsubmit={submit}>
    <div class="icon"><Disc3 size={28} strokeWidth={1.75} aria-hidden="true" /></div>
    <h1>Sign in to your music server</h1>
    <p class="lead">GoobMusic plays your Navidrome or Subsonic library.</p>
    <TextField label="Server" placeholder="https://music.example.com" bind:value={server} inputmode="url" disabled={busy} />
    {#if insecure}<Notice tone="warning">{insecureText}</Notice>{/if}
    <TextField label="User" bind:value={user} disabled={busy} />
    <TextField label="Password" type="password" bind:value={password} disabled={busy} />
    {#if error}<Notice tone="error">{error}</Notice>{/if}
    <div class="actions">
      <Button type="submit" variant="primary" disabled={busy || !server.trim() || !user.trim() || !password}>
        {busy ? 'Signing in…' : 'Sign in'}
      </Button>
    </div>
    <p class="note">Your password isn't stored: GoobMusic keeps a login token in the system keychain.</p>
  </form>
</div>

<style>
  .page { height: 100%; display: flex; padding: calc(var(--gk-titlebar) + var(--space-6)) var(--space-7) var(--space-7); }
  .card { margin: auto; width: 100%; max-width: 360px; display: flex; flex-direction: column; gap: var(--space-5); }
  .icon {
    width: 52px; height: 52px; border-radius: 14px; display: grid; place-items: center; align-self: center;
    background: var(--accent); color: var(--on-accent); margin-bottom: var(--space-2);
  }
  h1 { margin: 0; font-size: var(--text-xl); font-weight: var(--weight-semibold); text-align: center; }
  .lead { margin: calc(-1 * var(--space-3)) 0 var(--space-3); color: var(--text-2); text-align: center; font-size: var(--text-md); }
  .actions { display: flex; justify-content: flex-end; }
  .note { margin: 0; font-size: var(--text-sm); color: var(--text-2); line-height: var(--leading-tight); }
</style>
