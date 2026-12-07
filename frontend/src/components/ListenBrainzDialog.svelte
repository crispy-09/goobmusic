<!--
  Connect ListenBrainz: the user token (handed to Go once, never read back) and, for a self-hosted
  ListenBrainz-compatible server, its address. Go checks the token before keeping it.
-->
<script>
  import { Dialog, Button, TextField } from '@goobkit/ui'
  import { Scrobbling } from '../../bindings/goobmusic/index.js'
  import { errorText } from '../lib/util.js'

  let { open = $bindable(false), onconnected = undefined } = $props()

  let token = $state('')
  let server = $state('')
  let error = $state('')
  let busy = $state(false)

  // Fresh each time it opens; the token is gone once it closes.
  $effect(() => {
    if (open) return
    token = ''
    server = ''
    error = ''
    busy = false
  })

  async function connect(e) {
    e?.preventDefault()
    if (!token.trim() || busy) return
    busy = true
    error = ''
    try {
      const user = await Scrobbling.ConnectListenBrainz(server.trim(), token.trim())
      open = false
      onconnected?.(user)
    } catch (err) {
      error = errorText(err, "Couldn't connect. Try again.")
    } finally {
      busy = false
    }
  }
</script>

<Dialog bind:open title="Connect ListenBrainz" width={420} dismissable={!token && !server}>
  <form onsubmit={connect}>
    <TextField label="User token" type="password" bind:value={token} error={error} disabled={busy} />
    <p class="hint">On listenbrainz.org, under Settings.</p>
    <TextField label="Server" bind:value={server} placeholder="https://api.listenbrainz.org" disabled={busy} />
  </form>
  {#snippet actions()}
    <Button onclick={() => (open = false)}>Cancel</Button>
    <Button variant="primary" disabled={!token.trim() || busy} onclick={connect}>Connect</Button>
  {/snippet}
</Dialog>

<style>
  form { display: flex; flex-direction: column; gap: var(--space-4); }
  .hint { margin: calc(-1 * var(--space-2)) 0 var(--space-2); font-size: var(--text-sm); color: var(--text-2); }
</style>
