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
  import { DraftField } from '$lib/components/settings/DraftField.svelte';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import UserBioEditor from '$lib/components/users/UserBioEditor.svelte';
  import { profileSaveErrorMessage } from '$lib/components/users/profileSaveError';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { Panel, ConfirmDialog, Hint } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { FormError, TextInput } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import {
    MAX_BIO_LENGTH,
    startsLoginCooldown,
    validateAndNormalizeBio,
    validateAndNormalizeDisplayName,
    validateAndNormalizeLogin
  } from '$lib/validation';

  // The server route keys its subtree by server.
  const serverScope = useServerScope();
  const currentUser = serverScope.store.currentUser;

  let { getUserAPI }: { getUserAPI: () => UserAPI } = $props();

  // A pristine field follows a concurrent change, so a save never sends back
  // its stale value.
  const displayName = new DraftField(() => currentUser.user?.displayName ?? '');
  const login = new DraftField(() => currentUser.user?.login ?? '');
  const bio = new DraftField(() => currentUser.user?.bio ?? '');
  let form = $state<SettingsForm>();
  let error = $state<string | null>(null);
  /** The username change that waits for confirmation. `answer` continues the save. */
  let pendingRename = $state<{ login: string; answer: (confirmed: boolean) => void } | null>(null);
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
  // A draft of a managed display name is not saved, so it must not block the
  // other fields.
  const displayNameModified = $derived(canChangeDisplayName && displayName.changed);
  const changed = $derived(displayNameModified || login.changed || bio.changed);
  const waitingForUsername = $derived(
    usernameAvailability.state === UsernameChangeState.ALLOWED &&
      usernameAvailability.availableAt !== undefined &&
      Date.parse(usernameAvailability.availableAt) > now
  );

  /** Reports unsaved edits to the page navigation guard. */
  export function hasChanges(): boolean {
    return form?.hasChanges() ?? changed;
  }

  async function save(): Promise<boolean> {
    error = null;
    const input: UpdateUserProfileInput = {};
    if (displayNameModified) {
      const validation = validateAndNormalizeDisplayName(displayName.value);
      if (!validation.valid) {
        error = validation.error ?? m('settings.profile.display_name.invalid');
        return false;
      }
      input.displayName = validation.normalized;
    }

    if (login.changed) {
      if (!canChangeUsername(usernameAvailability)) {
        error = usernameChangeUnavailableMessage(usernameAvailability);
        return false;
      }
      const validation = validateAndNormalizeLogin(login.value);
      if (!validation.valid) {
        error = validation.error ?? m('settings.profile.username.invalid');
        return false;
      }
      input.login = validation.normalized;
    }

    if (bio.changed) {
      const validation = validateAndNormalizeBio(bio.value);
      if (!validation.valid) {
        error = validation.error ?? m('settings.profile.save_failed');
        return false;
      }
      input.bio = validation.normalized;
    }

    if (input.login && !(await confirmRename(input.login))) return false;
    return saveProfile(input);
  }

  function confirmRename(newLogin: string): Promise<boolean> {
    return new Promise((resolve) => {
      pendingRename = {
        login: newLogin,
        answer: (confirmed) => {
          pendingRename = null;
          resolve(confirmed);
        }
      };
    });
  }

  function discard(): void {
    displayName.reset();
    login.reset();
    bio.reset();
    error = null;
  }

  async function saveProfile(input: UpdateUserProfileInput): Promise<boolean> {
    const userId = serverScope.store.accountId;
    if (!userId) return false;
    // Case-only renames and account-manager renames do not start the cooldown.
    const startedCooldown =
      !!input.login && !canBypassLoginCooldown && startsLoginCooldown(login.original, input.login);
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
        if (!canChangeDisplayName) displayName.reset();
      }
      error = profileSaveErrorMessage(saveError, m('settings.profile.save_failed'));
      return false;
    }
  }
</script>

{#if waitingForUsername}
  <Interval milliseconds={1000} ontick={() => (now = Date.now())} />
{/if}

<Panel title={m('settings.profile.title')} icon="iconify icon-[uil--user]">
  <SettingsForm bind:this={form} {changed} onSave={save} onDiscard={discard}>
    {#snippet children(saving: boolean)}
      <TextInput
        label={m('settings.profile.display_name.label')}
        bind:value={displayName.value}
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
        bind:value={login.value}
        placeholder={m('settings.profile.username.placeholder')}
        disabled={saving || !canChangeLogin}
        testid="settings-username"
        oninput={() => (error = null)}
      />

      {#if !canChangeLogin}
        <Hint>{usernameChangeUnavailableMessage(usernameAvailability, now)}</Hint>
      {/if}

      <UserBioEditor
        bind:value={bio.value}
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

{#if pendingRename}
  <ConfirmDialog
    title={m('settings.profile.username.confirm_title')}
    tone="info"
    actionLabel={m('settings.profile.username.confirm_button')}
    actionIcon="iconify icon-[uil--check]"
    onconfirm={() => pendingRename?.answer(true)}
    onclose={() => pendingRename?.answer(false)}
  >
    <p>
      {m('settings.profile.username.confirm_prompt', { login: pendingRename.login })}
    </p>
    {#if !canBypassLoginCooldown}
      <p class="mt-3">{m('settings.profile.username.confirm_cooldown')}</p>
    {/if}
  </ConfirmDialog>
{/if}
