<!--
@component

A profile's assigned roles as one information row: a tag icon and the role
names in role-catalogue order, separated by commas and wrapping as text. Names
come from the shared catalogue; a role missing from it shows its stored name.
The row renders nothing for a user without roles.
-->
<script lang="ts">
  import { untrack } from 'svelte';
  import { InfoRow } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  import { useProfileDetails } from './profileDetailsQuery.svelte';

  let {
    userId,
    class: className
  }: {
    userId: string;
    class?: string;
  } = $props();

  const serverScope = useServerScope();
  const details = useProfileDetails(() => userId);

  const hasRoles = $derived((details.data?.roles.length ?? 0) > 0);
  // Role labels come from the shared catalogue. Request it whenever there are
  // roles to label, also for cached details; load() loads it once and coalesces.
  // untrack: the call reads and writes the catalogue's own status, which must not
  // re-run this effect; it depends only on whether there are roles.
  $effect(() => {
    if (hasRoles) untrack(() => void serverScope.store.mentionRoles.load());
  });

  const roles = $derived.by(() => {
    const assigned = details.data?.roles ?? [];
    if (!assigned.length) return [];
    const catalogue = serverScope.store.mentionRoles.roles;
    const position = new Map(catalogue.map((role, index) => [role.name, index]));
    const label = new Map(catalogue.map((role) => [role.name, role.displayName || role.name]));
    return [...assigned]
      .sort((a, b) => (position.get(a) ?? Infinity) - (position.get(b) ?? Infinity))
      .map((name) => ({ name, label: label.get(name) ?? name }));
  });
</script>

{#if roles.length}
  <InfoRow icon="icon-[uil--tag-alt]" class={className}>
    <!-- One text run that wraps; CSS adds the commas, so each item holds only its name. -->
    <ul class="inline" aria-label={m('chat.profile.roles')} data-testid="profile-roles">
      {#each roles as role (role.name)}
        <li class="inline not-last:after:content-[',_']"><bdi>{role.label}</bdi></li>
      {/each}
    </ul>
  </InfoRow>
{/if}
