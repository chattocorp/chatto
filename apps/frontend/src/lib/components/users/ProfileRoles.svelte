<!--
@component

A profile's assigned roles as one information row: a tag icon and the role
names in role-catalogue order, separated by commas and wrapping as text. Names
come from the shared catalogue; a role missing from it shows its stored name.
The row renders nothing for a user without roles.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import ProfileInfoRow from './ProfileInfoRow.svelte';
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
  <ProfileInfoRow icon="icon-[uil--tag-alt]" class={className}>
    <!-- One text run that wraps; CSS adds the commas, so each item holds only its name. -->
    <ul class="inline" aria-label={m('chat.profile.roles')} data-testid="profile-roles">
      {#each roles as role (role.name)}
        <li class="inline not-last:after:content-[',_']"><bdi>{role.label}</bdi></li>
      {/each}
    </ul>
  </ProfileInfoRow>
{/if}
