<!-- @component Choose whether to sign out this session or every session on one server. -->
<script lang="ts">
  import { serverRegistry } from '$lib/client';
  import { m } from '$lib/i18n/messages';
  import { FormDialog, ChoiceGroup } from '$lib/ui';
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
    <ChoiceGroup
      label={m('chat.server_gutter.sign_out')}
      options={[
        { value: 'this', label: m('chat.server_gutter.sign_out_this_device') },
        { value: 'all', label: m('chat.server_gutter.sign_out_all_devices') }
      ]}
      value={signOutAll ? 'all' : 'this'}
      disabled={loading}
      onchange={(value) => (allSessions = value === 'all')}
    />
  {/if}
  <p class="text-muted">
    {m(
      signOutAll
        ? 'chat.server_gutter.sign_out_all_prompt'
        : 'chat.server_gutter.sign_out_this_prompt'
    )}
    {#if signOutAll && serverRegistry.tryGetStore(serverId)?.serverInfo.supportsApiKeys}
      {m('settings.account.keys.sign_out')}
    {/if}
  </p>
</FormDialog>
