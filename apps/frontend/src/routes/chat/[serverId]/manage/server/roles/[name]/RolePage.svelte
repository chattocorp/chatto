<!-- @component Role management frame with routed Role, Members, and Permissions sections. -->
<script lang="ts">
  import { errorMessage } from '$lib/utils/errorMessage';
  import { nextOffset } from '$lib/query/pagination';
  import { goto } from '$app/navigation';
  import { captureMutationCompletion, completeMutation } from '$lib/navigation/mutationCompletion';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { serverIdToSegment } from '$lib/navigation';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import {
    roleCatalogSupportsProtection,
    createRoleAPI,
    type RoleDetails,
    type UpdateRoleInput
  } from '@chatto/client/api/roles';
  import { createSessionGuard, type SessionSnapshot } from '$lib/state/server/sessionGuard.svelte';
  import { UserList } from '$lib/components/admin';
  import {
    Panel,
    Hint,
    PaneContent,
    LoadingDots,
    PaneHeader,
    PageTitle,
    TabNav,
    type TabNavItem
  } from '$lib/ui';
  import { toast } from '$lib/ui/toast';
  import { FormError } from '$lib/ui/form';
  import { DeleteRoleModal, RolePermissionsMatrix, type Role } from '$lib/components/rbac';
  import {
    invalidatePermissionTiers,
    removeDeletedRoleQueries
  } from '$lib/query/adminInvalidation';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createInfiniteQuery, createMutation, createQuery, queryClient } from '$lib/query/client';
  import RoleMetadataPanel from './RoleMetadataPanel.svelte';
  import UnsavedChangesGuard from '$lib/components/UnsavedChangesGuard.svelte';
  import { m } from '$lib/i18n/messages';

  let { section = 'role' }: { section?: 'role' | 'members' | 'permissions' } = $props();

  const serverScope = useServerScope();
  const serverSegment = serverIdToSegment(serverScope.serverId);
  const roleName = $derived(page.params.name!);
  const session = createSessionGuard(serverScope);

  type RoleMutationScope = SessionSnapshot & {
    roleName: string;
    queryKey: ReturnType<typeof adminQueryKeys.role>;
    api: ReturnType<typeof createRoleAPI>;
    canComplete: () => boolean;
  };

  type UpdateRoleVariables = RoleMutationScope & {
    input: UpdateRoleInput;
  };

  const roleQuery = createQuery(() => {
    const connection = serverScope.connection;
    const targetRoleName = roleName;
    return {
      queryKey: adminQueryKeys.role(serverScope, targetRoleName),
      queryFn: ({ signal }) => connection.getAPI(createRoleAPI).getRole(targetRoleName, { signal })
    };
  });

  const roleDetails = $derived(roleQuery.data ?? null);
  const role = $derived(roleDetails?.role ?? null);

  const canManageRoles = $derived(roleDetails?.viewerCanManageRoles ?? false);
  const canAssignRoles = $derived(roleDetails?.viewerCanAssignRoles ?? false);
  // Assignment-only viewers open the roster at the existing role URL.
  const activeSection = $derived(section === 'role' && !canManageRoles ? 'members' : section);
  const canViewMembers = $derived(canAssignRoles || (canManageRoles && role?.name === 'everyone'));
  const canViewSection = $derived(activeSection === 'members' ? canViewMembers : canManageRoles);
  // Older servers omit the protection flag on their built-in owner role.
  const catalogQuery = createQuery(() => {
    const connection = serverScope.connection;
    return {
      queryKey: adminQueryKeys.roleCatalog(serverScope),
      enabled: activeSection === 'role' && canManageRoles,
      queryFn: ({ signal }) => connection.getAPI(createRoleAPI).listAdminRoles({ signal })
    };
  });
  const showShieldSetting = $derived(roleCatalogSupportsProtection(catalogQuery.data));

  let scrollContainer = $state<HTMLDivElement>();
  let metadataPanel = $state<{ hasChanges(): boolean }>();
  const membersQuery = createInfiniteQuery(() => {
    const connection = serverScope.connection;
    const name = roleName;
    return {
      queryKey: adminQueryKeys.roleMembers(serverScope, name),
      enabled: activeSection === 'members' && canViewMembers && name !== 'everyone',
      queryFn: ({ pageParam, signal }) =>
        connection
          .getAPI(createRoleAPI)
          .listMembers(name, { limit: 20, offset: pageParam }, { signal }),
      initialPageParam: 0,
      getNextPageParam: (lastPage, _pages, offset) =>
        nextOffset(lastPage.hasMore, lastPage.users.length, offset)
    };
  });
  const roleUsers = $derived.by(() => {
    const users = (membersQuery.data?.pages ?? []).flatMap((page) => page.users);
    return [...new Map(users.map((user) => [user.id, user])).values()];
  });
  const membersError = $derived(membersQuery.error ? errorMessage(membersQuery.error) : null);
  async function loadMoreMembers() {
    if (membersQuery.hasNextPage && !membersQuery.isFetching && !membersError) {
      await membersQuery.fetchNextPage();
    }
  }
  const loading = $derived(roleQuery.isPending);
  let deleteConfirmRoleName = $state<string | null>(null);
  let metadataRevision = $state(0);

  function isCurrentRole(variables: RoleMutationScope | undefined): variables is RoleMutationScope {
    return session.isCurrent(variables) && variables.roleName === roleName;
  }

  function updateRoleSnapshot(variables: RoleMutationScope, updatedRole: Role): void {
    if (!session.isCurrent(variables)) return;
    queryClient.setQueryData<RoleDetails>(variables.queryKey, (current) =>
      current ? { ...current, role: updatedRole } : current
    );
    invalidatePermissionTiers(variables);
  }

  const metadataMutation = createMutation(() => ({
    mutationFn: ({ api, input }: UpdateRoleVariables) => api.updateRole(input),
    onSuccess: (updatedRole, variables) => {
      updateRoleSnapshot(variables, updatedRole);
      if (isCurrentRole(variables)) metadataRevision += 1;
    }
  }));

  const settingMutation = createMutation(() => ({
    mutationFn: ({ api, input }: UpdateRoleVariables) => api.updateRole(input),
    onSuccess: (updatedRole, variables) => {
      updateRoleSnapshot(variables, updatedRole);
      if (isCurrentRole(variables)) {
        toast.success(m('common.saved'));
      }
    }
  }));

  const deleteMutation = createMutation(() => ({
    mutationFn: (variables: RoleMutationScope) =>
      completeMutation(
        () => variables.api.deleteRole(variables.roleName),
        variables.canComplete,
        () => {
          removeDeletedRoleQueries(variables, variables.roleName);
          void goto(
            resolve('/chat/[serverId]/manage/server/roles', {
              serverId: serverIdToSegment(variables.serverId)
            })
          );
        }
      ),
    onError: (_error, variables) => {
      if (isCurrentRole(variables)) deleteConfirmRoleName = null;
    }
  }));

  function mutationScope(targetRole: Role): RoleMutationScope {
    const snapshot = session.snapshot();
    return {
      ...snapshot,
      roleName: targetRole.name,
      queryKey: adminQueryKeys.role(snapshot, targetRole.name),
      api: snapshot.connection.getAPI(createRoleAPI),
      canComplete: captureMutationCompletion(serverScope)
    };
  }

  function saveMetadata(displayName: string, description: string): void {
    if (!role || savingSetting) return;
    metadataMutation.mutate({
      ...mutationScope(role),
      input: {
        name: role.name,
        displayName,
        description
      }
    });
  }

  async function saveSetting(
    field: 'pingable' | 'requiresShieldMode',
    checked: boolean
  ): Promise<boolean> {
    if (!role || saving || savingSetting) return false;
    if (checked === role[field]) return true;
    const variables = {
      ...mutationScope(role),
      input: {
        name: role.name,
        [field]: checked
      }
    };
    try {
      await settingMutation.mutateAsync(variables);
      return isCurrentRole(variables);
    } catch {
      return false;
    }
  }

  function deleteRole() {
    if (!role || role.isSystem) return;
    deleteMutation.mutate(mutationScope(role));
  }

  const rolesHref = $derived(
    resolve('/chat/[serverId]/manage/server/roles', { serverId: serverSegment })
  );

  const sectionTabs = $derived.by<TabNavItem[]>(() => {
    const params = { serverId: serverSegment, name: roleName };
    const items: TabNavItem[] = [];
    if (canManageRoles) {
      items.push({
        href: resolve('/chat/[serverId]/manage/server/roles/[name]', params),
        label: m('admin.permissions.role_tab'),
        icon: 'icon-[uil--shield]',
        current: activeSection === 'role'
      });
    }
    if (canViewMembers) {
      items.push({
        href: resolve('/chat/[serverId]/manage/server/roles/[name]/members', params),
        label: m('admin.rooms_admin.tabs.members'),
        icon: 'icon-[uil--users-alt]',
        current: activeSection === 'members'
      });
    }
    if (canManageRoles) {
      items.push({
        href: resolve('/chat/[serverId]/manage/server/roles/[name]/permissions', params),
        label: m('admin.permissions.title'),
        icon: 'icon-[uil--shield-check]',
        current: activeSection === 'permissions'
      });
    }
    return items;
  });

  const saving = $derived(metadataMutation.isPending && isCurrentRole(metadataMutation.variables));
  const savingSetting = $derived(
    settingMutation.isPending && isCurrentRole(settingMutation.variables)
  );
  const deleting = $derived(deleteMutation.isPending && isCurrentRole(deleteMutation.variables));
  const error = $derived.by(() => {
    if (roleQuery.error) {
      return errorMessage(roleQuery.error);
    }
    if (metadataMutation.isError && isCurrentRole(metadataMutation.variables)) {
      return errorMessage(metadataMutation.error, m('admin.permissions.update_role_failed'));
    }
    if (settingMutation.isError && isCurrentRole(settingMutation.variables)) {
      return errorMessage(settingMutation.error, m('admin.permissions.update_role_failed'));
    }
    if (deleteMutation.isError && isCurrentRole(deleteMutation.variables)) {
      return errorMessage(deleteMutation.error, m('admin.permissions.delete_role_failed'));
    }
    return null;
  });
</script>

{#snippet roleSubtitle()}
  {#if role}
    <span class="block truncate">{role.displayName}</span>
  {:else}
    <LoadingDots class="h-4 w-28" label={m('admin.permissions.loading_role')} />
  {/if}
{/snippet}

<PageTitle
  title={m('admin.common.server_admin_page_title', {
    title: role?.displayName ?? m('admin.permissions.edit_role_title')
  })}
/>

<UnsavedChangesGuard
  enabled={activeSection === 'role' && canManageRoles && !deleting}
  hasChanges={() => metadataPanel?.hasChanges()}
/>

<div class="pane-page">
  <PaneHeader
    title={canManageRoles ? m('admin.permissions.edit_role_title') : m('admin.common.role_details')}
    subtitle={role?.displayName ?? m('admin.permissions.loading_role')}
    subtitleContent={roleSubtitle}
    backHref={rolesHref}
    backLabel={m('admin.permissions.back_to_roles')}
  >
    {#snippet tabs()}
      <TabNav label={m('admin.common.role_details')} items={sectionTabs} />
    {/snippet}
  </PaneHeader>

  <PaneContent bind:scrollContainer>
    <div class="flex flex-col gap-6">
      {#if loading}
        <LoadingDots class="h-40 w-full" label={m('admin.permissions.loading_role')} />
      {:else if !role}
        {#if roleQuery.error}
          <FormError error={errorMessage(roleQuery.error)} />
        {:else}
          <Hint tone="danger">{m('admin.permissions.role_not_found')}</Hint>
        {/if}
      {:else if !canViewSection}
        <Hint tone="danger">{m('common.error.permission_denied')}</Hint>
      {:else if activeSection === 'role'}
        {#if error}
          <FormError {error} />
        {/if}
        {#key `${role.name}:${metadataRevision}`}
          <RoleMetadataPanel
            bind:this={metadataPanel}
            {role}
            {saving}
            {savingSetting}
            onSaveMetadata={saveMetadata}
            {showShieldSetting}
            onSavePingable={(checked) => saveSetting('pingable', checked)}
            onSaveShield={(checked) => saveSetting('requiresShieldMode', checked)}
            onDelete={() => (deleteConfirmRoleName = role.name)}
          />
        {/key}
      {:else if activeSection === 'permissions'}
        <Hint>
          {#if role.name === 'owner'}
            {m('admin.permissions.owner_permissions_hint')}
          {:else}
            {m('admin.permissions.role_permissions_hint')}
          {/if}
        </Hint>
        <RolePermissionsMatrix {roleName} />
      {:else}
        <Panel
          title={m('admin.permissions.users_with_role')}
          icon="iconify icon-[uil--users-alt]"
          noPadding
        >
          {#if role.name === 'everyone'}
            <p class="p-5 text-muted">{m('admin.permissions.everyone_implicit')}</p>
          {:else if membersError}
            <div class="p-5"><FormError error={membersError} /></div>
          {:else}
            <UserList
              label={m('admin.permissions.users_with_role')}
              users={roleUsers}
              loading={membersQuery.isPending}
              hasMore={membersQuery.hasNextPage && !membersError}
              loadingMore={membersQuery.isFetchingNextPage}
              onLoadMore={loadMoreMembers}
              loadMoreRoot={scrollContainer}
              clickable={serverScope.store.permissions.canAdminViewUsers}
              emptyMessage={m('admin.permissions.no_users_with_role')}
            />
          {/if}
        </Panel>
      {/if}
    </div>
  </PaneContent>
</div>

<!-- Delete Confirmation Dialog -->
{#if deleteConfirmRoleName === role?.name && role}
  <DeleteRoleModal
    roleDisplayName={role.displayName}
    {deleting}
    onConfirm={deleteRole}
    onCancel={() => (deleteConfirmRoleName = null)}
  />
{/if}
