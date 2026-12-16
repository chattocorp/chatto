<!--
@component

User notification preferences across server, room-group, and room scopes.
Rows are notification causes. Columns follow the current navigation layout.
-->
<script lang="ts">
  import { roomListName } from '$lib/render/roomName';
  import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
  import RoomName from '$lib/components/chat/RoomName.svelte';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { serverUi } from '$lib/state/server/serverUi';
  import { onDestroy } from 'svelte';
  import { SvelteSet } from 'svelte/reactivity';
  import { Panel, HelpTooltip, Hint, UnreadDot } from '$lib/ui';
  import { MatrixCellButton, MatrixTable } from '$lib/ui/matrix';
  import { ShortcutTextInput } from '$lib/ui/form';
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import {
    NotificationDeliveryMode,
    notificationPolicyScopeKey,
    type NotificationPolicyField,
    type NotificationPolicyPatch,
    type NotificationPolicyScope,
    type ScopedNotificationPolicy
  } from '@chatto/client/api/notifications';
  import { createNotificationAPI } from '@chatto/client/api/notifications';
  import { registerQueryCacheRemovalListener } from '$lib/query/cacheRegistry';
  import { createQuery, queryClient } from '$lib/query/client';
  import { settingsQueryKeys } from '$lib/query/settings';
  import NotificationPolicyCell from './NotificationPolicyCell.svelte';
  import {
    notificationPolicyCellApplicable,
    notificationPolicyColumns,
    type NotificationPolicyColumn
  } from './notificationPolicyMatrix';
  import {
    notificationDeliveryModeLabel,
    notificationDeliveryModePresentation
  } from './notificationDeliveryModePresentation';

  type NotificationPolicyRow = {
    field: NotificationPolicyField;
    label: string;
    hint: string;
  };

  const serverScope = useServerScope();
  let scopeFilter = $state('');
  let saveError = $state<string | null>(null);
  const pendingCells = new SvelteSet<string>();
  // Cache removal can outlive a pending save; its generation fences the result.
  let privacyGeneration = 0;
  const removeCacheRemovalListener = registerQueryCacheRemovalListener((serverId) => {
    if (serverId !== serverScope.serverId) return;
    privacyGeneration++;
    pendingCells.clear();
    saveError = null;
  });
  onDestroy(() => {
    privacyGeneration++;
    removeCacheRemovalListener();
  });

  const rows = $derived<NotificationPolicyRow[]>([
    {
      field: 'directMessages',
      label: m('settings.notifications.policy.reason.direct_message'),
      hint: m('settings.notifications.policy.reason_hint.direct_message')
    },
    {
      field: 'directCalls',
      label: m('settings.notifications.policy.reason.direct_call'),
      hint: m('settings.notifications.policy.reason_hint.direct_call')
    },
    {
      field: 'roomCalls',
      label: m('settings.notifications.policy.reason.room_call'),
      hint: m('settings.notifications.policy.reason_hint.room_call')
    },
    {
      field: 'roomInvitations',
      label: m('settings.notifications.policy.reason.room_invitation'),
      hint: m('settings.notifications.policy.reason_hint.room_invitation')
    },
    {
      field: 'roomMessages',
      label: m('settings.notifications.policy.reason.room_message'),
      hint: m('settings.notifications.policy.reason_hint.room_message')
    },
    {
      field: 'directMentions',
      label: m('settings.notifications.policy.reason.direct_mention'),
      hint: m('settings.notifications.policy.reason_hint.direct_mention')
    },
    {
      field: 'replies',
      label: m('settings.notifications.policy.reason.reply'),
      hint: m('settings.notifications.policy.reason_hint.reply')
    },
    {
      field: 'roleMentions',
      label: m('settings.notifications.policy.reason.role_mention'),
      hint: m('settings.notifications.policy.reason_hint.role_mention')
    },
    {
      field: 'hereMentions',
      label: m('settings.notifications.policy.reason.here'),
      hint: m('settings.notifications.policy.reason_hint.here')
    },
    {
      field: 'allMentions',
      label: m('settings.notifications.policy.reason.all'),
      hint: m('settings.notifications.policy.reason_hint.all')
    },
    {
      field: 'followedThreads',
      label: m('settings.notifications.policy.reason.followed_thread'),
      hint: m('settings.notifications.policy.reason_hint.followed_thread')
    },
    {
      field: 'reactions',
      label: m('settings.notifications.policy.reason.reaction'),
      hint: m('settings.notifications.policy.reason_hint.reaction')
    }
  ]);

  const columns = $derived(
    notificationPolicyColumns(
      serverScope.store.serverInfo.name,
      serverUi(serverScope.store).navigation.roomGroups,
      serverUi(serverScope.store).navigation.rooms,
      scopeFilter,
      (room) => roomListName(room, serverScope.store.projectionViewerId)
    )
  );
  const policiesQuery = createQuery(() => {
    const connection = serverScope.connection;
    const scopes = columns.map((column) => column.scope);
    return {
      queryKey: settingsQueryKeys.notificationPolicies(
        serverScope,
        scopes.map(notificationPolicyScopeKey)
      ),
      queryFn: async ({ signal }) => {
        const policies = await connection
          .getAPI(createNotificationAPI)
          .batchGetNotificationPolicies(scopes, { signal });
        return Object.fromEntries(
          policies.map((policy) => [notificationPolicyScopeKey(policy.scope), policy])
        ) as Record<string, ScopedNotificationPolicy>;
      },
      refetchOnMount: 'always' as const,
      // A changed visible scope list must not retain policies for lost rooms.
      gcTime: 0
    };
  });
  const visibleRows = $derived(
    policiesQuery.data?.server?.supportsCallPolicy === false
      ? rows.filter((row) => row.field !== 'directCalls' && row.field !== 'roomCalls')
      : rows
  );
  const loadError = $derived(policiesQuery.error ? errorMessage(policiesQuery.error) : null);

  function policy(scope: NotificationPolicyScope): ScopedNotificationPolicy | undefined {
    return policiesQuery.data?.[notificationPolicyScopeKey(scope)];
  }

  function cellKey(scope: NotificationPolicyScope, field: NotificationPolicyField): string {
    return `${notificationPolicyScopeKey(scope)}::${field}`;
  }

  /** Save one cell, then read all visible scopes to refresh inherited values. */
  async function update(
    scope: NotificationPolicyScope,
    field: NotificationPolicyField,
    value: NotificationPolicyPatch[NotificationPolicyField]
  ): Promise<void> {
    const key = cellKey(scope, field);
    if (pendingCells.has(key)) return;
    const connection = serverScope.connection;
    const generation = privacyGeneration;
    const queryRoot = settingsQueryKeys.notificationPoliciesRoot(serverScope);
    const isCurrent = () => generation === privacyGeneration && serverScope.isCurrent();

    pendingCells.add(key);
    saveError = null;
    try {
      const updated = await connection
        .getAPI(createNotificationAPI)
        .updateScopedNotificationPolicy(scope, { [field]: value });
      if (!isCurrent()) return;
      // An older read cannot replace the updated cell or its inherited values.
      await queryClient.cancelQueries({ queryKey: queryRoot });
      if (!isCurrent()) return;
      queryClient.setQueriesData<Record<string, ScopedNotificationPolicy>>(
        { queryKey: queryRoot },
        (current) =>
          current ? { ...current, [notificationPolicyScopeKey(updated.scope)]: updated } : current
      );
      await queryClient.invalidateQueries(
        { queryKey: queryRoot, refetchType: 'active' },
        { cancelRefetch: false }
      );
    } catch (error) {
      if (isCurrent()) saveError = errorMessage(error);
    } finally {
      if (generation === privacyGeneration) pendingCells.delete(key);
    }
  }

  function columnClass(column: NotificationPolicyColumn): string {
    if (column.kind === 'server') return 'bg-surface-emphasized/40';
    if (column.kind === 'roomGroup') return 'bg-surface-emphasized/20';
    return '';
  }

  function notApplicableLabel(row: NotificationPolicyRow, column: NotificationPolicyColumn) {
    return m('settings.notifications.policy.not_applicable_cell_aria', {
      cause: row.label,
      scope: column.label
    });
  }
</script>

<Panel
  title={m('settings.notifications.policy.title')}
  subtitle={m('settings.notifications.policy.description')}
  icon="iconify icon-[uil--table]"
  noPadding
>
  {#snippet actions()}
    <div class="w-48 sm:w-64">
      <ShortcutTextInput
        id="notification-scope-filter"
        testid="notification-scope-filter"
        label={m('settings.notifications.policy.filter_label')}
        labelHidden
        shortcutKey="/"
        placeholder={m('settings.notifications.policy.filter_placeholder')}
        leadingIcon="iconify icon-[uil--search]"
        autocomplete="off"
        bind:value={scopeFilter}
      />
    </div>
  {/snippet}

  <div
    class="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-border bg-surface/50 px-4 py-2 text-xs text-muted"
    aria-label={m('settings.notifications.policy.legend')}
  >
    {#each [NotificationDeliveryMode.OFF, NotificationDeliveryMode.UNREAD_BADGE, NotificationDeliveryMode.IN_APP_NOTIFICATION, NotificationDeliveryMode.PUSH_NOTIFICATION] as mode (mode)}
      {@const presentation = notificationDeliveryModePresentation(mode)}
      <span class="inline-flex items-center gap-1.5">
        {#if presentation.icon === null}
          <span class="inline-flex h-5 w-5 shrink-0 items-center justify-center" aria-hidden="true">
            <UnreadDot color="neutral" />
          </span>
        {:else}
          <span
            class={['iconify h-5 w-5 shrink-0', presentation.icon, presentation.legendClass]}
            aria-hidden="true"
          ></span>
        {/if}
        {notificationDeliveryModeLabel(mode)}
        {#if mode === NotificationDeliveryMode.UNREAD_BADGE}
          <HelpTooltip
            label={`${m('ui.tooltip.more_information')}: ${notificationDeliveryModeLabel(mode)}`}
          >
            {m('settings.notifications.policy.delivery_mode.badge_hint')}
          </HelpTooltip>
        {/if}
      </span>
    {/each}
  </div>

  {#if loadError || saveError}
    <div class="px-4 pt-3">
      <Hint tone="danger">
        {saveError
          ? m('settings.notifications.policy.save_failed')
          : m('settings.notifications.policy.load_failed')}: {saveError ?? loadError}
      </Hint>
    </div>
  {/if}

  <MatrixTable
    rows={visibleRows}
    {columns}
    getRowKey={(row) => row.field}
    getColumnKey={(column) => column.key}
    emptyMessage={m('settings.notifications.policy.no_filter_matches')}
    {columnClass}
    columnAttributes={(column) => ({ 'data-notification-scope': column.key })}
    cellAttributes={(row, column) => ({
      'data-notification-scope': column.key,
      'data-notification-field': row.field
    })}
    isCellInteractive={(row, column) =>
      notificationPolicyCellApplicable(row.field, column) &&
      Boolean(policy(column.scope)) &&
      !pendingCells.has(cellKey(column.scope, row.field))}
    spacerTestId="notification-matrix-spacer"
  >
    {#snippet leadingHeader()}
      {m('settings.notifications.policy.reason.activity')}
    {/snippet}
    {#snippet columnHeader(column, highlighted)}
      <span
        class={[
          column.kind === 'server' ? 'font-semibold' : '',
          highlighted ? 'text-action' : column.kind === 'roomGroup' ? 'text-text' : 'text-muted'
        ]}
        title={column.label}
      >
        {#if column.roomFormat === RoomFormat.CALL || column.isConversation}
          <RoomName
            name={column.label}
            format={column.roomFormat}
            isConversation={column.isConversation}
            truncate
          />
        {:else}
          {column.displayLabel}
        {/if}
      </span>
    {/snippet}
    {#snippet rowHeader(row, highlighted)}
      <div class="flex items-center gap-2">
        <HelpTooltip label={`${m('ui.tooltip.more_information')}: ${row.label}`}>
          {row.hint}
        </HelpTooltip>
        <span class={['text-sm', highlighted ? 'text-action' : '']}>{row.label}</span>
      </div>
    {/snippet}
    {#snippet cell(row, column)}
      {@const applicable = notificationPolicyCellApplicable(row.field, column)}
      {#if !applicable}
        {@const label = notApplicableLabel(row, column)}
        <MatrixCellButton
          applicable={false}
          icon=""
          ariaLabel={label}
          onActivate={() => undefined}
        />
      {:else if policy(column.scope)}
        {@const currentPolicy = policy(column.scope)!}
        <NotificationPolicyCell
          field={row.field}
          causeLabel={row.label}
          scope={column.scope}
          scopeLabel={column.label}
          override={currentPolicy.overrides[row.field]}
          effective={currentPolicy.effective[row.field]}
          loading={pendingCells.has(cellKey(column.scope, row.field))}
          onChange={(next) => void update(column.scope, row.field, next)}
        />
      {:else}
        <span
          class="inline-flex h-10 w-10 items-center justify-center"
          role={policiesQuery.isPending ? 'status' : undefined}
        >
          {#if policiesQuery.isPending}
            <span class="iconify icon-[uil--spinner] animate-spin text-muted" aria-hidden="true"
            ></span>
            <span class="sr-only">{m('common.loading')}</span>
          {:else}
            <span class="text-muted/30" aria-hidden="true">—</span>
          {/if}
        </span>
      {/if}
    {/snippet}
  </MatrixTable>
</Panel>
