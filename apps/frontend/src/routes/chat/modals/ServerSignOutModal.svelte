<!-- @component Choose whether to sign out this session or every session on one server. -->
<script lang="ts">
  import { serverRegistry } from '$lib/client';
  import { m } from '$lib/i18n/messages';
  import { FormDialog, ChoiceRow } from '$lib/ui';
  import { isSigningOut, signOutOfServer } from '$lib/auth/serverSignOut.svelte';

  let { serverId, onclose }: { serverId: string; onclose: () => void } = $props();
  let allSessions = $state(false);
  const supportsAll = $derived(
    serverRegistry.tryGetStore(serverId)?.serverInfo.supportsAllSessionsSignOut ?? false
  );
  const loading = $derived(isSigningOut(serverId));
  // A capability that disappears while the dialog is open cannot authorize
  // the global option. Ordinary sign-out keeps its existing wire request.
  const signOutAll = $derived(supportsAll && allSessions);
</script>

<FormDialog
  visible
  title={m('chat.server_gutter.sign_out')}
  submitLabel={m('chat.server_gutter.sign_out')}
  submitIcon="iconify icon-[uil--sign-out-alt] rtl:-scale-x-100"
  size="sm"
  {loading}
  onsubmit={() => void signOutOfServer(serverId, signOutAll ? { allSessions: true } : undefined)}
  {onclose}
>
  {#if supportsAll}
    <div class="grid gap-2" role="radiogroup" aria-label={m('chat.server_gutter.sign_out')}>
      <ChoiceRow
        label={m('chat.server_gutter.sign_out_this_device')}
        selected={!signOutAll}
        disabled={loading}
        onclick={() => (allSessions = false)}
      />
      <ChoiceRow
        label={m('chat.server_gutter.sign_out_all_devices')}
        selected={signOutAll}
        disabled={loading}
        onclick={() => (allSessions = true)}
      />
    </div>
  {/if}
  <p class="text-muted">
    {m(
      signOutAll
        ? 'chat.server_gutter.sign_out_all_prompt'
        : 'chat.server_gutter.sign_out_this_prompt'
    )}
    {#if signOutAll && serverRegistry.tryGetStore(serverId)?.serverInfo.supportsPersonalApiKeys}
      {m('settings.account.keys.sign_out')}
    {/if}
  </p>
</FormDialog>
