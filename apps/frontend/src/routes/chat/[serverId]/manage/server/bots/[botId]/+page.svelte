<!--
@component

Overview section of a bot: its ID, owner, public profile, and avatar, with the
owner reassignment, deactivation, and deletion actions.
-->
<script lang="ts">
  import { errorMessage, toastError } from '$lib/utils/errorMessage';
  import AccountName from '$lib/components/users/AccountName.svelte';
  import { accountNameToken } from '@chatto/client/timeline/accountName';
  import AccountNameTokens from '$lib/components/users/AccountNameTokens.svelte';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import { createBotAPI } from '@chatto/client/api/bots';
  import {
    createUserAPI,
    type UpdateUserProfileInput,
    type UserSummary
  } from '@chatto/client/api/users';
  import {
    ConfirmDialog,
    CopyId,
    DetailItem,
    DetailList,
    FormDialog,
    Hint,
    LoadingDots,
    Panel
  } from '$lib/ui';
  import BotProfileSection from '$lib/components/bots/BotProfileSection.svelte';
  import UnsavedChangesGuard from '$lib/components/UnsavedChangesGuard.svelte';
  import AvatarEditor from '$lib/components/users/AvatarEditor.svelte';
  import UserCombobox from '$lib/components/users/UserCombobox.svelte';
  import UserIdentity from '$lib/components/users/UserIdentity.svelte';
  import { m } from '$lib/i18n/messages';
  import { serverIdToSegment } from '$lib/navigation';
  import { createQuery, queryClient } from '$lib/query/client';
  import { adminQueryKeys } from '$lib/query/admin';
  import { settingsQueryKeys } from '$lib/query/settings';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { Button } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { startsLoginCooldown } from '$lib/validation';
  import { createAdminUserManagementAPI, type AdminMemberDetails } from '$lib/api/adminUsers';
  import { useBotDetail } from './botDetailContext';

  const serverScope = useServerScope();
  const detail = useBotDetail();
  const bot = $derived(detail.bot);
  const canManageAccounts = $derived(serverScope.store.permissions.canAdminManageAccounts);
  const canReassignOwner = $derived(serverScope.store.permissions.canManageBots);

  // The server decides whether the viewer may deactivate this bot. Older
  // servers refuse bots, so the admin member read is the only reliable signal.
  const memberQuery = createQuery(() => {
    const connection = serverScope.connection;
    const botId = detail.botId;
    return {
      queryKey: adminQueryKeys.member(serverScope, botId),
      queryFn: ({ signal }) =>
        connection.getAPI(createAdminUserManagementAPI).getMember(botId, { signal }),
      enabled:
        !!botId &&
        serverScope.store.permissions.canAdminViewUsers &&
        serverScope.store.permissions.canAdminManageAccounts
    };
  });
  const canChangeDeactivation = $derived(
    memberQuery.data?.member?.viewerCanChangeDeactivation === true
  );

  const ownerQuery = createQuery(() => {
    const connection = serverScope.connection;
    const ownerUserId = bot?.ownerUserId ?? '';
    return {
      queryKey: [...settingsQueryKeys.bot(serverScope, detail.botId), 'owner', ownerUserId],
      queryFn: () => connection.getAPI(createUserAPI).batchGetUsers([ownerUserId]),
      enabled: !!ownerUserId
    };
  });
  const owner = $derived(ownerQuery.data?.[0] ?? null);

  let profileSection = $state<BotProfileSection>();
  let deactivationVisible = $state(false);
  let deactivationLoading = $state(false);
  let deleteVisible = $state(false);
  let deleteLoading = $state(false);
  let reassignVisible = $state(false);
  let reassignOwnerUserId = $state('');
  let reassignOwnerText = $state('');
  let reassignLoading = $state(false);
  let reassignError = $state<string | null>(null);

  function botAPI() {
    return serverScope.connection.getAPI(createBotAPI);
  }

  function userAPI() {
    return serverScope.connection.getAPI(createUserAPI);
  }

  async function updateProfile(input: UpdateUserProfileInput): Promise<UserSummary | null> {
    if (!bot) return null;
    const mutationTarget = detail.botId;
    // Account managers bypass the cooldown; other renames start a new one.
    const startedCooldown =
      input.login !== undefined &&
      !canManageAccounts &&
      startsLoginCooldown(bot.login, input.login);
    const updated = await userAPI().updateUserProfile(bot.id, input);
    if (!detail.isCurrentTarget(mutationTarget) || !bot) return null;
    detail.cacheBot({
      ...bot,
      login: updated.login,
      displayName: updated.displayName,
      bio: updated.bio ?? null,
      lastLoginChange: startedCooldown ? new Date() : bot.lastLoginChange
    });
    return updated;
  }

  async function uploadAvatar(file: File): Promise<boolean> {
    if (!bot) return false;
    const mutationTarget = detail.botId;
    const updated = await userAPI().uploadAvatar(bot.id, file);
    if (!detail.isCurrentTarget(mutationTarget) || !bot) return false;
    detail.cacheBot({ ...bot, avatarUrl: updated.avatarUrl });
    return true;
  }

  async function deleteAvatar(): Promise<boolean> {
    if (!bot) return false;
    const mutationTarget = detail.botId;
    const updated = await userAPI().deleteAvatar(bot.id);
    if (!detail.isCurrentTarget(mutationTarget) || !bot) return false;
    detail.cacheBot({ ...bot, avatarUrl: updated.avatarUrl });
    return true;
  }

  function openReassignOwner() {
    reassignOwnerUserId = '';
    reassignOwnerText = '';
    reassignError = null;
    reassignVisible = true;
  }

  async function reassignOwner() {
    if (!bot || !canReassignOwner || reassignOwnerUserId === bot.ownerUserId) return;
    const mutationTarget = detail.botId;
    reassignLoading = true;
    reassignError = null;
    try {
      const reassigned = await botAPI().reassignBotOwner(bot.id, reassignOwnerUserId);
      if (!detail.isCurrentTarget(mutationTarget)) return;
      detail.cacheBot(reassigned);
      void queryClient.invalidateQueries({
        queryKey: adminQueryKeys.userPermissions(serverScope, bot.id),
        exact: true
      });
      reassignVisible = false;
      toast.success(m('settings.bots.owner_reassigned'));
    } catch (error) {
      if (!detail.isCurrentTarget(mutationTarget)) return;
      reassignError = errorMessage(error, m('settings.bots.owner_reassign_failed'));
    } finally {
      if (detail.isCurrentTarget(mutationTarget)) reassignLoading = false;
    }
  }

  async function changeDeactivation() {
    if (!bot || !canChangeDeactivation) return;
    const mutationTarget = detail.botId;
    const memberKey = adminQueryKeys.member(serverScope, bot.id);
    deactivationLoading = true;
    try {
      const updated = await serverScope.connection
        .getAPI(createAdminUserManagementAPI)
        .setUserDeactivated(bot.id, !bot.deactivated);
      queryClient.setQueryData<AdminMemberDetails>(memberKey, (current) =>
        current ? { ...current, member: updated } : current
      );
      void queryClient.invalidateQueries({ queryKey: adminQueryKeys.membersRoot(serverScope) });
      if (!detail.isCurrentTarget(mutationTarget) || !bot) return;
      detail.cacheBot({ ...bot, deactivated: updated.deactivated === true });
      deactivationVisible = false;
    } catch (error) {
      if (detail.isCurrentTarget(mutationTarget)) {
        toastError(error, m('admin.members.deactivation_failed'));
      }
    } finally {
      if (detail.isCurrentTarget(mutationTarget)) deactivationLoading = false;
    }
  }

  async function deleteBot() {
    if (!bot) return;
    const mutationTarget = detail.botId;
    deleteLoading = true;
    try {
      await botAPI().deleteBot(bot.id);
      if (!detail.isCurrentTarget(mutationTarget)) return;
      queryClient.removeQueries({
        queryKey: settingsQueryKeys.bot(serverScope, bot.id),
        exact: true
      });
      detail.refreshBot();
      toast.success(m('settings.bots.deleted'));
      await goto(
        resolve('/chat/[serverId]/manage/server/bots', {
          serverId: serverIdToSegment(serverScope.serverId)
        })
      );
    } catch (error) {
      if (detail.isCurrentTarget(mutationTarget)) {
        toastError(error, m('settings.bots.delete_failed'));
      }
    } finally {
      if (detail.isCurrentTarget(mutationTarget)) deleteLoading = false;
    }
  }
</script>

{#snippet botName()}<AccountName
    name={bot?.displayName ?? m('settings.bots.title')}
    identity={bot ? { isBot: true } : undefined}
  />{/snippet}

<!-- Deletion leaves this page. Unsaved edits of the deleted bot must not stop it. -->
<UnsavedChangesGuard
  enabled={detail.canEditIdentity && !deleteLoading}
  hasChanges={() => profileSection?.hasChanges()}
/>

{#if bot}
  <Panel topEdge="text" title={bot.displayName} titleContent={botName} subtitle={`@${bot.login}`}>
    {#snippet actions()}
      {#if canReassignOwner}
        <Button size="sm" variant="secondary" onclick={openReassignOwner}>
          <span class="iconify icon-[uil--exchange]" aria-hidden="true"></span>
          {m('settings.bots.reassign_owner')}
        </Button>
      {/if}
      {#if canChangeDeactivation}
        <Button size="sm" variant="secondary" onclick={() => (deactivationVisible = true)}>
          <span
            class={[
              'iconify',
              bot.deactivated ? 'icon-[uil--play-circle]' : 'icon-[uil--pause-circle]'
            ]}
            aria-hidden="true"
          ></span>
          {bot.deactivated ? m('admin.members.reactivate') : m('admin.members.deactivate')}
        </Button>
      {/if}
      {#if detail.canOperateBot}
        <Button size="sm" variant="danger-secondary" onclick={() => (deleteVisible = true)}>
          <span class="iconify icon-[uil--trash]" aria-hidden="true"></span>
          {m('common.delete')}
        </Button>
      {/if}
    {/snippet}
    <DetailList layout="stacked">
      <DetailItem label={m('common.user_id')}><CopyId value={bot.id} /></DetailItem>
      <DetailItem label={m('settings.bots.owner')}>
        {#if owner}
          <UserIdentity user={{ ...owner, presenceStatus: PresenceStatus.OFFLINE }} />
        {:else if ownerQuery.isPending}
          <LoadingDots class="h-5 w-28" />
        {:else}
          <span class="text-muted">{m('common.unknown')}</span>
        {/if}
      </DetailItem>
    </DetailList>
  </Panel>

  {#if detail.canEditIdentity}
    {#key detail.botId}
      <BotProfileSection
        bind:this={profileSection}
        {bot}
        canBypassLoginCooldown={canManageAccounts}
        onsave={updateProfile}
      />
      <AvatarEditor
        user={{ ...bot, isBot: true }}
        onupload={uploadAvatar}
        ondelete={deleteAvatar}
      />
    {/key}
  {/if}
{:else if detail.isPending}
  <LoadingDots class="h-40 w-full" />
{/if}

<FormDialog
  bind:visible={reassignVisible}
  title={m('settings.bots.reassign_owner')}
  size="sm"
  submitLabel={m('settings.bots.reassign_owner')}
  loading={reassignLoading}
  disabled={!reassignOwnerUserId || reassignOwnerUserId === bot?.ownerUserId}
  error={reassignError}
  onsubmit={reassignOwner}
  onclose={() => (reassignVisible = false)}
>
  <Hint tone="warning">{m('settings.bots.reassign_owner_warning')}</Hint>
  <UserCombobox
    id="reassign-bot-owner"
    label={m('settings.bots.owner')}
    placeholder={m('common.user_search_placeholder')}
    humanOnly
    allowFreeform={false}
    bind:value={reassignOwnerUserId}
    bind:text={reassignOwnerText}
  />
</FormDialog>

<ConfirmDialog
  bind:visible={deactivationVisible}
  title={bot?.deactivated ? m('admin.members.reactivate') : m('admin.members.deactivate')}
  actionLabel={bot?.deactivated ? m('admin.members.reactivate') : m('admin.members.deactivate')}
  tone="warning"
  loading={deactivationLoading}
  onconfirm={changeDeactivation}
  onclose={() => {
    if (!deactivationLoading) deactivationVisible = false;
  }}
>
  {bot?.deactivated
    ? m('admin.members.bot_deactivated_description')
    : m('admin.members.bot_deactivate_description')}
</ConfirmDialog>

<ConfirmDialog
  bind:visible={deleteVisible}
  title={m('settings.bots.delete_title')}
  actionLabel={m('settings.bots.delete_title')}
  actionIcon="iconify icon-[uil--trash-alt]"
  loading={deleteLoading}
  onconfirm={deleteBot}
  onclose={() => (deleteVisible = false)}
>
  <AccountNameTokens
    text={m('settings.bots.delete_warning', { name: bot ? accountNameToken(0) : '' })}
    accounts={bot ? [{ name: bot.displayName, identity: { isBot: true } }] : []}
  />
</ConfirmDialog>
