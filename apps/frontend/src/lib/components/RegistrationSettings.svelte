<script lang="ts">
  import {
    createRegistrationSettingsAPI,
    type RegistrationAdmission
  } from '$lib/api/registrationSettings';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createSessionGuard } from '$lib/state/server/sessionGuard.svelte';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createMutation, queryClient } from '$lib/query/client';
  import { errorMessage, toastError } from '$lib/utils/errorMessage';
  import { m } from '$lib/i18n/messages';
  import { Panel, Hint, LoadingDots, ChoiceRow } from '$lib/ui';
  import { toast } from '$lib/ui/toast';
  import { DraftField } from '$lib/components/settings/DraftField.svelte';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import UnsavedChangesGuard from '$lib/components/UnsavedChangesGuard.svelte';

  const scope = useServerScope();
  const session = createSessionGuard(scope);
  const key = adminQueryKeys.registrationSettings(scope);
  let {
    admission,
    loading,
    error
  }: {
    admission: RegistrationAdmission | undefined;
    loading: boolean;
    error: unknown;
  } = $props();
  const mutation = createMutation(() => ({
    mutationFn: (variables: {
      admission: RegistrationAdmission;
      snapshot: ReturnType<typeof session.snapshot>;
    }) =>
      variables.snapshot.connection
        .getAPI(createRegistrationSettingsAPI)
        .update(variables.admission),
    onSuccess: (value, variables) => {
      if (!session.isCurrent(variables.snapshot)) return;
      queryClient.setQueryData(key, value);
      // Keep the public server profile consistent with the saved admission policy.
      void scope.store.serverInfo.refreshProfile();
      toast.success(m('admin.security.settings_saved'));
    },
    onError: (error, variables) => {
      if (session.isCurrent(variables.snapshot)) toastError(error);
    }
  }));

  // Empty until the first read completes. The draft then adopts the saved value.
  const draft = new DraftField<RegistrationAdmission | ''>(() => admission ?? '');
  let form = $state<SettingsForm>();

  async function save(): Promise<boolean> {
    if (!draft.value) return false;
    const variables = { admission: draft.value, snapshot: session.snapshot() };
    try {
      await mutation.mutateAsync(variables);
    } catch {
      // The mutation reports the failure.
      return false;
    }
    return session.isCurrent(variables.snapshot);
  }
</script>

<!-- @component Controls admission for new accounts on this server. -->
<UnsavedChangesGuard
  enabled={scope.store.permissions.canManageServer}
  hasChanges={() => form?.hasChanges()}
/>

<Panel title={m('admin.registration.title')}>
  {#if loading}
    <LoadingDots class="h-24 w-full" />
  {:else if error}
    <Hint tone="danger">{errorMessage(error)}</Hint>
  {:else}
    <SettingsForm
      bind:this={form}
      changed={draft.changed}
      onSave={save}
      onDiscard={() => draft.reset()}
    >
      {#snippet children(saving: boolean)}
        <div
          role="radiogroup"
          aria-label={m('admin.registration.title')}
          class="flex flex-col gap-2"
        >
          <ChoiceRow
            label={m('admin.registration.open')}
            description={m('admin.registration.open_description')}
            selected={draft.value === 'open'}
            disabled={saving}
            onclick={() => (draft.value = 'open')}
          />
          <ChoiceRow
            label={m('admin.registration.invite_only')}
            description={m('admin.registration.invite_only_description')}
            selected={draft.value === 'invite_only'}
            disabled={saving}
            onclick={() => (draft.value = 'invite_only')}
          />
        </div>
      {/snippet}
    </SettingsForm>
  {/if}
</Panel>
