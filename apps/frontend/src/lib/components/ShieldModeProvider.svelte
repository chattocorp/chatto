<!-- @component Owns the privileged mode dialog and deadline for one server session. -->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { provideShieldMode } from '$lib/state/server/shieldMode';
  import { m } from '$lib/i18n/messages';
  import Deadline from '$lib/lifecycle/Deadline.svelte';
  import { FormDialog, LoadingDots, Hint } from '$lib/ui';
  import { Checkbox } from '$lib/ui/form';
  import { toastError } from '$lib/utils/errorMessage';
  import { canActivatePrivilegedMode, MAX_PRIVILEGED_ASSIGNMENTS } from '@chatto/client/api/viewer';
  import { PrivilegedAssignmentSelection } from '@chatto/api-types/api/v1/viewer_pb';
  import type { LocalRoleAssignment } from '@chatto/api-types/api/v1/role_assignments_pb';
  import { privilegedModeIcon } from './privilegedModeIcon';

  const loadLocalAssignments = () => import('./LocalPrivilegedAssignments.svelte');

  let { children }: { children: Snippet } = $props();
  const scope = useServerScope();
  const activeStore = scope.store;
  let privilegedModeDialogVisible = $state(false);
  let privilegedModeLoading = $state(false);
  const privilegedMode = $derived(activeStore.projection.viewer?.privilegedMode);
  let selectedRoles = $state<string[]>([]);
  const availableRoles = $derived(privilegedMode?.roleSelection?.availableRoles ?? []);
  const selectedAvailableRoles = $derived(
    availableRoles.filter((role) => selectedRoles.includes(role))
  );

  const hasLocal = $derived(!!privilegedMode?.roleSelection?.hasProtectedLocalAssignments);
  let selectedLocal = $state.raw<LocalRoleAssignment[]>([]);
  const count = $derived(selectedAvailableRoles.length + selectedLocal.length);
  const full = $derived(hasLocal && count >= MAX_PRIVILEGED_ASSIGNMENTS);
  const canSubmit = $derived(
    canActivatePrivilegedMode(privilegedMode) &&
      !privilegedMode?.active &&
      (!privilegedMode?.roleSelection || count > 0) &&
      (!selectedLocal.length || hasLocal)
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
    selectedLocal = [];
    selectedRoles = !hasLocal && availableRoles.length === 1 ? [...availableRoles] : [];
    if (availableRoles.length || hasLocal) void activeStore.mentionRoles.load();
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
          hasLocal
            ? new PrivilegedAssignmentSelection({
                serverRoleNames: selectedAvailableRoles,
                localAssignments: selectedLocal
              })
            : privilegedMode?.roleSelection
              ? selectedAvailableRoles
              : undefined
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
    selectedLocal = [];
  }}
>
  {#if availableRoles.length || hasLocal || selectedLocal.length}
    <fieldset class="flex flex-col gap-2">
      <legend class="mb-3 text-muted">{m('chat.privileged_mode.select_roles')}</legend>
      {#each availableRoles as role (role)}
        {@const roleLabel = roleDisplayName(role)}
        <Checkbox
          id={`shield-role-${role}`}
          checked={selectedRoles.includes(role)}
          disabled={privilegedModeLoading || (full && !selectedRoles.includes(role))}
          onCheckedChange={(checked) => {
            selectedRoles = checked
              ? [...selectedRoles, role]
              : selectedRoles.filter((name) => name !== role);
          }}
        >
          {#if hasLocal && role === 'owner'}
            {m('chat.role_scope.server_owner')}
          {:else}
            {#if hasLocal}{m('chat.role_scope.server')} ·
            {/if}
            <bdi>{roleLabel || role}</bdi>
            {#if roleLabel && roleLabel !== role}
              <bdi class="ms-1 text-muted">{role}</bdi>
            {/if}
          {/if}
        </Checkbox>
      {/each}
      {#if (hasLocal || selectedLocal.length) && privilegedModeDialogVisible}
        {#await loadLocalAssignments()}
          <LoadingDots class="h-8 w-full" />
        {:then picker}
          <picker.default
            bind:selected={selectedLocal}
            {roleDisplayName}
            disabled={privilegedModeLoading}
            {full}
          />
        {:catch}
          <Hint tone="warning">{m('common.error.generic')}</Hint>
        {/await}
      {/if}
    </fieldset>
  {:else}
    {m('chat.privileged_mode.confirmation')}
  {/if}
</FormDialog>
