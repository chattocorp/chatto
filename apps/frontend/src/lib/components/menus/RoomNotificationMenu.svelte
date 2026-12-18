<!--
@component
Room-local delivery choices. The sidebar supplies a back action.
The header opens the choices directly. Both keep the same popover or sheet.
-->
<script lang="ts">
  import { onDestroy } from 'svelte';
  import { resolve } from '$app/paths';
  import { serverIdToSegment } from '$lib/navigation';
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import type { RoomsListGroup, RoomsListItem } from '$lib/state/server/navigation';
  import { getLiveDisplayName } from '$lib/state/userProfiles.svelte';
  import { roomListName } from '$lib/render/roomName';
  import {
    Hint,
    LoadingDots,
    MenuItem,
    MenuSection,
    UnreadDot,
    menuKeyboard,
    useMenuContext
  } from '$lib/ui';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { registerQueryCacheRemovalListener } from '$lib/query/cacheRegistry';
  import {
    createNotificationPoliciesQuery,
    saveNotificationPolicy
  } from '$lib/query/notificationPolicies';
  import { notificationDeliveryModeLabel } from '../settings/notificationDeliveryModePresentation';
  import { RoomKind } from '@chatto/client/api/roomDirectory';
  import {
    notificationPolicyScopeKey,
    type NotificationPolicyScope
  } from '@chatto/client/api/notifications';
  import {
    messagePolicySource,
    notificationPreset,
    notificationPresetPatch,
    notificationPresets,
    type NotificationPreset
  } from '@chatto/client/api/notificationPresets';

  let {
    room,
    group,
    onClose,
    onBack
  }: {
    room: RoomsListItem;
    group?: RoomsListGroup;
    onClose: () => void;
    onBack?: () => void;
  } = $props();
  const scope = useServerScope();
  const host = useMenuContext();
  const name = $derived(roomListName(room, scope.store.projectionViewerId, getLiveDisplayName));
  const root = $derived(
    room.type === RoomKind.DM || room.isConversation ? 'directMessages' : 'roomMessages'
  );
  const roomScope = $derived({ kind: 'room' as const, id: room.id });
  const groupScope = $derived(group ? { kind: 'roomGroup' as const, id: group.id } : null);
  const policies = createNotificationPoliciesQuery(scope, (): NotificationPolicyScope[] => [
    { kind: 'server' },
    ...(groupScope ? [groupScope] : []),
    roomScope
  ]);
  const policy = $derived(policies.data?.[notificationPolicyScopeKey(roomScope)]);
  const parent = $derived(
    groupScope ? policies.data?.[notificationPolicyScopeKey(groupScope)] : policies.data?.server
  );
  const current = $derived(policy && notificationPreset(root, policy.overrides));
  const inherited = $derived(parent && notificationPreset(root, parent.effective));
  const source = $derived(messagePolicySource(root, groupScope ? parent : undefined));
  const sourceLabel = $derived(
    source === 'mixed'
      ? m('settings.notifications.quick.mixed')
      : source === 'group' && group
        ? m('settings.notifications.quick.group', { group: group.name })
        : m('settings.notifications.quick.server')
  );
  const details = $derived(
    resolve('/chat/[serverId]/settings/notifications', {
      serverId: serverIdToSegment(scope.serverId)
    }) +
      '?room=' +
      encodeURIComponent(room.id) +
      '#notification-policy'
  );
  const labels = $derived({
    inherit: m('settings.notifications.quick.inherit'),
    all: m('settings.notifications.quick.all'),
    mentions: m('settings.notifications.quick.mentions'),
    dot: m('settings.notifications.quick.dot'),
    off: m('settings.notifications.policy.delivery_mode.off'),
    custom: m('settings.notifications.quick.custom')
  });
  const icons = {
    inherit: 'icon-[uil--layer-group]',
    all: 'icon-[uil--mobile-android-alt]',
    mentions: 'icon-[uil--at]',
    dot: undefined,
    off: 'icon-[uil--bell-slash]'
  };
  const defaultLabel = $derived.by(() => {
    if (!parent || !inherited) return '';
    return inherited === 'custom'
      ? m('settings.notifications.quick.default_mode', {
          mode: notificationDeliveryModeLabel(parent.effective[root]),
          source: sourceLabel
        })
      : m('settings.notifications.quick.default_preset', {
          preset: labels[inherited],
          source: sourceLabel
        });
  });
  let confirming = $state<NotificationPreset | null>(null);
  let pending = $state<NotificationPreset | null>(null);
  let failure = $state<string | null>(null);
  let active = true;
  const unsubscribe = registerQueryCacheRemovalListener((id) => {
    if (id !== scope.serverId || !active) return;
    active = false;
    onClose();
  });
  onDestroy(() => {
    active = false;
    unsubscribe();
  });

  async function choose(next: NotificationPreset) {
    if (pending || !current || policies.isFetching || policies.error) return;
    if (current === next) return onClose();
    if (current === 'custom' && confirming !== next) {
      confirming = next;
      return;
    }
    const isCurrent = () => active && scope.isCurrent();
    failure = null;
    pending = next;
    try {
      await saveNotificationPolicy(
        scope,
        roomScope,
        notificationPresetPatch(root, next),
        isCurrent
      );
      if (isCurrent()) onClose();
    } catch (error) {
      if (isCurrent())
        failure = errorMessage(error, m('settings.notifications.policy.save_failed'));
    } finally {
      if (isCurrent()) pending = null;
    }
  }
</script>

{#key confirming}
  <div
    class={[
      'flex max-w-full flex-col gap-1 wrap-anywhere',
      host.presentation() === 'sheet' ? 'w-full' : 'w-64'
    ]}
    role={onBack && host.containerRole() !== 'menu' ? 'menu' : 'group'}
    aria-label={m('settings.notifications.quick.change') + ' · ' + name}
    {@attach current || policies.error ? menuKeyboard : undefined}
  >
    {#if onBack}
      <MenuSection>
        <MenuItem
          role="menuitem"
          icon="icon-[uil--arrow-left]"
          mirrorIconInRtl
          ariaLabel={m('common.back')}
          onclick={onBack}
          disabled={!!pending}
        >
          <span class="block truncate">{name}</span>
        </MenuItem>
      </MenuSection>
    {/if}
    {#if policies.error || (!policies.isPending && (!current || !parent))}
      <MenuSection>
        <Hint tone="danger">{m('settings.notifications.policy.load_failed')}</Hint>
        <MenuItem
          role="menuitem"
          icon="icon-[uil--redo]"
          mirrorIconInRtl
          onclick={() => policies.refetch()}>{m('common.retry')}</MenuItem
        >
      </MenuSection>
    {:else if !current}
      <LoadingDots class="h-24" />
    {:else if confirming}
      <MenuSection>
        <p class="px-2 py-1">
          {m('settings.notifications.quick.confirm', { preset: labels[confirming] })}
        </p>
        <MenuItem
          role="menuitem"
          disabled={!!pending}
          onclick={() => {
            confirming = null;
            failure = null;
          }}>{m('common.cancel')}</MenuItem
        >
        <MenuItem
          role="menuitem"
          busy={!!pending}
          icon="icon-[uil--check]"
          onclick={() => confirming && choose(confirming)}
          >{m('settings.notifications.quick.replace')}</MenuItem
        >
      </MenuSection>
    {:else}
      <MenuSection ariaLabel={m('settings.notifications.quick.messages')}>
        {#each notificationPresets as option (option)}
          <MenuItem
            icon={icons[option]}
            role="menuitemradio"
            checked={current === option}
            selected={current === option}
            disabled={pending ? pending !== option : policies.isFetching}
            title={option === 'inherit'
              ? defaultLabel
              : option === 'mentions'
                ? m('settings.notifications.quick.otherwise')
                : undefined}
            busy={pending === option}
            onclick={() => choose(option)}
          >
            {#snippet leading()}<UnreadDot
                color={current === option ? 'action' : 'neutral'}
              />{/snippet}
            <span class={{ 'font-semibold': current === option }}>{labels[option]}</span>
            {#snippet trailing()}
              {#if current === option}<span
                  aria-hidden="true"
                  class="iconify icon-[uil--check] text-xl text-action"
                ></span>{/if}
            {/snippet}
          </MenuItem>
        {/each}
      </MenuSection>
      <MenuSection>
        <MenuItem
          role="menuitem"
          icon="icon-[uil--sliders-v]"
          href={details}
          selected={current === 'custom'}
          title={current === 'custom' ? labels.custom : undefined}
          disabled={!!pending}
          onclick={onClose}
        >
          {m('settings.notifications.quick.details')}
          {#snippet trailing()}
            {#if current === 'custom'}
              <span aria-hidden="true" class="iconify icon-[uil--check] text-xl text-action"></span>
            {/if}
          {/snippet}
        </MenuItem>
      </MenuSection>
    {/if}
    {#if failure}<div role="alert"><Hint tone="danger">{failure}</Hint></div>{/if}
  </div>
{/key}
