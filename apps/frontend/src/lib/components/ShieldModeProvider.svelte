<!-- @component Owns the privileged mode dialog and deadline for one server session. -->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { provideShieldMode } from '$lib/state/server/shieldMode';
  import { m } from '$lib/i18n/messages';
  import Deadline from '$lib/lifecycle/Deadline.svelte';
  import { FormDialog } from '$lib/ui';
  import PrivilegedAssignments from './PrivilegedAssignments.svelte';
  import type { RoleAssignment } from '@chatto/client/api/roleAssignment';
  import { toastError } from '$lib/utils/errorMessage';
  import { canActivatePrivilegedMode, MAX_PRIVILEGED_ASSIGNMENTS } from '@chatto/client/api/viewer';
  import { privilegedModeIcon } from './privilegedModeIcon';

  let { children }: { children: Snippet } = $props();
  const scope = useServerScope();
  const activeStore = scope.store;
  let privilegedModeDialogVisible = $state(false);
  let privilegedModeLoading = $state(false);
  const privilegedMode = $derived(activeStore.projection.viewer?.privilegedMode);
  let selected = $state.raw<RoleAssignment[]>([]);
  const availableRoles = $derived(privilegedMode?.roleSelection?.availableRoles ?? []);
  const hasScoped = $derived(!!privilegedMode?.roleSelection?.hasProtectedScopedAssignments);
  const full = $derived(hasScoped && selected.length >= MAX_PRIVILEGED_ASSIGNMENTS);
  const canSubmit = $derived(
    canActivatePrivilegedMode(privilegedMode) &&
      !privilegedMode?.active &&
      (!privilegedMode?.roleSelection || selected.length > 0) &&
      selected.every((a) => (a.scope ? hasScoped : availableRoles.includes(a.roleName)))
  );
  let afterActivation: (() => void) | undefined;

  function roleDisplayName(role: string) {
    return activeStore.mentionRoles.roles.find(({ name }) => name === role)?.displayName;
  }

  function openShieldDialog(onActivated?: () => void) {
    if (
      privilegedModeLoading ||
      privilegedMode?.active ||
      !canActivatePrivilegedMode(privilegedMode)
    )
      return;
    afterActivation = onActivated;
    selected =
      !hasScoped && availableRoles.length === 1
        ? availableRoles.map((roleName) => ({ roleName }))
        : [];
    if (availableRoles.length || hasScoped) void activeStore.mentionRoles.load();
    privilegedModeDialogVisible = true;
  }

  const privilegedModeDeadline = $derived(
    privilegedMode?.active ? (privilegedMode.expiresAt?.toDate().getTime() ?? null) : null
  );

  async function setPrivilegedMode(active: boolean): Promise<void> {
    if (privilegedModeLoading) return;
    privilegedModeLoading = true;
    try {
      if (active) {
        if (!canSubmit) return;
        await activeStore.setPrivilegedMode(
          true,
          privilegedMode?.roleSelection ? selected : undefined
        );
      } else {
        await activeStore.setPrivilegedMode(false);
      }
      if (active && privilegedModeDialogVisible && scope.isCurrent()) afterActivation?.();
      afterActivation = undefined;
      privilegedModeDialogVisible = false;
    } catch (error) {
      toastError(error, m('common.error.generic'));
    } finally {
      privilegedModeLoading = false;
    }
  }
  provideShieldMode({
    get loading() {
      return privilegedModeLoading;
    },
    open: openShieldDialog,
    deactivate: () => setPrivilegedMode(false)
  });
</script>

{@render children()}

{#if privilegedModeDeadline !== null}
  <Deadline at={privilegedModeDeadline} onreached={() => void activeStore.expirePrivilegedMode()} />
{/if}

<FormDialog
  bind:visible={privilegedModeDialogVisible}
  title={m('chat.privileged_mode.enable')}
  size="sm"
  submitTone="warning"
  disabled={!canSubmit}
  submitLabel={m('chat.privileged_mode.enable')}
  submitIcon={`iconify ${privilegedModeIcon(true)}`}
  loading={privilegedModeLoading}
  onsubmit={() => void setPrivilegedMode(true)}
  oncloserequest={() => (afterActivation = undefined)}
  onclose={() => {
    privilegedModeDialogVisible = false;
    selected = [];
  }}
>
  {#if availableRoles.length || hasScoped || selected.length}
    <fieldset class="flex flex-col gap-2">
      <legend class="mb-3 text-muted">{m('chat.privileged_mode.select_roles')}</legend>
      {#if privilegedModeDialogVisible}
        <PrivilegedAssignments
          bind:selected
          {availableRoles}
          {hasScoped}
          {roleDisplayName}
          disabled={privilegedModeLoading}
          {full}
        />
      {/if}
    </fieldset>
  {:else}
    {m('chat.privileged_mode.confirmation')}
  {/if}
</FormDialog>
