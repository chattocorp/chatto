<!-- @component Role identity and settings. Edits stay local until the form submits. -->
<script lang="ts" module>
  import type { UpdateRoleInput } from '@chatto/client/api/roles';

  /** Changed settings of one role. */
  export type RoleSettingsPatch = Omit<UpdateRoleInput, 'name'>;
</script>

<script lang="ts">
  import type { Role } from '$lib/components/rbac';
  import { DraftField } from '$lib/components/settings/DraftField.svelte';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import { DetailItem, DetailList, Panel } from '$lib/ui';
  import { Button, Checkbox, TextArea, TextInput } from '$lib/ui/form';
  import { m } from '$lib/i18n/messages';

  let {
    role,
    showShieldSetting,
    onSave,
    onDelete
  }: {
    role: Role;
    showShieldSetting: boolean;
    /** Returns true after the accepted response, while the page still shows this role. */
    onSave: (patch: RoleSettingsPatch) => Promise<boolean>;
    onDelete: () => void;
  } = $props();

  // The parent keys this editor by role.
  const displayName = new DraftField(() => role.displayName);
  const description = new DraftField(() => role.description);
  const pingable = new DraftField(() => role.pingable);
  const requiresShieldMode = new DraftField(() => role.requiresShieldMode ?? false);
  const fields = { displayName, description, pingable, requiresShieldMode };
  let form = $state<SettingsForm>();

  const changed = $derived(Object.values(fields).some((field) => field.changed));
  /** The everyone role has no setting that can change. */
  const editable = $derived(role.name !== 'everyone');

  /** Reports unsaved settings to the page navigation guard. */
  export function hasChanges(): boolean {
    return form?.hasChanges() ?? changed;
  }

  function discard(): void {
    for (const field of Object.values(fields)) field.reset();
  }

  function save(): Promise<boolean> {
    const patch: RoleSettingsPatch = {};
    if (displayName.changed) patch.displayName = displayName.value;
    if (description.changed) patch.description = description.value;
    if (pingable.changed) patch.pingable = pingable.value;
    if (requiresShieldMode.changed) patch.requiresShieldMode = requiresShieldMode.value;
    return onSave(patch);
  }
</script>

{#snippet shieldSetting(disabled: boolean)}
  {#if showShieldSetting}
    <Checkbox
      id="requires-shield-mode"
      bind:checked={requiresShieldMode.value}
      label={m('rbac.role_form.require_shield')}
      {disabled}
    />
  {/if}
{/snippet}

<Panel
  topEdge={role.isSystem ? 'solid' : 'text'}
  title={m('admin.common.role_details')}
  icon="iconify icon-[uil--shield]"
>
  <div class="@container/role flex max-w-2xl min-w-0 flex-col gap-6">
    {#if role.isSystem}
      <div class="grid items-center gap-6 py-2 @min-[38rem]/role:grid-cols-[minmax(0,1fr)_14rem]">
        <div class="flex min-w-0 items-center gap-4 @min-[24rem]/role:gap-5">
          <div
            aria-hidden="true"
            class="relative flex size-14 shrink-0 items-center justify-center rounded-full bg-action/10 text-action @min-[24rem]/role:size-20"
          >
            <span
              aria-hidden="true"
              class={[
                'iconify text-3xl @min-[24rem]/role:text-4xl',
                role.name === 'everyone' ? 'icon-[uil--users-alt]' : 'icon-[uil--shield-check]'
              ]}
            ></span>
            <span
              class="absolute end-0 bottom-0 flex size-7 items-center justify-center rounded-full bg-background text-muted"
            >
              <span aria-hidden="true" class="iconify icon-[uil--lock-alt] text-base"></span>
            </span>
          </div>
          <div class="min-w-0 space-y-2">
            <h3 class="title-page">
              {role.displayName}
            </h3>
            {#if role.description}
              <p class="break-words text-muted">{role.description}</p>
            {/if}
          </div>
        </div>
        <div class="space-y-3">
          <DetailList>
            <DetailItem label={m('rbac.role_form.name')} mono>{role.name}</DetailItem>
          </DetailList>
          <p class="text-sm text-muted">{m('admin.permissions.system_metadata_locked')}</p>
        </div>
      </div>
    {:else}
      <div class="space-y-2">
        <DetailList>
          <DetailItem label={m('rbac.role_form.name')} mono>{role.name}</DetailItem>
        </DetailList>
        <p class="flex items-start gap-2 text-sm text-muted">
          <span aria-hidden="true" class="iconify mt-0.5 icon-[uil--lock-alt] shrink-0"></span>
          {m('rbac.role_form.name_locked')}
        </p>
      </div>
    {/if}

    {#if editable}
      <SettingsForm bind:this={form} {changed} onSave={save} onDiscard={discard}>
        {#snippet children(saving: boolean)}
          {#if !role.isSystem}
            <TextInput
              id="displayName"
              testid="role-form-display-name"
              label={m('rbac.role_form.display_name')}
              bind:value={displayName.value}
              disabled={saving}
            />
            <TextArea
              id="description"
              testid="role-form-description"
              label={m('rbac.role_form.description')}
              bind:value={description.value}
              disabled={saving}
            />
          {/if}
          {@render shieldSetting(saving || role.name === 'owner')}
          <Checkbox
            id="pingable"
            bind:checked={pingable.value}
            label={m('rbac.role_form.pingable')}
            description={m('rbac.role_form.pingable_description')}
            disabled={saving}
          />
        {/snippet}
      </SettingsForm>
    {:else}
      {@render shieldSetting(true)}
      <div
        class="flex flex-col items-start gap-3 surface-box p-4 @min-[24rem]/role:flex-row @min-[24rem]/role:items-center @min-[24rem]/role:gap-5"
      >
        <span aria-hidden="true" class="shrink-0 text-base font-semibold tracking-tight text-action"
          >@all</span
        >
        <p class="max-w-xl text-muted">{m('admin.permissions.everyone_pingable_description')}</p>
      </div>
    {/if}

    {#if !role.isSystem}
      <div class="border-t border-border pt-4">
        <div class="mb-2 text-sm font-medium text-danger">
          {m('admin.common.danger_zone')}
        </div>
        <p class="mb-3 text-sm text-muted">
          {m('admin.permissions.delete_role_description')}
        </p>
        <Button variant="danger" onclick={onDelete}>
          {m('rbac.delete_role.action')}
        </Button>
      </div>
    {/if}
  </div>
</Panel>
