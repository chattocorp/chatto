<!--
@component

The custom status as a profile information row: its emoji in the icon column
and its text beside it. The row hides itself when the status expires.
-->
<script lang="ts">
  import ServerEmoji from '$lib/components/ServerEmoji.svelte';
  import { InfoRow } from '$lib/ui';
  import type { CustomUserStatus } from '@chatto/client/api/userSummary';
  import { formatCustomStatusText } from '$lib/customStatusTemplates';
  import Deadline from '$lib/lifecycle/Deadline.svelte';
  import { isCustomStatusActive } from '$lib/state/userProfiles.svelte';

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
  <InfoRow data-testid="profile-custom-status">
    {#snippet leading()}<ServerEmoji id={active.customEmojiId} fallback={active.emoji} />{/snippet}
    {#if text}
      <bdi class="break-words">{text}</bdi>
    {:else}
      <!-- The leading slot is hidden from assistive technology, so an emoji-only
        status repeats its emoji here. -->
      <span class="sr-only"><ServerEmoji id={active.customEmojiId} fallback={active.emoji} /></span>
    {/if}
  </InfoRow>
{/if}
