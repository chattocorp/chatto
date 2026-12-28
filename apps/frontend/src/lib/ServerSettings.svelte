<script lang="ts">
  import { errorMessage, toastError } from '$lib/utils/errorMessage';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { serverIdToSegment } from '$lib/navigation';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createSessionGuard, type SessionSnapshot } from '$lib/state/server/sessionGuard.svelte';
  import {
    deleteServerBanner,
    deleteServerLogo,
    getAuthenticatedServerState,
    updateServerConfig,
    uploadServerBanner,
    uploadServerLogo,
    type AuthenticatedServerState,
    type EditableServerConfig,
    type EditableServerProfile
  } from '@chatto/client/api/serverState';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createMutation, createQuery, queryClient } from '$lib/query/client';
  import { m } from '$lib/i18n/messages';

  import { FormSection, Panel, Hint, LoadingDots } from '$lib/ui';
  import { TextInput, TextArea, FormError } from '$lib/ui/form';
  import ImageUpload from '$lib/components/settings/ImageUpload.svelte';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import UnsavedChangesGuard from '$lib/components/UnsavedChangesGuard.svelte';
  import MarkdownEditorField from '$lib/components/composer/MarkdownEditorField.svelte';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { toast } from '$lib/ui/toast';

  // Server limits from cli/internal/core/errors.go. The server counts UTF-8
  // bytes and `maxlength` counts characters, so text with many multibyte
  // characters can pass here and fail on save with a validation error.
  const MAX_DESCRIPTION_LENGTH = 500;
  const MAX_MOTD_LENGTH = 1000;
  const MAX_WELCOME_MESSAGE_LENGTH = 10000;

  const serverScope = useServerScope();
  const session = createSessionGuard(serverScope);

  type SettingsMutationScope = SessionSnapshot & {
    queryKey: ReturnType<typeof adminQueryKeys.serverSettings>;
  };

  type SaveVariables = SettingsMutationScope & { input: EditableServerConfig };
  type AssetOperation = 'upload-logo' | 'delete-logo' | 'upload-banner' | 'delete-banner';
  type AssetVariables = SettingsMutationScope & { operation: AssetOperation; file?: File };

  const settingsQuery = createQuery(() => {
    const connection = serverScope.connection;
    return {
      queryKey: adminQueryKeys.serverSettings(serverScope),
      queryFn: ({ signal }) => getAuthenticatedServerState(connection.apiConfig, { signal }),
      refetchOnMount: 'always' as const
    };
  });

  const snapshot = $derived(settingsQuery.data ?? null);
  const loading = $derived(settingsQuery.isPending && snapshot === null);
  const loaded = $derived(snapshot?.viewerCanManageServer ?? false);

  // Explicit edits override query snapshots until saved or reverted.
  let draft = $state<Partial<EditableServerConfig>>({});
  const name = $derived(draft.name ?? snapshot?.name ?? '');
  const description = $derived(draft.description ?? snapshot?.description ?? '');
  const motd = $derived(draft.motd ?? snapshot?.motd ?? '');
  const welcomeMessage = $derived(draft.welcomeMessage ?? snapshot?.welcomeMessage ?? '');

  function edit(field: keyof EditableServerConfig, value: string) {
    // A pending save can replace the snapshot, so keep even a revert as an edit.
    draft[field] = !saving && value === (snapshot?.[field] ?? '') ? undefined : value;
  }

  const logoUrl = $derived(snapshot?.logoUrl ?? null);
  const bannerUrl = $derived(snapshot?.bannerUrl ?? null);

  // Validation
  let nameError = $derived.by(() => {
    if (!name) return undefined;
    if (name.trim() === '') return m('server_settings.name_empty');
    if (name !== name.trim()) return m('server_settings.name_trim');
    return undefined;
  });
  const changed = $derived(
    name !== (snapshot?.name ?? '') ||
      description !== (snapshot?.description ?? '') ||
      motd !== (snapshot?.motd ?? '') ||
      welcomeMessage !== (snapshot?.welcomeMessage ?? '')
  );

  $effect(() => {
    if (!snapshot || snapshot.viewerCanManageServer || !serverScope.isCurrent()) return;
    toast.error(m('server_settings.manage_denied'));
    goto(resolve('/chat/[serverId]', { serverId: serverIdToSegment(serverScope.serverId) }));
  });

  function mutationScope(): SettingsMutationScope {
    const snapshot = session.snapshot();
    return {
      ...snapshot,
      queryKey: adminQueryKeys.serverSettings(snapshot)
    };
  }

  function mergeEditableProfile(
    current: AuthenticatedServerState | undefined,
    profile: EditableServerProfile
  ): AuthenticatedServerState | undefined {
    return current
      ? {
          ...current,
          name: profile.name,
          description: profile.description,
          motd: profile.motd,
          welcomeMessage: profile.welcomeMessage
        }
      : current;
  }

  const saveMutation = createMutation(() => ({
    mutationFn: ({ connection, input }: SaveVariables) =>
      updateServerConfig(connection.apiConfig, input),
    onSuccess: (profile, variables) => {
      if (!session.isCurrent(variables)) return;
      queryClient.setQueryData<AuthenticatedServerState>(variables.queryKey, (current) =>
        mergeEditableProfile(current, profile)
      );

      // Clear only submitted values; a newer edit must survive the response.
      if (name.trim() === variables.input.name) delete draft.name;
      if (description.trim() === variables.input.description) delete draft.description;
      if (motd === variables.input.motd) delete draft.motd;
      if (welcomeMessage === variables.input.welcomeMessage) {
        delete draft.welcomeMessage;
      }
      toast.success(m('common.saved'));
    }
  }));

  function updateAssetSnapshot(variables: AssetVariables, profile: EditableServerProfile): void {
    queryClient.setQueryData<AuthenticatedServerState>(variables.queryKey, (current) => {
      if (!current) return current;
      if (variables.operation === 'upload-logo' || variables.operation === 'delete-logo') {
        return { ...current, logoUrl: profile.logoUrl };
      }
      return { ...current, bannerUrl: profile.bannerUrl };
    });
  }

  function assetSuccessMessage(operation: AssetOperation): string {
    switch (operation) {
      case 'upload-logo':
        return m('server_settings.logo_uploaded');
      case 'delete-logo':
        return m('server_settings.logo_removed');
      case 'upload-banner':
        return m('server_settings.banner_uploaded');
      case 'delete-banner':
        return m('server_settings.banner_removed');
    }
  }

  function assetErrorMessage(operation: AssetOperation): string {
    switch (operation) {
      case 'upload-logo':
        return m('server_settings.logo_upload_failed');
      case 'delete-logo':
        return m('server_settings.logo_delete_failed');
      case 'upload-banner':
        return m('server_settings.banner_upload_failed');
      case 'delete-banner':
        return m('server_settings.banner_delete_failed');
    }
  }

  const assetMutation = createMutation(() => ({
    mutationFn: ({ connection, operation, file }: AssetVariables) => {
      switch (operation) {
        case 'upload-logo':
          return uploadServerLogo(connection.apiConfig, file!);
        case 'delete-logo':
          return deleteServerLogo(connection.apiConfig);
        case 'upload-banner':
          return uploadServerBanner(connection.apiConfig, file!);
        case 'delete-banner':
          return deleteServerBanner(connection.apiConfig);
      }
    },
    onSuccess: (profile, variables) => {
      if (!session.isCurrent(variables)) return;
      updateAssetSnapshot(variables, profile);
      toast.success(assetSuccessMessage(variables.operation));
    },
    onError: (mutationError, variables) => {
      if (!session.isCurrent(variables)) return;
      toastError(mutationError, assetErrorMessage(variables.operation));
    }
  }));

  // Keep the form serialized even if a privacy generation fences the pending result.
  const saving = $derived(saveMutation.isPending);
  const activeAssetOperation = $derived(
    assetMutation.isPending && session.isCurrent(assetMutation.variables)
      ? assetMutation.variables.operation
      : null
  );
  const error = $derived.by(() => {
    if (settingsQuery.error) {
      return errorMessage(settingsQuery.error, m('server_settings.load_failed'));
    }
    if (saveMutation.isError && session.isCurrent(saveMutation.variables)) {
      return errorMessage(saveMutation.error, m('server_settings.save_failed'));
    }
    return null;
  });

  /** The Markdown editors show the limit but, unlike inputs, cannot enforce it. */
  const messagesTooLong = $derived(
    [...welcomeMessage].length > MAX_WELCOME_MESSAGE_LENGTH || [...motd].length > MAX_MOTD_LENGTH
  );

  /** The mutation clears submitted edits and keeps newer input, so the form must not reset. */
  async function save(): Promise<boolean> {
    if (saving) return false;
    try {
      await saveMutation.mutateAsync({
        ...mutationScope(),
        input: {
          name: name.trim(),
          description: description.trim(),
          motd,
          welcomeMessage
        }
      });
    } catch {
      // The form shows the mutation error.
    }
    return false;
  }

  function changeAsset(operation: AssetOperation, file?: File) {
    if (!assetMutation.isPending) {
      assetMutation.mutate({ ...mutationScope(), operation, file });
    }
  }

  /** The request of one image that runs now, for its upload controls. */
  function pendingAsset(asset: 'logo' | 'banner'): 'upload' | 'delete' | null {
    if (activeAssetOperation === `upload-${asset}`) return 'upload';
    return activeAssetOperation === `delete-${asset}` ? 'delete' : null;
  }
</script>

<UnsavedChangesGuard enabled={loaded} hasChanges={() => changed || saving} />

{#if loading}
  <LoadingDots class="h-64 w-full" label={m('server_settings.loading')} />
{:else if loaded}
  <div class="flex flex-col gap-6">
    <!-- Server Details Form -->
    <Panel topEdge="text" title={m('server_settings.general')} icon="iconify icon-[uil--edit]">
      <SettingsForm
        {changed}
        disabled={saving || !name.trim() || !!nameError || messagesTooLong}
        onSave={save}
        onDiscard={() => (draft = {})}
      >
        <!-- Profile: how the server presents itself in lists and link previews. -->
        <FormSection title={m('server_settings.profile_section')}>
          <div class="flex flex-col gap-4">
            <TextInput
              id="name"
              label={m('server_settings.name_label')}
              bind:value={() => name, (value) => edit('name', value)}
              required
              disabled={saving}
              error={nameError}
            />

            <TextArea
              id="description"
              label={m('server_settings.description_label')}
              bind:value={() => description, (value) => edit('description', value)}
              maxlength={MAX_DESCRIPTION_LENGTH}
              disabled={saving}
              rows={2}
              description={m('server_settings.description_help')}
            />
          </div>
        </FormSection>

        <!-- Messages: what people read when they sign in and while they chat. -->
        <FormSection title={m('server_settings.messages_section')} bordered>
          <div class="flex flex-col gap-4">
            <!-- The composer editors show Chatto room and server links as pills, as messages do. -->
            <MarkdownEditorField
              editorKind={userPreferences.composerEditor}
              label={m('server_settings.welcome_message_label')}
              testid="server-welcome-message-editor"
              bind:value={() => welcomeMessage, (value) => edit('welcomeMessage', value)}
              maxlength={MAX_WELCOME_MESSAGE_LENGTH}
              disabled={saving}
              description={m('server_settings.welcome_message_help')}
            />

            <MarkdownEditorField
              editorKind={userPreferences.composerEditor}
              label={m('common.message_of_the_day')}
              testid="server-motd-editor"
              bind:value={() => motd, (value) => edit('motd', value)}
              maxlength={MAX_MOTD_LENGTH}
              disabled={saving}
              description={m('server_settings.motd_help')}
            />
          </div>
        </FormSection>

        {#if error}
          <FormError {error} />
        {/if}
      </SettingsForm>
    </Panel>

    <!-- Logo Section -->
    <Panel title={m('server_settings.logo')} icon="iconify icon-[uil--image]">
      <ImageUpload
        title={m('server_settings.logo')}
        description={m('server_settings.logo_description')}
        dropSubtitle={m('server_settings.logo_drop_subtitle')}
        uploadLabel={logoUrl ? m('server_settings.logo_change') : m('server_settings.logo_upload')}
        hasImage={!!logoUrl}
        pending={pendingAsset('logo')}
        disabled={assetMutation.isPending}
        testid="logo-drop-zone"
        onupload={(file) => changeAsset('upload-logo', file)}
        ondelete={() => changeAsset('delete-logo')}
      >
        {#snippet preview()}
          <div
            class="me-2 flex h-24 w-24 shrink-0 items-center justify-center overflow-hidden rounded-xl bg-surface text-5xl font-black text-muted"
          >
            {#if logoUrl}
              <img
                src={logoUrl}
                alt={m('server_settings.logo_alt')}
                class="h-full w-full object-cover"
              />
            {:else}
              {name?.[0]?.toUpperCase() || '?'}
            {/if}
          </div>
        {/snippet}
      </ImageUpload>
    </Panel>

    <!-- Banner Section -->
    <Panel title={m('server_settings.banner')} icon="iconify icon-[uil--scenery]">
      <ImageUpload
        title={m('server_settings.banner')}
        description={m('server_settings.banner_description')}
        dropSubtitle={m('server_settings.banner_drop_subtitle')}
        uploadLabel={bannerUrl
          ? m('server_settings.banner_change')
          : m('server_settings.banner_upload')}
        hasImage={!!bannerUrl}
        pending={pendingAsset('banner')}
        disabled={assetMutation.isPending}
        layout="below"
        testid="banner-drop-zone"
        onupload={(file) => changeAsset('upload-banner', file)}
        ondelete={() => changeAsset('delete-banner')}
      >
        {#snippet preview()}
          <!-- The width limit keeps the 1200×630 image from filling the panel on wide layouts. -->
          {#if bannerUrl}
            <div class="w-full max-w-md overflow-hidden rounded-lg bg-surface">
              <img
                src={bannerUrl}
                alt={m('server_settings.banner_alt')}
                class="aspect-[1200/630] w-full object-cover"
              />
            </div>
          {:else}
            <div
              class="flex aspect-[1200/630] w-full max-w-md items-center justify-center rounded-lg border-2 border-dashed border-border bg-surface text-muted"
            >
              <span class="text-sm">{m('server_settings.no_banner')}</span>
            </div>
          {/if}
        {/snippet}
      </ImageUpload>
    </Panel>
  </div>
{:else if error}
  <Hint tone="danger">{error}</Hint>
{/if}
