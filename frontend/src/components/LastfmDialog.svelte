<!--
  Connect Last.fm with the user's own API account: the key and shared secret (handed to Go once, never read back),
  then approval on Last.fm's page in the browser (Go opens it), then Finish.
-->
<script>
  import { Dialog, Button, TextField } from '@goobkit/ui'
  import { Scrobbling } from '../../bindings/goobmusic/index.js'
  import { errorText } from '../lib/util.js'

  let { open = $bindable(false), onconnected = undefined } = $props()

  let key = $state('')
  let secret = $state('')
  let waiting = $state(false) // the approval page is open in the browser
  let error = $state('')
  let busy = $state(false)

  $effect(() => {
    if (open) return
    if (waiting) Scrobbling.CancelLastfm().catch(() => {})
    key = ''
    secret = ''
    waiting = false
    error = ''
    busy = false
  })

  async function start(e) {
    e?.preventDefault()
    if (!key.trim() || !secret.trim() || busy) return
    busy = true
    error = ''
    try {
      await Scrobbling.StartLastfm(key.trim(), secret.trim())
      secret = ''
      waiting = true
    } catch (err) {
      error = errorText(err, "Couldn't reach Last.fm. Try again.")
    } finally {
      busy = false
    }
  }

  async function finish() {
    if (busy) return
    busy = true
    error = ''
    try {
      const user = await Scrobbling.FinishLastfm()
      waiting = false
      open = false
      onconnected?.(user)
    } catch (err) {
      error = errorText(err, "Couldn't reach Last.fm. Try again.")
    } finally {
      busy = false
    }
  }
</script>

<Dialog bind:open title="Connect Last.fm" width={420} dismissable={!key && !secret && !waiting}>
  {#if waiting}
    <p>Approve GoobMusic on the Last.fm page in your browser, then press Finish.</p>
    {#if error}<p class="error">{error}</p>{/if}
  {:else}
    <form onsubmit={start}>
      <p class="hint gk-selectable">Last.fm needs your own API account: create one at last.fm/api/account/create.</p>
      <TextField label="API key" bind:value={key} disabled={busy} />
      <TextField label="Shared secret" type="password" bind:value={secret} error={error} disabled={busy} />
    </form>
  {/if}
  {#snippet actions()}
    <Button onclick={() => (open = false)}>Cancel</Button>
    {#if waiting}
      <Button variant="primary" disabled={busy} onclick={finish}>Finish</Button>
    {:else}
      <Button variant="primary" disabled={!key.trim() || !secret.trim() || busy} onclick={start}>Continue in browser</Button>
    {/if}
  {/snippet}
</Dialog>

<style>
  form { display: flex; flex-direction: column; gap: var(--space-4); }
  p { margin: 0; }
  .hint { font-size: var(--text-sm); color: var(--text-2); }
  .error { font-size: var(--text-sm); color: var(--danger-text); }
</style>
