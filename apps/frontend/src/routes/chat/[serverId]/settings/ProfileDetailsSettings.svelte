<script lang="ts">
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import {
    DisplayNameChangeAvailability,
    UsernameChangeState,
    canChangeUsername,
    displayNameChangeAvailabilityWithFallback,
    legacyUsernameChangeAvailability
  } from '@chatto/client/api/actionAvailability';
  import {
    displayNameChangeUnavailableMessage,
    usernameChangeUnavailableMessage
  } from '$lib/actionAvailability';
  import Interval from '$lib/lifecycle/Interval.svelte';
  import { Code, ConnectError } from '@connectrpc/connect';
  import type { UpdateUserProfileInput, UserAPI } from '@chatto/client/api/users';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import UserBioEditor from '$lib/components/users/UserBioEditor.svelte';
  import { ProfileDraft } from '$lib/components/users/profileDraft.svelte';
  import { profileSaveErrorMessage } from '$lib/components/users/profileSaveError';
  import UsernameChangeDialog from '$lib/components/users/UsernameChangeDialog.svelte';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { Panel, Hint } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { FormError, TextInput } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { MAX_BIO_LENGTH, startsLoginCooldown } from '$lib/validation';

  // The server route keys its subtree by server.
  const serverScope = useServerScope();
  const currentUser = serverScope.store.currentUser;

  let { getUserAPI }: { getUserAPI: () => UserAPI } = $props();

  let form = $state<SettingsForm>();
  let error = $state<string | null>(null);
  let renameDialog = $state<UsernameChangeDialog>();
  let now = $state(Date.now());

  const canBypassLoginCooldown = $derived(serverScope.store.permissions.canAdminManageAccounts);
  const usernameAvailability = $derived(
    currentUser.user?.actions?.changeUsername ??
      legacyUsernameChangeAvailability(
        currentUser.user?.lastLoginChange ?? undefined,
        canBypassLoginCooldown
      )
  );
  const canChangeLogin = $derived(canChangeUsername(usernameAvailability, now));
  const displayNameAvailability = $derived(
    displayNameChangeAvailabilityWithFallback(currentUser.user?.actions?.changeDisplayName)
  );
  const canChangeDisplayName = $derived(
    displayNameAvailability === DisplayNameChangeAvailability.ALLOWED
  );
  const draft = new ProfileDraft(
    () => currentUser.user,
    () => canChangeDisplayName
  );
  const waitingForUsername = $derived(
    usernameAvailability.state === UsernameChangeState.ALLOWED &&
      usernameAvailability.availableAt !== undefined &&
      Date.parse(usernameAvailability.availableAt) > now
  );

  /** Reports unsaved edits to the page navigation guard. */
  export function hasChanges(): boolean {
    return form?.hasChanges() ?? draft.changed;
  }

  async function save(): Promise<boolean> {
    error = null;
    if (draft.login.changed && !canChangeUsername(usernameAvailability)) {
      error = usernameChangeUnavailableMessage(usernameAvailability);
      return false;
    }
    const { input, error: invalid } = draft.validate();
    if (!input) {
      error = invalid;
      return false;
    }
    if (input.login && !(await renameDialog?.confirm(input.login))) return false;
    return saveProfile(input);
  }

  function discard(): void {
    draft.reset();
    error = null;
  }

  async function saveProfile(input: UpdateUserProfileInput): Promise<boolean> {
    const userId = serverScope.store.accountId;
    if (!userId) return false;
    // Case-only renames and account-manager renames do not start the cooldown.
    const startedCooldown =
      !!input.login &&
      !canBypassLoginCooldown &&
      startsLoginCooldown(draft.login.original, input.login);
    try {
      const refreshActions = !!input.login && !!currentUser.user?.actions;
      const updated = await getUserAPI().updateUserProfile(userId, input);

      currentUser.update(userId, (user) => ({
        displayName: updated.displayName,
        login: updated.login,
        bio: updated.bio ?? '',
        lastLoginChange: startedCooldown ? new Date().toISOString() : user.lastLoginChange,
        actions: input.login ? undefined : user.actions
      }));

      if (refreshActions) await currentUser.load();

      toast.success(m('settings.profile.saved'));
      return true;
    } catch (saveError) {
      if (
        saveError instanceof ConnectError &&
        (saveError.code === Code.FailedPrecondition || saveError.code === Code.PermissionDenied)
      ) {
        await currentUser.load();
        // A provider can start to manage the name while the user edits it.
        // Show the server's name in the disabled field instead of the draft.
        if (!canChangeDisplayName) draft.displayName.reset();
      }
      error = profileSaveErrorMessage(saveError, m('settings.profile.save_failed'));
      return false;
    }
  }
</script>

{#if waitingForUsername}
  <Interval milliseconds={1000} ontick={() => (now = Date.now())} />
{/if}

<Panel topEdge="text" title={m('settings.profile.title')} icon="iconify icon-[uil--user]">
  <SettingsForm bind:this={form} changed={draft.changed} onSave={save} onDiscard={discard}>
    {#snippet children(saving: boolean)}
      <TextInput
        label={m('settings.profile.display_name.label')}
        bind:value={draft.displayName.value}
        placeholder={m('settings.profile.display_name.placeholder')}
        disabled={saving || !canChangeDisplayName}
        testid="settings-display-name"
        oninput={() => (error = null)}
      />

      {#if !canChangeDisplayName}
        <Hint>{displayNameChangeUnavailableMessage(displayNameAvailability)}</Hint>
      {/if}

      <TextInput
        label={m('settings.profile.username.label')}
        bind:value={draft.login.value}
        placeholder={m('settings.profile.username.placeholder')}
        disabled={saving || !canChangeLogin}
        testid="settings-username"
        oninput={() => (error = null)}
      />

      {#if !canChangeLogin}
        <Hint>{usernameChangeUnavailableMessage(usernameAvailability, now)}</Hint>
      {/if}

      <UserBioEditor
        bind:value={draft.bio.value}
        editorKind={userPreferences.composerEditor}
        maxlength={MAX_BIO_LENGTH}
        disabled={saving}
        oninput={() => (error = null)}
      />

      {#if error}
        <FormError {error} />
      {/if}
    {/snippet}
  </SettingsForm>
</Panel>

<UsernameChangeDialog
  bind:this={renameDialog}
  title={m('settings.profile.username.confirm_title')}
  prompt={(login) => m('settings.profile.username.confirm_prompt', { login })}
  cooldownNotice={canBypassLoginCooldown
    ? undefined
    : m('settings.profile.username.confirm_cooldown')}
/>
