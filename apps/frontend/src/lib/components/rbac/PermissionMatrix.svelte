<!--
@component

Per-tier permission matrix. Rows are permissions, with category headers
between the corresponding groups; columns are roles applicable at the
requested scope. Each cell shows the override at this tier (saturated)
layered over the inherited baseline from above (faded). Clicking a cell cycles
`neutral → allow → deny → neutral`.

Scope is implied by `roomId` and `groupId`. Without them, the matrix shows the
server tier.

Column headers are clickable when `onRoleClick` is provided (routing to per-role
detail pages owned by the parent route). `PermissionMatrixPanel` supplies the
filter, the permission rows and the help dialog.
-->
<script lang="ts">
  import { errorMessage } from '$lib/utils/errorMessage';
  import { onDestroy, type Snippet } from 'svelte';
  import { ConfirmDialog, Hint } from '$lib/ui';
  import { MatrixColumnHeading } from '$lib/ui/matrix';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createPermissionAPI } from '@chatto/client/api/permissions';
  import { toast } from '$lib/ui/toast';
  import { buildInclusionChains, sortPermissionIds } from './permissionMatrixRows';
  import { setRolePermission, type MutationScope } from './permissionMutations';
  import MatrixCell from './MatrixCell.svelte';
  import PermissionMatrixPanel from './PermissionMatrixPanel.svelte';
  import { decisionTitle, decisionWord } from './decisionLabels';
  import { m } from '$lib/i18n/messages';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createQuery, queryClient } from '$lib/query/client';
  import { registerQueryCacheRemovalListener } from '$lib/query/cacheRegistry';
  import { invalidateRolePermissionDependents } from '$lib/query/adminInvalidation';

  type State = 'allow' | 'deny' | 'neutral';

  type TierPerms = { permissions: string[]; permissionDenials: string[] };
  type TierRole = {
    roleName: string;
    displayName: string;
    description: string;
    isSystem: boolean;
    position: number;
    override: TierPerms;
    inheritedAllows: string[];
    inheritedDenials: string[];
  };
  type TierRoles = {
    applicablePermissions: string[];
    roles: TierRole[];
  };

  let {
    roomId = null,
    groupId = null,
    onRoleClick,
    isRoleClickable,
    newRoleHref,
    subtitle,
    fillHeight = false
  }: {
    roomId?: string | null;
    /**
     * Set-scope editing (ADR-031). When provided, the matrix shows the
     * set's grants/denials per role with no inheritance. Mutually
     * exclusive with `roomId`.
     */
    groupId?: string | null;
    /**
     * Called when a column header is clicked. Used by the parent route to
     * navigate to the per-role detail page (metadata, delete, assigned
     * users). When omitted, headers render as inert text.
     */
    onRoleClick?: (role: TierRole) => void;
    /**
     * Per-role gate for header click. Return `false` to render the header
     * as plain text (e.g. when the viewer can't access the destination —
     * a role detail page requires server admin, which a server-scope
     * role.manage holder doesn't necessarily have). Defaults to `true`.
     */
    isRoleClickable?: (role: TierRole) => boolean;
    /** Optional create-role destination rendered as the final matrix column. */
    newRoleHref?: string;
    /** Optional panel subtitle for the requested permission scope. */
    subtitle?: string | Snippet;
    /** Fill the remaining height when this matrix is the page's primary content. */
    fillHeight?: boolean;
  } = $props();

  const serverScope = useServerScope();

  const matrixQuery = createQuery(() => {
    const activeConnection = serverScope.connection;
    const activeRoomId = roomId ?? null;
    const activeGroupId = groupId ?? null;
    return {
      queryKey: adminQueryKeys.permissionTier(serverScope, activeRoomId, activeGroupId),
      queryFn: ({ signal }) =>
        activeConnection
          .getAPI(createPermissionAPI)
          .getRolePermissionTierMatrix({ roomId: activeRoomId, groupId: activeGroupId }, { signal })
    };
  });

  const data = $derived(matrixQuery.data ?? null);
  const loading = $derived(matrixQuery.isPending);
  const loadError = $derived(matrixQuery.error ? errorMessage(matrixQuery.error) : null);
  let mutationError = $state<{ context: string; message: string } | null>(null);
  let updating = $state<string[]>([]);
  let disposed = false;
  let privacyGeneration = 0;
  const unregisterPrivacyFence = registerQueryCacheRemovalListener((serverId) => {
    if (serverId !== serverScope.serverId) return;
    privacyGeneration += 1;
    pendingDenial = null;
    updating = [];
    mutationError = null;
  });
  const activeMutationContext = $derived(mutationContext(roomId ?? null, groupId ?? null));
  const visibleMutationError = $derived(
    mutationError?.context === activeMutationContext ? mutationError.message : null
  );
  onDestroy(() => {
    unregisterPrivacyFence();
    disposed = true;
  });

  // ----- Layout -----------------------------------------------------------

  const permissions = $derived(sortPermissionIds(data?.applicablePermissions ?? []));
  const inclusionChains = $derived(buildInclusionChains(permissions));
  const panelTitle = $derived(
    roomId || groupId ? m('admin.permissions.title') : m('rbac.permissions.categories.space.title')
  );

  const inheritedFromLabel = $derived(roomId ? 'space' : null);

  // ----- State accessors --------------------------------------------------

  function overrideState(role: TierRole, permission: string): State {
    if (role.override.permissions.includes(permission)) return 'allow';
    if (role.override.permissionDenials.includes(permission)) return 'deny';
    return 'neutral';
  }

  function exactInheritedState(role: TierRole, permission: string): State {
    if (role.inheritedAllows.includes(permission)) return 'allow';
    if (role.inheritedDenials.includes(permission)) return 'deny';
    return 'neutral';
  }

  function includingPermission(role: TierRole, permission: string): string | null {
    for (const including of inclusionChains.get(permission) ?? []) {
      const includingOverride = overrideState(role, including);
      if (includingOverride === 'allow') return including;
      if (includingOverride === 'neutral' && exactInheritedState(role, including) === 'allow') {
        return including;
      }
    }
    return null;
  }

  function inheritedState(role: TierRole, permission: string): State {
    if (includingPermission(role, permission)) return 'allow';
    return exactInheritedState(role, permission);
  }

  function roleIsVirtualOwner(role: TierRole): boolean {
    return role.roleName === 'owner';
  }

  /**
   * Identify the tier that a mutation belongs to. The page can stay mounted when
   * only the tier changes. The server session cannot change while the matrix is
   * mounted (see ServerScope).
   */
  function mutationContext(activeRoomId: string | null, activeGroupId: string | null): string {
    return JSON.stringify([activeRoomId, activeGroupId]);
  }

  function cellIsUpdating(cellKey: string): boolean {
    return updating.includes(`${activeMutationContext}:${cellKey}`);
  }

  // ----- Mutations --------------------------------------------------------

  function scopeFor(role: TierRole): MutationScope {
    if (groupId) {
      return { tier: 'group', roleName: role.roleName, groupId };
    }
    if (roomId) {
      return { tier: 'room', roleName: role.roleName, roomId };
    }
    return { tier: 'server', roleName: role.roleName };
  }

  let pendingDenial = $state<{ permission: string; context: string } | null>(null);

  function requestDecision(role: TierRole, permission: string, next: State) {
    if (
      (groupId || roomId) &&
      role.roleName === 'everyone' &&
      next === 'deny' &&
      !serverScope.store.permissions?.canAdminManageRoles
    ) {
      pendingDenial = { permission, context: activeMutationContext };
      return;
    }
    void cycle(role, permission, next);
  }

  function confirmDenial() {
    const pending = pendingDenial;
    pendingDenial = null;
    const everyone = data?.roles.find((role) => role.roleName === 'everyone');
    if (
      !pending ||
      pending.context !== activeMutationContext ||
      !serverScope.isCurrent() ||
      !everyone ||
      overrideState(everyone, pending.permission) !== 'allow'
    )
      return;
    void cycle(everyone, pending.permission, 'deny');
  }

  async function cycle(role: TierRole, permission: string, next: State) {
    const generation = privacyGeneration;
    if (!data) return;
    const activeConnection = serverScope.connection;
    const queryKey = adminQueryKeys.permissionTier(serverScope, roomId ?? null, groupId ?? null);
    const mutationScope = scopeFor(role);
    const cellKey = `${role.roleName}::${permission}`;
    const context = mutationContext(roomId ?? null, groupId ?? null);
    const pendingKey = `${context}:${cellKey}`;
    if (updating.includes(pendingKey)) return;
    updating = [...updating, pendingKey];
    mutationError = null;

    const result = await setRolePermission(
      activeConnection.getAPI(createPermissionAPI),
      mutationScope,
      permission,
      next
    );
    if (disposed || !serverScope.isCurrent() || generation !== privacyGeneration) return;
    if (result.error) {
      if (context === activeMutationContext) {
        mutationError = { context, message: result.error };
        toast.error(result.error);
      }
      updating = updating.filter((key) => key !== pendingKey);
      return;
    }

    queryClient.setQueryData<TierRoles>(queryKey, (old) => {
      if (!old) return old;
      return {
        ...old,
        roles: old.roles.map((candidate) => {
          if (candidate.roleName !== role.roleName) return candidate;
          const permissions = candidate.override.permissions.filter((p) => p !== permission);
          const permissionDenials = candidate.override.permissionDenials.filter(
            (p) => p !== permission
          );
          if (next === 'allow') permissions.push(permission);
          if (next === 'deny') permissionDenials.push(permission);
          return { ...candidate, override: { permissions, permissionDenials } };
        })
      };
    });
    void queryClient.invalidateQueries({
      queryKey: adminQueryKeys.rolePermissions(serverScope, role.roleName)
    });
    invalidateRolePermissionDependents(serverScope, role.roleName);
    updating = updating.filter((key) => key !== pendingKey);
  }
</script>

{#if visibleMutationError || loadError}
  <Hint tone="danger">{visibleMutationError ?? loadError}</Hint>
{/if}

{#if !loading && (!data || data.roles.length === 0)}
  <Hint tone="info">{m('rbac.permissions.no_roles')}</Hint>
{:else}
  {@const roles = [...(data?.roles ?? [])].sort((a, b) => b.position - a.position)}
  <PermissionMatrixPanel
    title={panelTitle}
    {subtitle}
    {permissions}
    scopedRoles={serverScope.store.serverInfo?.supportsScopedRoleAssignments}
    columns={roles}
    getColumnKey={(role) => role.roleName}
    columnAttribute="data-role"
    {loading}
    {fillHeight}
    stickyHeader
    trailingColumns={newRoleHref ? 1 : 0}
  >
    {#snippet columnHeader(role, highlighted)}
      {@const handle =
        onRoleClick && (isRoleClickable ? isRoleClickable(role) : true) ? onRoleClick : undefined}
      {#if handle}
        <button
          type="button"
          dir="auto"
          class={['cursor-pointer hover:underline', highlighted ? 'text-action' : '']}
          onclick={() => handle(role)}
          title={m('rbac.permissions.cell.manage_role', {
            role: `${role.displayName} (@${role.roleName})`
          })}
        >
          @{role.roleName}
        </button>
      {:else}
        <span dir="auto" class={highlighted ? 'text-action' : ''} title={`@${role.roleName}`}
          >@{role.roleName}</span
        >
      {/if}
    {/snippet}
    {#snippet trailingHeader()}
      {#if newRoleHref}
        <th
          class="relative h-(--matrix-header-height) bg-background px-0 py-3 text-center font-medium"
          style="width: 2rem; min-width: 2rem"
        >
          <MatrixColumnHeading>
            <!-- eslint-disable svelte/no-navigation-without-resolve -- newRoleHref is resolved by the owning route -->
            <a
              href={newRoleHref}
              dir="auto"
              title={m('admin.permissions.new_role_action')}
              class="font-medium link"
              data-testid="new-role-column"
            >
              {m('admin.permissions.new_role_action')}
            </a>
            <!-- eslint-enable svelte/no-navigation-without-resolve -->
          </MatrixColumnHeading>
        </th>
      {/if}
    {/snippet}
    {#snippet cell(permission, role)}
      {@const permissionId = permission}
      {@const ov = overrideState(role, permission)}
      {@const inh = inheritedState(role, permission)}
      {@const includedBy = includingPermission(role, permission)}
      {@const virtualOwner = roleIsVirtualOwner(role)}
      {@const displayOverride = virtualOwner ? 'allow' : ov}
      {@const displayInherited = virtualOwner ? 'neutral' : inh}
      {@const ariaParts = virtualOwner
        ? [m('rbac.permissions.cell.owner_always_granted', { permission: permissionId })]
        : [
            ov !== 'neutral'
              ? m('rbac.permissions.cell.override_for_role', {
                  state: decisionWord(ov),
                  role: role.displayName,
                  permission: permissionId
                })
              : m('rbac.permissions.cell.no_override_for_role', {
                  role: role.displayName,
                  permission: permissionId
                }),
            inh !== 'neutral' && inheritedFromLabel
              ? m('rbac.permissions.cell.inheriting_from', {
                  state: decisionWord(inh),
                  source: inheritedFromLabel
                })
              : null
          ].filter(Boolean)}
      {@const ariaLabel = ariaParts.join(', ')}
      {@const titleParts = virtualOwner
        ? [m('rbac.permissions.cell.owner_allow'), m('rbac.permissions.cell.owner_not_editable')]
        : [
            ov !== 'neutral'
              ? m('rbac.permissions.cell.override_here', { state: decisionTitle(ov) })
              : null,
            inh !== 'neutral' && inheritedFromLabel
              ? m('rbac.permissions.cell.inherits_from', {
                  state: decisionTitle(inh),
                  source: inheritedFromLabel
                })
              : null,
            includedBy
              ? m('rbac.permissions.cell.effective_included_by', { permission: includedBy })
              : null,
            ov === 'neutral' && inh === 'neutral' ? m('rbac.permissions.no_decision') : null
          ].filter(Boolean)}
      <MatrixCell
        override={displayOverride}
        inherited={displayInherited}
        updating={cellIsUpdating(`${role.roleName}::${permission}`)}
        disabled={virtualOwner}
        {ariaLabel}
        title={titleParts.join(' · ')}
        onCycle={(next) => requestDecision(role, permission, next)}
      />
    {/snippet}
    {#snippet trailingCell()}
      {#if newRoleHref}
        <td class="px-0 py-0.5" style="width: 2.5rem; min-width: 2.5rem" aria-hidden="true"></td>
      {/if}
    {/snippet}
  </PermissionMatrixPanel>
{/if}

{#if pendingDenial && pendingDenial.context === activeMutationContext}
  <ConfirmDialog
    title={m('rbac.permissions.cell.deny') + ' · @everyone'}
    tone="warning"
    actionLabel={m('rbac.permissions.cell.deny')}
    onconfirm={confirmDenial}
    onclose={() => (pendingDenial = null)}
  >
    <bdi dir="ltr">{pendingDenial.permission}</bdi>
    <p>{m('chat.role_scope.deny_warning')}</p>
  </ConfirmDialog>
{/if}
