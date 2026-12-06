<!--
  The library views' "Downloaded" filter: All or only what is downloaded. While the server can't be reached it
  shows Downloaded and can't be changed. Not shown while downloads are off, or when nothing is downloaded and the
  server answers.
-->
<script>
  import { Segmented, tooltip } from '@goobkit/ui'
  import { libraryState } from '../lib/library.svelte.js'
  import { dl, downloadsOn, offlineNow } from '../lib/downloads.svelte.js'

  const shown = $derived(downloadsOn() && (offlineNow() || dl.status.songs > 0 || libraryState.downloaded))
  const value = $derived(offlineNow() || libraryState.downloaded ? 'downloaded' : 'all')
</script>

{#if shown}
  <span class="filter" use:tooltip={offlineNow() ? "The server can't be reached: only downloaded music is shown" : ''}>
    <Segmented
      label="Show"
      options={[{ value: 'all', label: 'All' }, { value: 'downloaded', label: 'Downloaded' }]}
      value={value}
      disabled={offlineNow()}
      onchange={(v) => (libraryState.downloaded = v === 'downloaded')}
    />
  </span>
{/if}

<style>
  .filter { display: inline-flex; }
</style>
