<script lang="ts">
  import { createApiKeyAPI } from '@chatto/client/api/api-keys';
  import { Code, ConnectError } from '@connectrpc/connect';
  import ShowOnceCredentialDialog from '$lib/components/bots/ShowOnceCredentialDialog.svelte';
  import { m } from '$lib/i18n/messages';
  import { getLocale } from '$lib/i18n/runtime';
  import { createQuery } from '$lib/query/client';
  import { settingsQueryKeys } from '$lib/query/settings';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { ConfirmDialog, DetailItem, DetailList, FormDialog, Hint, Panel } from '$lib/ui';
  import { Button, Checkbox, FormError, TextInput } from '$lib/ui/form';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { formatDateTime, timeFormatSettingsFor } from '$lib/utils/formatTime';

  let { userId }: { userId: string } = $props();
  const scope = useServerScope();
  const api = () => scope.connection.getAPI(createApiKeyAPI);
  const query = createQuery(() => {
    const id = userId;
    return {
      queryKey: settingsQueryKeys.personalApiKeys(scope, id),
      queryFn: () => api().listApiKeys({ expectedUserId: id }),
      refetchOnMount: 'always' as const,
      gcTime: 0
    };
  });
  const keys = $derived(query.data?.keys ?? []);
  const settings = $derived(timeFormatSettingsFor(scope.store.currentUser.user?.settings));
  const date = (value?: Date) => (value ? formatDateTime(value, settings, getLocale()) : '—');
  let creating = $state(false);
  let issued = $state(false);
  let secret = $state('');
  let name = $state('');
  let password = $state('');
  let expiry = $state('');
  let selected = $state<string[]>([]);
  let revoke = $state<{ id: string; name: string }>();
  let busy = $state(false);
  let failure = $state('');
  const valid = $derived(
    !!name.trim() && (expiry ? Number.isFinite(Date.parse(expiry)) : selected.length === 0)
  );
  function close() {
    creating = false;
    revoke = undefined;
    password = '';
    name = '';
    expiry = '';
    selected = [];
    failure = '';
  }
  async function create() {
    if (busy || !valid) return;
    busy = true;
    failure = '';
    try {
      const value = await api().createApiKey({
        expectedUserId: userId,
        name: name.trim(),
        expiresAt: expiry ? new Date(expiry) : undefined,
        protectedRoleNames: [...selected],
        currentPassword: password || undefined
      });
      if (!scope.isCurrent() || scope.store.accountId !== userId) return;
      close();
      secret = value;
      issued = true;
      void query.refetch();
    } catch (err) {
      failure =
        err instanceof ConnectError &&
        (err.code === Code.FailedPrecondition || err.code === Code.PermissionDenied)
          ? m('settings.account.keys.sign_in')
          : errorMessage(err, m('settings.bots.key_create_failed'));
    } finally {
      password = '';
      busy = false;
    }
  }
  async function remove() {
    if (!revoke || busy) return;
    busy = true;
    failure = '';
    try {
      await api().revokeApiKey({ expectedUserId: userId }, revoke.id);
      if (!scope.isCurrent() || scope.store.accountId !== userId) return;
      close();
      void query.refetch();
    } catch (err) {
      failure = errorMessage(err, m('settings.bots.key_revoke_failed'));
    } finally {
      busy = false;
    }
  }
</script>

<Panel title={m('settings.bots.key_title')} icon="iconify icon-[uil--key-skeleton]">
  <div class="grid gap-4">
    <Hint>{m('settings.account.keys.description')}</Hint>
    {#if query.error}
      <FormError error={errorMessage(query.error, m('common.error.generic'))} />
    {:else if query.isPending}
      <Hint>{m('common.loading')}</Hint>
    {:else}
      {#each keys as key (key.id)}
        <div class="grid gap-2 border-t border-border pt-3">
          <div class="flex items-center justify-between gap-2">
            <strong class="min-w-0 wrap-anywhere" dir="auto">{key.name}</strong>
            <Button size="sm" variant="danger-secondary" onclick={() => (revoke = key)}
              >{m('settings.bots.key_revoke')}</Button
            >
          </div>
          <DetailList>
            <DetailItem label={m('settings.bots.key_created_at')}>{date(key.createdAt)}</DetailItem>
            <DetailItem label={m('settings.bots.key_last_used')}
              >{key.lastUsedAt
                ? date(key.lastUsedAt)
                : key.noUseRecorded
                  ? m('settings.bots.key_no_use_recorded')
                  : m('settings.bots.key_last_used_unavailable')}</DetailItem
            >
            <DetailItem label={m('settings.account.keys.expires')}>{date(key.expiresAt)}</DetailItem
            >
            {#if key.roles.length}<DetailItem label={m('settings.account.keys.roles')}
                >{key.roles.join(', ')}</DetailItem
              >{/if}
          </DetailList>
        </div>
      {/each}
      {#if keys.length >= 20}<Hint>{m('settings.bots.key_limit_reached')}</Hint>
      {:else}
        <div>
          <Button size="sm" onclick={() => (creating = true)}
            >{m('settings.bots.key_create')}</Button
          >
        </div>
      {/if}
    {/if}
  </div>
</Panel>

<FormDialog
  bind:visible={creating}
  title={m('settings.bots.key_create')}
  submitIcon="iconify icon-[uil--plus]"
  submitLabel={m('settings.bots.key_create')}
  loading={busy}
  disabled={!valid}
  onsubmit={create}
  onclose={close}
>
  <TextInput
    id="personal-name"
    label={m('settings.bots.key_name')}
    maxlength={64}
    required
    bind:value={name}
  />
  <TextInput
    id="personal-expiry"
    type="datetime-local"
    label={m('settings.account.keys.expires')}
    required={selected.length > 0}
    bind:value={expiry}
  />
  {#if query.data?.roles.length}
    <fieldset class="grid gap-2">
      <legend>{m('settings.account.keys.roles')}</legend>
      <Hint>{m('settings.account.keys.description')}</Hint>
      {#each query.data.roles as role, i (role)}
        <Checkbox
          id={'personal-role-' + i}
          label={role}
          checked={selected.includes(role)}
          onCheckedChange={(checked) => {
            selected = checked ? [...selected, role] : selected.filter((r) => r !== role);
          }}
        />
      {/each}
    </fieldset>
  {/if}
  {#if scope.store.serverInfo.directLoginEnabled && scope.store.currentUser.user?.hasPassword}
    <TextInput
      id="personal-password"
      type="password"
      autocomplete="current-password"
      label={m('settings.account.password.current_label')}
      bind:value={password}
    />
  {/if}
  <FormError error={failure} />
</FormDialog>
<ShowOnceCredentialDialog
  bind:visible={issued}
  bind:value={secret}
  pending={busy}
  title={m('settings.bots.api_key_title')}
  warning={m('settings.bots.api_key_warning')}
  copiedMessage={m('settings.bots.key_copied')}
/>
<ConfirmDialog
  visible={!!revoke}
  title={m('settings.bots.key_revoke')}
  actionLabel={m('settings.bots.key_revoke')}
  loading={busy}
  onconfirm={remove}
  onclose={close}
>
  <strong dir="auto">{revoke?.name}</strong>
  <p>{m('settings.bots.key_revoke_warning')}</p>
  <FormError error={failure} />
</ConfirmDialog>
