<script lang="ts">
  import { page } from '$app/state';
  import Layout from './+layout.svelte';
  import Editor from './layout/+page.svelte';
  import General from './+page.svelte';
  import Roles from './roles/+page.svelte';
  import Permissions from './permissions/+page.svelte';
</script>

<Layout>
  {#if page.route.id?.endsWith('/permissions')}
    <Permissions />
  {:else if page.route.id?.endsWith('/roles')}<Roles />
  {:else if page.route.id?.endsWith('/layout')}<Editor />
  {:else}
    <General />
  {/if}
</Layout>
