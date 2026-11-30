<!-- @component Public bot permissions as a Section Card. The query refreshes
every 30 seconds while mounted and discards cached data when the profile closes. -->
<script lang="ts">
  import { createPermissionAPI } from '@chatto/client/api/permissions';
  import { createEffectivePermissionAPI } from '@chatto/client/api/effectivePermissions';
  import { m } from '$lib/i18n/messages';
  import { createQuery } from '$lib/query/client';
  import { serverSessionQueryRoot } from '$lib/query/keys';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { Button } from '$lib/ui/form';
  import { LoadingDots, SectionCard, SectionCardRow } from '$lib/ui';
  import {
    groupBotPermissions,
    compactEffectivePermissions,
    inactiveBotGrants,
    type BotPermissionGroup
  } from './botPermissionText';

  let {
    botId,
    botOwnerId,
    class: className
  }: {
    botId: string;
    botOwnerId?: string;
    /** Spacing supplied by the profile that owns this section. */
    class?: string;
  } = $props();
  const scope = useServerScope();
  const query = createQuery(() => ({
    queryKey: [...serverSessionQueryRoot(scope), 'bot-permissions', botId],
    queryFn: ({ signal }) =>
      scope.connection.getAPI(createEffectivePermissionAPI).listEffectivePermissions(botId, signal),
    refetchInterval: 30_000,
    gcTime: 0
  }));
  const active = $derived(groupBotPermissions(compactEffectivePermissions(query.data ?? [])));
  const canManage = $derived(
    !!scope.store?.projection.viewer?.user?.profile &&
      !scope.store.projection.viewer.user.profile.bot &&
      (scope.store.projection.viewer.user.profile.id === botOwnerId ||
        scope.store.permissions.canManageBots)
  );
  const configuration = createQuery(() => ({
    queryKey: [...serverSessionQueryRoot(scope), 'bot-permission-configuration', botId],
    enabled: canManage,
    queryFn: async ({ signal }) => {
      const api = scope.connection.getAPI(createPermissionAPI);
      const matrix = await api.getUserPermissionMatrix(botId, { signal });
      if (!matrix) throw new Error('Missing bot permission configuration');
      return matrix;
    },
    refetchInterval: 30_000,
    gcTime: 0
  }));
  const inactive = $derived(
    canManage && !configuration.isError && configuration.data
      ? groupBotPermissions(inactiveBotGrants(configuration.data), true)
      : []
  );
</script>

{#snippet permissionGroups(groups: BotPermissionGroup[])}
  {#each groups as group, index (group.id)}
    <SectionCardRow icon={group.icon} class={index > 0 ? 'mt-3' : undefined}>
      <h4 class="font-medium break-words"><bdi>{group.label}</bdi></h4>
    </SectionCardRow>
    <!-- Check marks share the scope icon column, so each action keeps the full text width. -->
    <div role="list" class="col-span-2 grid grid-cols-subgrid gap-y-2 text-muted">
      {#each group.actions as action (action.id)}
        <SectionCardRow icon="icon-[uil--check]" role="listitem">
          <span class="break-words">{action.text}</span>
        </SectionCardRow>
      {/each}
    </div>
  {/each}
{/snippet}

<SectionCard
  title={m('chat.profile.permissions.title')}
  class={className}
  data-testid="bot-permissions"
>
  {#if query.isError}
    <div class="col-span-2 space-y-3">
      <p role="alert" class="text-muted">{m('chat.profile.permissions.error')}</p>
      <Button variant="secondary" onclick={() => query.refetch()}>{m('common.retry')}</Button>
    </div>
  {:else if query.isPending}
    <LoadingDots class="col-span-2 h-24 w-full" />
  {:else}
    {#if active.length > 0}
      {@render permissionGroups(active)}
    {:else}
      <p class="col-span-2 text-muted">{m('chat.profile.permissions.empty')}</p>
    {/if}
    {#if inactive.length > 0 || (canManage && configuration.isError)}
      <details class="col-span-2 mt-3 space-y-3 text-muted">
        <summary class="cursor-pointer font-medium"
          >{m('chat.profile.permissions.inactive_title')}</summary
        >
        <p>{m('chat.profile.permissions.inactive_note')}</p>
        {#if configuration.isError}
          <p role="alert">{m('chat.profile.permissions.error')}</p>
          <Button variant="secondary" onclick={() => configuration.refetch()}
            >{m('common.retry')}</Button
          >
        {:else}
          <div class="section-card-grid">{@render permissionGroups(inactive)}</div>
        {/if}
      </details>
    {/if}
  {/if}
</SectionCard>
