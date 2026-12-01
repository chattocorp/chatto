<!--
@component

The custom status as a profile information row: its emoji in the icon column
and its text beside it. The row hides itself when the status expires.
-->
<script lang="ts">
  import type { CustomUserStatus } from '@chatto/client/api/userSummary';
  import { formatCustomStatusText } from '$lib/customStatusTemplates';
  import Deadline from '$lib/lifecycle/Deadline.svelte';
  import { isCustomStatusActive } from '$lib/state/userProfiles.svelte';
  import ProfileInfoRow from './ProfileInfoRow.svelte';

  let { status }: { status?: CustomUserStatus | null } = $props();

  // Deadline bumps this at expiry so that the row re-evaluates the status.
  let expiryTick = $state(0);
  const active = $derived.by(() => {
    void expiryTick;
    return isCustomStatusActive(status) ? status : null;
  });
  const text = $derived(active?.text ? formatCustomStatusText(active.text) : '');
</script>

{#if active}
  {#if active.expiresAt}
    <Deadline at={active.expiresAt} onreached={() => (expiryTick += 1)} />
  {/if}
  <ProfileInfoRow data-testid="profile-custom-status">
    {#snippet leading()}{active.emoji}{/snippet}
    <bdi class="break-words">{text}</bdi>
  </ProfileInfoRow>
{/if}
