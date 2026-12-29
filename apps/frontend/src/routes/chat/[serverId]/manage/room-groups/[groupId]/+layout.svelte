<!-- @component Shared room-group frame and data lifecycle for its routed sections. -->
<script lang="ts">
  import { roomGroupLayout } from './roomGroupLayout.svelte';
  import { goto } from '$app/navigation';
  import type { Snippet } from 'svelte';
  import { provideRoomGroupManagement } from './roomGroupManagementContext';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { page } from '$app/state';
  import { resolve } from '$app/paths';
  import { serverIdToSegment } from '$lib/navigation';
  import { createAdminRoomLayoutAPI, type AdminManagedRoomGroup } from '$lib/api/adminRoomLayout';
  import { createSessionGuard, type SessionSnapshot } from '$lib/state/server/sessionGuard.svelte';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { Button } from '$lib/ui/form';
  import {
    AccessDenied,
    EmptyState,
    PaneContent,
    PaneHeader,
    PageTitle,
    LoadingDots,
    TabNav,
    type TabNavItem
  } from '$lib/ui';
  import { useProjectionEvent } from '$lib/hooks';
  import { toast } from '$lib/ui/toast';
  import { classifyManagementLoadError } from '$lib/utils/managementLoadError';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createMutation, createQuery, queryClient } from '$lib/query/client';
  import {
    invalidateAdminRoomLayoutQueries,
    purgeAdminRoomGroupQuery
  } from '$lib/query/adminInvalidation';
  import type { buildRoomGroupSettingsUpdate } from './roomGroupSettings';
  import { roleAssignmentAccess } from '$lib/query/roleAssignments.svelte';
  import { m } from '$lib/i18n/messages';

  let { children }: { children: Snippet } = $props();

  const serverScope = useServerScope();
  const groupId = $derived(page.params.groupId!);
  const activeServerId = serverScope.serverId;
  const serverSegment = $derived(serverIdToSegment(activeServerId));
  const backHref = $derived(
    !serverScope.store.permissions.canManageRooms
      ? resolve('/chat/[serverId]/rooms', { serverId: serverSegment })
      : resolve('/chat/[serverId]/manage/rooms', { serverId: serverSegment })
  );

  const session = createSessionGuard(serverScope);
  /** Increases when the group snapshot changes, so an older save does not overwrite it. */
  let snapshotGeneration = 0;

  type GroupMutationScope = SessionSnapshot & {
    groupId: string;
    queryKey: ReturnType<typeof adminQueryKeys.roomGroup>;
    api: ReturnType<typeof createAdminRoomLayoutAPI>;
    snapshotGeneration: number;
    input: ReturnType<typeof buildRoomGroupSettingsUpdate>;
  };

  const groupQuery = createQuery(() => {
    const connection = serverScope.connection;
    const targetGroupId = groupId;
    return {
      queryKey: adminQueryKeys.roomGroup(serverScope, targetGroupId),
      queryFn: ({ signal }) =>
        connection.getAPI(createAdminRoomLayoutAPI).getRoomGroup(targetGroupId, { signal }),
      refetchOnMount: 'always' as const
    };
  });

  const groupDetails = $derived(groupQuery.data ?? null);
  const group = $derived(groupDetails?.group ?? null);
  const canManageGroup = $derived(groupDetails?.canManageGroup ?? false);
  const canManagePermissions = $derived(groupDetails?.canManagePermissions ?? false);
  const loading = $derived(groupQuery.isPending);
  const classifiedLoadError = $derived(
    groupQuery.error ? classifyManagementLoadError(groupQuery.error) : null
  );
  const accessDenied = $derived(
    classifiedLoadError?.kind === 'access-denied' || (!loading && !group)
  );
  const loadFailure = $derived(
    classifiedLoadError?.kind === 'failure' ? classifiedLoadError.message : null
  );

  function isCurrentGroup(variables: GroupMutationScope | undefined): boolean {
    return session.isCurrent(variables) && variables.groupId === groupId;
  }

  function canApplyGroupSnapshot(variables: GroupMutationScope): boolean {
    return isCurrentGroup(variables) && variables.snapshotGeneration === snapshotGeneration;
  }

  const updateGroupMutation = createMutation(() => ({
    mutationFn: async ({ api, input }: GroupMutationScope) => {
      const updated = await api.updateRoomGroup(input);
      if (!updated) throw new Error('Room group update returned no group');
      return updated;
    },
    onSuccess: (updated, variables) => {
      if (!isCurrentGroup(variables)) return;
      if (canApplyGroupSnapshot(variables)) {
        queryClient.setQueryData<AdminManagedRoomGroup | null>(variables.queryKey, (current) =>
          current
            ? {
                ...current,
                group: { ...current.group, name: updated.name, description: updated.description }
              }
            : current
        );
      }
      invalidateAdminRoomLayoutQueries(variables, undefined, variables.groupId);
      toast.success(m('admin.rooms_admin.group_renamed'));
    },
    onError: (error, variables) => {
      if (!isCurrentGroup(variables)) return;
      toast.error(
        m('admin.rooms_admin.rename_group_failed', {
          error: errorMessage(error)
        })
      );
    }
  }));

  async function saveGeneralSettings(
    input: ReturnType<typeof buildRoomGroupSettingsUpdate>
  ): Promise<boolean> {
    if (!canManageGroup || updateGroupMutation.isPending) return false;
    const snapshot = session.snapshot();
    const variables: GroupMutationScope = {
      ...snapshot,
      groupId,
      queryKey: adminQueryKeys.roomGroup(snapshot, groupId),
      api: snapshot.connection.getAPI(createAdminRoomLayoutAPI),
      snapshotGeneration,
      input
    };
    try {
      await updateGroupMutation.mutateAsync(variables);
    } catch {
      // The mutation reports the failure.
      return false;
    }
    return isCurrentGroup(variables);
  }

  useProjectionEvent((event) => {
    if (event.resource?.case === 'roomGroups') {
      snapshotGeneration += 1;
      if (event.resource.value.groups.some((candidate) => candidate.id === groupId)) {
        void queryClient.invalidateQueries({
          queryKey: adminQueryKeys.roomGroup(serverScope, groupId)
        });
      } else {
        session.invalidate();
        purgeAdminRoomGroupQuery(serverScope, groupId);
      }
    }
  });

  const saving = $derived(
    updateGroupMutation.isPending && isCurrentGroup(updateGroupMutation.variables)
  );

  const isPermissionsSection = $derived(
    page.route.id === '/chat/[serverId]/manage/room-groups/[groupId]/permissions'
  );
  const rolesSection = $derived(
    page.route.id === '/chat/[serverId]/manage/room-groups/[groupId]/roles'
  );
  const listed = $derived(
    serverScope.store.roomList?.roomGroups.find((entry) => entry.id === groupId)
  );
  const supported = $derived(serverScope.store.serverInfo?.supportsScopedRoleAssignments);
  const inspect = $derived(supported && serverScope.store.permissions.canAdminManageRoles);
  // A direct link can be outside the visible directory. Probe only that case.
  const access = roleAssignmentAccess(serverScope, () =>
    supported && !rolesSection && !listed && !loading && !inspect
      ? { tier: 'group', groupId }
      : null
  );
  const canOpenRoles = $derived(
    supported && (rolesSection || inspect || listed?.viewerCanAssignRoles || access.isSuccess)
  );
  const layout = roomGroupLayout(
    serverScope,
    () => groupId,
    () => canManageGroup && !isPermissionsSection && !rolesSection
  );
  const permissionsOnly = $derived(
    group && canManagePermissions && !canManageGroup && !isPermissionsSection && !rolesSection
  );
  // reactive-escape-hatch: redirect an open editor when the viewer only has permission access.
  $effect(() => {
    if (!permissionsOnly) return;
    void goto(
      resolve('/chat/[serverId]/manage/room-groups/[groupId]/permissions', {
        serverId: serverSegment,
        groupId
      }),
      { replaceState: true }
    );
  });
  provideRoomGroupManagement({
    layout,
    get backHref() {
      return backHref;
    },
    get groupId() {
      return groupId;
    },
    get group() {
      return group!;
    },
    get canManageGroup() {
      return canManageGroup;
    },
    get saving() {
      return saving;
    },
    saveGeneralSettings
  });
  const sectionTabs = $derived.by<TabNavItem[]>(() => {
    if (!group) return [];
    const params = { serverId: serverSegment, groupId };
    const items: TabNavItem[] = [];
    if (canManageGroup)
      items.push({
        href: resolve('/chat/[serverId]/manage/room-groups/[groupId]', params),
        label: m('admin.rooms_admin.tabs.general'),
        icon: 'icon-[uil--sliders-v-alt]',
        current: page.route.id === '/chat/[serverId]/manage/room-groups/[groupId]'
      });
    if (canManageGroup)
      items.push({
        href: resolve('/chat/[serverId]/manage/room-groups/[groupId]/layout', params),
        label: m('admin.layout.tab'),
        icon: 'icon-[uil--list-ul]',
        current: page.route.id === '/chat/[serverId]/manage/room-groups/[groupId]/layout'
      });
    items.push({
      href: resolve('/chat/[serverId]/manage/room-groups/[groupId]/permissions', params),
      label: m('admin.rooms_admin.tabs.permissions'),
      icon: 'icon-[uil--shield-check]',
      current: isPermissionsSection
    });
    if (canOpenRoles)
      items.push({
        href: resolve('/chat/[serverId]/manage/room-groups/[groupId]/roles', params),
        label: m('chat.management_nav.roles'),
        icon: 'icon-[uil--users-alt]',
        current: rolesSection
      });
    return items;
  });
  const pageTitle = $derived(
    group
      ? `${group.name} · ${m('room_list.open_group_settings')}`
      : m('room_list.open_group_settings')
  );
</script>

<svelte:window onfocus={layout.refresh} />

<PageTitle title={m('admin.common.server_admin_page_title', { title: pageTitle })} />

{#if !loading && !loadFailure && !rolesSection && !group && canOpenRoles && page.route.id === '/chat/[serverId]/manage/room-groups/[groupId]'}
  <div class="pane-page">
    <PaneHeader title={listed?.name || groupId} {backHref} /><PaneContent>
      <Button
        href={resolve('/chat/[serverId]/manage/room-groups/[groupId]/roles', {
          serverId: serverSegment,
          groupId
        })}>{m('chat.management_nav.roles')}</Button
      >
    </PaneContent>
  </div>
{:else if !rolesSection && !loading && loadFailure}
  <EmptyState icon="icon-[uil--exclamation-triangle]" title={m('common.error.generic')}>
    <div class="flex flex-col items-center gap-4">
      <p>{loadFailure}</p>
      <Button variant="secondary" onclick={() => void groupQuery.refetch()}>
        {m('common.retry')}
      </Button>
    </div>
  </EmptyState>
{:else if (rolesSection && !supported) || (!rolesSection && !loading && (accessDenied || !group || !canManagePermissions))}
  <AccessDenied
    message={m('ui.access_denied.message')}
    backHref={resolve('/chat/[serverId]', { serverId: serverSegment })}
    backLabel={m('chat.management_nav.back_to_server')}
  />
{:else}
  <div class="pane-page">
    <PaneHeader
      title={group?.name ??
        (rolesSection ? listed?.name || groupId : m('room_list.open_group_settings'))}
      subtitle={m('room_list.open_group_settings')}
      {backHref}
      backLabel={m('admin.rooms_admin.back_to_rooms')}
    >
      {#snippet tabs()}
        <TabNav label={m('room_list.open_group_settings')} items={sectionTabs} />
      {/snippet}
    </PaneHeader>
    <PaneContent fillHeight={isPermissionsSection}>
      <div class={['flex flex-col gap-6', isPermissionsSection && 'min-h-0 flex-1']}>
        {#if rolesSection || (group && !permissionsOnly)}
          {#key groupId}{@render children()}{/key}
        {:else}
          <LoadingDots class="h-40 w-full" />
        {/if}
      </div>
    </PaneContent>
  </div>
{/if}
