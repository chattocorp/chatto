<!--
@component

Per-user permission matrix loader for human and bot accounts. Owns the
canonical ConnectRPC query and mutation dispatch for cell clicks; delegates
rendering to `SubjectPermissionsMatrix`.
-->
<script lang="ts">
  import { accountMembershipLabel } from '$lib/render/roomWording';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { onDestroy } from 'svelte';
  import { Button } from '$lib/ui/form';
  import { ConfirmDialog, Hint } from '$lib/ui';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { loadAccountMemberships } from './accountMemberships';
  import { createRoomCommandAPI } from '@chatto/client/api/rooms';
  import { createPermissionAPI } from '@chatto/client/api/permissions';
  import { toast } from '$lib/ui/toast';
  import { m } from '$lib/i18n/messages';
  import PrivateRoomHistoryField from '$lib/components/chat/PrivateRoomHistoryField.svelte';
  import {
    setUserPermission,
    type UserMutationScope,
    type UserPermissionState
  } from './userPermissionMutations';
  import SubjectPermissionsMatrix, {
    type MatrixData,
    type MatrixScope,
    type CellState,
    type DecisionMode
  } from './SubjectPermissionsMatrix.svelte';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createQuery, queryClient } from '$lib/query/client';
  import {
    registerQueryCacheRemovalListener,
    registerServerQueryCacheRemovalListener
  } from '$lib/query/cacheRegistry';

  type Matrix = MatrixData & { userId: string };

  let {
    userId,
    subjectKind = m('rbac.permissions.cell.user_subject'),
    ownerCapped = false,
    decisionMode = 'tri-state',
    fillHeight = false
  }: {
    userId: string;
    subjectKind?: string;
    ownerCapped?: boolean;
    decisionMode?: DecisionMode;
    /** Fill the parent pane with an internally scrolling permission matrix. */
    fillHeight?: boolean;
  } = $props();

  const serverScope = useServerScope();
  const supportsHistory = $derived(
    serverScope.store.serverInfo?.supportsPrivateRoomHistory ?? false
  );
  let includeHistory = $state(false);

  const matrixQuery = createQuery(() => {
    const activeConnection = serverScope.connection;
    const activeUserId = userId;
    const isBot = ownerCapped;
    return {
      queryKey: adminQueryKeys.userPermissions(serverScope, activeUserId),
      queryFn: async ({ signal }) => {
        // Cache refreshes can run before reactive query options update.
        const canManageAccounts = serverScope.store.permissions.canAdminManageAccounts;
        const matrix = await activeConnection
          .getAPI(createPermissionAPI)
          .getUserPermissionMatrix(activeUserId, { signal });
        if (!matrix) return null;
        return loadAccountMemberships(activeConnection, matrix, isBot, canManageAccounts, signal);
      }
    };
  });

  const data = $derived<Matrix | null>(matrixQuery.data ?? null);
  const loading = $derived(matrixQuery.isPending);
  const loadError = $derived(matrixQuery.error ? errorMessage(matrixQuery.error) : null);
  let mutationError = $state<{ context: string; message: string } | null>(null);
  let updatingKey = $state<string | null>(null);
  let mutationContext = $state<string | null>(null);
  let mutationGeneration = 0;
  // The page keeps this matrix mounted when only the account changes, so tag
  // mutation state with the account. The server session cannot change while
  // the matrix is mounted (see ServerScope).
  const activeMutationContext = $derived(userId);
  const visibleMutationError = $derived(
    mutationError?.context === activeMutationContext ? mutationError.message : null
  );
  const visibleUpdatingKey = $derived(
    mutationContext === activeMutationContext ? updatingKey : null
  );
  // Each account owns fresh modal state. Navigation discards it, so an
  // unconfirmed action cannot reappear when returning to the previous account.
  class MembershipConfirmation {
    pending = $state<{
      scopeId: string;
      roomLabel: string;
      joined: boolean;
    } | null>(null);

    readonly context: string;

    constructor(context: string) {
      this.context = context;
    }
  }
  const membershipConfirmation = $derived(new MembershipConfirmation(activeMutationContext));
  const visibleMembershipConfirmation = $derived(membershipConfirmation.pending);
  const confirmationScope = $derived(
    data?.scopes.find((scope) => scope.id === visibleMembershipConfirmation?.scopeId)
  );
  const unregisterPrivacyFence = registerQueryCacheRemovalListener((serverId) => {
    if (serverId !== serverScope.serverId) return;
    mutationGeneration += 1;
    updatingKey = null;
    mutationError = null;
  });
  const unregisterConfirmationFence = registerServerQueryCacheRemovalListener((serverId) => {
    if (serverId === serverScope.serverId) membershipConfirmation.pending = null;
  });

  function requestMembershipChange(scope: MatrixScope, joined: boolean) {
    if (visibleUpdatingKey || !scope.membership) return;
    if (joined ? !scope.membership.canJoin : !scope.membership.canLeave) return;
    if (joined && scope.membership.privateRoom && !supportsHistory) {
      toast.error(m('room.history.upgrade_required'));
      return;
    }
    includeHistory = false;
    membershipConfirmation.pending = {
      scopeId: scope.id,
      roomLabel: scope.label,
      joined
    };
  }

  function confirmMembershipChange() {
    const pending = visibleMembershipConfirmation;
    const scope = confirmationScope;
    membershipConfirmation.pending = null;
    if (!pending || !serverScope.isCurrent()) return;
    // Recheck the latest scope after confirmation; permissions may have changed.
    if (scope) void handleMembershipChange(scope, pending.joined);
  }

  onDestroy(() => {
    unregisterPrivacyFence();
    unregisterConfirmationFence();
    mutationGeneration += 1;
  });

  function mutationScopeFor(scope: MatrixScope): UserMutationScope {
    if (scope.kind === 'DM') return { tier: 'dm' };
    if (scope.kind === 'GROUP') {
      const groupId = scope.id.startsWith('group:') ? scope.id.slice('group:'.length) : '';
      return { tier: 'group', groupId };
    }
    if (scope.kind === 'ROOM') {
      const roomId = scope.id.startsWith('room:') ? scope.id.slice('room:'.length) : '';
      return { tier: 'room', roomId };
    }
    return { tier: 'server' };
  }

  // Fence mutation feedback by account identity. Reconcile after
  // both success and failure because a failed response can follow a committed write.
  async function handleMembershipChange(scope: MatrixScope, joined: boolean) {
    if (!data || visibleUpdatingKey || scope.kind !== 'ROOM' || !scope.membership) return;
    if (joined ? !scope.membership.canJoin : !scope.membership.canLeave) return;
    if (joined && scope.membership.privateRoom && !supportsHistory) return;
    const shareHistory = joined && scope.membership.privateRoom?.canShareHistory && includeHistory;
    const generation = ++mutationGeneration;
    const activeConnection = serverScope.connection;
    const activeUserId = data.userId;
    const context = activeUserId;
    const queryKey = adminQueryKeys.userPermissions(serverScope, activeUserId);
    updatingKey = `${scope.id}::$membership`;
    mutationContext = context;
    mutationError = null;
    const current = () =>
      mutationGeneration === generation &&
      serverScope.isCurrent() &&
      context === activeMutationContext;
    try {
      await queryClient.cancelQueries({ queryKey, exact: true });
      const api = activeConnection.getAPI(createRoomCommandAPI);
      const input = { roomId: scope.id.slice('room:'.length), userId: activeUserId };
      if (joined) await api.addMember(shareHistory ? { ...input, includeHistory: true } : input);
      else await api.removeMember(input);
      if (current()) toast.success(m('common.saved'));
    } catch {
      if (current()) {
        const message = m(joined ? 'room.join.failed' : 'room.leave.failed');
        mutationError = { context, message };
        toast.error(message);
      }
    } finally {
      if (serverScope.isCurrent()) await queryClient.invalidateQueries({ queryKey, exact: true });
      if (mutationGeneration === generation) updatingKey = null;
    }
  }

  async function handleCycle(scope: MatrixScope, permission: string, next: CellState) {
    if (!data || visibleUpdatingKey) return;
    const refreshMembership = data.scopes.some((scope) => scope.membership);
    const generation = ++mutationGeneration;
    const activeConnection = serverScope.connection;
    const activeUserId = data.userId;
    const context = activeUserId;
    const queryKey = adminQueryKeys.userPermissions(serverScope, activeUserId);
    const cellKey = `${scope.id}::${permission}`;
    updatingKey = cellKey;
    mutationContext = context;
    mutationError = null;

    const result = await setUserPermission(
      activeConnection.getAPI(createPermissionAPI),
      activeUserId,
      mutationScopeFor(scope),
      permission,
      next as UserPermissionState
    );
    if (mutationGeneration !== generation || !serverScope.isCurrent()) return;
    if (result.error) {
      if (mutationGeneration === generation && context === activeMutationContext) {
        mutationError = { context, message: result.error };
        toast.error(result.error);
      }
      if (mutationGeneration === generation) {
        updatingKey = null;
      }
      return;
    }

    if (result.update) {
      const decision = result.update.decision;
      queryClient.setQueryData<Matrix | null>(queryKey, (current) =>
        current
          ? {
              ...current,
              cells: current.cells.map((cell) =>
                cell.scopeId === scope.id && cell.permission === permission
                  ? { ...cell, override: decision }
                  : cell
              )
            }
          : current
      );
    }
    void queryClient.invalidateQueries({
      queryKey,
      exact: true,
      // Binary permissions derive inheritance locally. Bot membership actions
      // also depend on effective permissions, so refresh those from the server.
      refetchType: decisionMode === 'binary' && !refreshMembership ? 'none' : 'active'
    });
    if (!serverScope.isCurrent()) return;
    if (mutationGeneration === generation) updatingKey = null;
  }
</script>

{#if ownerCapped}
  <Hint tone="info">{m('settings.bots.permissions.owner_ceiling')}</Hint>
{/if}

{#if visibleMutationError || loadError}
  <Hint tone="danger">{visibleMutationError ?? loadError}</Hint>
{/if}

{#if matrixQuery.isError}
  <Button variant="secondary" onclick={() => matrixQuery.refetch()}>{m('common.retry')}</Button>
{/if}

{#if !loading && !data}
  <Hint tone="info">{m('rbac.permissions.no_data')}</Hint>
{:else}
  <SubjectPermissionsMatrix
    scopedRoles={serverScope.store.serverInfo?.supportsScopedRoleAssignments}
    data={data ?? { applicablePermissions: [], scopes: [], cells: [] }}
    {loading}
    {fillHeight}
    updatingKey={visibleUpdatingKey}
    onCycle={handleCycle}
    {subjectKind}
    readOnly={visibleUpdatingKey !== null &&
      (decisionMode === 'tri-state' || visibleUpdatingKey.endsWith('::$membership'))}
    onMembershipChange={requestMembershipChange}
    {decisionMode}
  />
{/if}

{#if visibleMembershipConfirmation}
  {@const action = accountMembershipLabel(
    visibleMembershipConfirmation.joined,
    visibleMembershipConfirmation.roomLabel,
    confirmationScope?.membership?.isConversation
  )}
  <ConfirmDialog
    title={action}
    actionLabel={action}
    tone={visibleMembershipConfirmation.joined ? 'info' : 'warning'}
    onconfirm={confirmMembershipChange}
    onclose={() => (membershipConfirmation.pending = null)}
  >
    {m('rbac.permissions.membership.confirm_immediate')}
    {#if visibleMembershipConfirmation.joined && confirmationScope?.membership?.privateRoom}
      <div class="mt-3">
        <PrivateRoomHistoryField
          id="account-add-member-history"
          bind:includeHistory
          supported={supportsHistory}
          canShareHistory={confirmationScope.membership.privateRoom.canShareHistory}
        />
      </div>
    {/if}
  </ConfirmDialog>
{/if}
