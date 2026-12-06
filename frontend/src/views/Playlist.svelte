<!-- A playlist page (see components/Collection.svelte). -->
<script>
  import Collection from '../components/Collection.svelte'
  let { route } = $props()
</script>

<Collection kind="playlist" {route} />
