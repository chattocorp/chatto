<!--
@component
Explains one permission: its summary, detailed help, the levels where it can be
set and its inclusion relationships. `Dialog`
opens it as a bottom sheet in narrow touch windows. Related permissions are
buttons that switch the dialog to that permission.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { DetailItem, DetailList, Dialog } from '$lib/ui';
  import { Button } from '$lib/ui/form';
  import {
    getIncludingPermissions,
    getPermissionCategory,
    getPermissionCategoryLabel,
    getPermissionDescription,
    PERMISSION_METADATA,
    type PermissionScope
  } from '$lib/permissions';

  let {
    scopedRoles = false,
    visible = $bindable(false),
    permission = $bindable(null),
    permissions
  }: {
    scopedRoles?: boolean;
    visible?: boolean;
    /** Permission to explain. Keep it set while the dialog closes. */
    permission?: string | null;
    /** Permissions the server can configure here. Limits the related permissions shown. */
    permissions: readonly string[];
  } = $props();

  const SCOPE_LABELS: Record<PermissionScope, () => string> = {
    server: () => m('rbac.permissions.level_server'),
    group: () => m('rbac.permissions.level_group'),
    room: () => m('rbac.permissions.level_room'),
    dm: () => m('rbac.permissions.level_dm')
  };

  const metadata = $derived(permission ? PERMISSION_METADATA[permission] : undefined);
  const includes = $derived(
    (metadata?.includes ?? []).filter((included) => permissions.includes(included))
  );
  const includedBy = $derived(permission ? getIncludingPermissions(permissions, permission) : []);
</script>

{#snippet related(ids: string[])}
  <ul class="flex flex-wrap gap-2">
    {#each ids as id (id)}
      <li>
        <button type="button" class="cursor-pointer link" onclick={() => (permission = id)}
          >{id}</button
        >
      </li>
    {/each}
  </ul>
{/snippet}

<Dialog bind:visible title={permission ?? ''} size="sm">
  {#if permission}
    <div class="flex flex-col gap-4" data-testid="permission-help">
      {#if metadata}
        <p class="font-medium">{getPermissionDescription(permission)}</p>
        {#if permission === 'role.assign' && scopedRoles}
          <p>{m('rbac.permission_help.role_assign_scoped')}</p>
          <p>{m('chat.role_scope.hint')}</p>
        {:else}
          <p>{metadata.help()}</p>
        {/if}
      {/if}
      <DetailList>
        <DetailItem label={m('rbac.permissions.help.category')}>
          {getPermissionCategoryLabel(getPermissionCategory(permission))}
        </DetailItem>
        {#if metadata}
          <DetailItem label={m('rbac.permissions.help.scopes')}>
            {metadata.scopes
              .filter((scope) => permission !== 'role.assign' || scopedRoles || scope === 'server')
              .map((scope) => SCOPE_LABELS[scope]())
              .join(', ')}
          </DetailItem>
        {/if}
        {#if includes.length > 0}
          <DetailItem label={m('rbac.permissions.help.includes')}>
            {@render related(includes)}
          </DetailItem>
        {/if}
        {#if includedBy.length > 0}
          <DetailItem label={m('rbac.permissions.help.included_by')}>
            {@render related(includedBy)}
          </DetailItem>
        {/if}
      </DetailList>
    </div>
  {/if}

  {#snippet primaryAction()}
    <Button defaultAction onclick={() => (visible = false)}>{m('common.got_it')}</Button>
  {/snippet}
</Dialog>
